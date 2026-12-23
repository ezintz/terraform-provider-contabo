package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func dnssecConfig(fake *fakeapi.Server, domain, key string) string {
	return against(fake) + fmt.Sprintf(`
resource "contabo_domain_dnssec" "main" {
  domain      = %q
  dnssec_keys = [%q]
}`, domain, key)
}

func TestDomainDNSSECResource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDomain("example.com", "CA1O1")
	fake.AddDomain("example.net", "CA1O1")
	const it = "contabo_domain_dnssec.main"
	const first, second = "example.com. IN DNSKEY 257 3 13 AAAABBBB", "example.com. IN DNSKEY 257 3 13 CCCCDDDD"
	keys := func(name string, want ...string) resource.TestCheckFunc {
		return domainCheck(func() string {
			if got := fake.Domain(name).DnssecKeys; fmt.Sprint(got) != fmt.Sprint(want) {
				return fmt.Sprintf("Contabo has the keys %q for %s, want %q", got, name, want)
			}
			return ""
		})
	}
	setKeys := func(keys ...string) func() {
		return func() {
			fake.ChangeDomain("example.com", func(d *contabo.DomainResponse) { d.DnssecKeys = append([]string{}, keys...) })
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: dnssecConfig(fake, "example.com", first),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(it, "domain", "example.com"),
					resource.TestCheckTypeSetElemAttr(it, "dnssec_keys.*", first),
					keys("example.com", first),
				),
			},
			{
				ResourceName: it, ImportState: true, ImportStateId: "example.com",
				ImportStateVerify: true, ImportStateVerifyIdentifierAttribute: "domain",
			},
			{
				// The same key in the registry's own notation is no change.
				PreConfig:        setKeys("example.com. 3600 IN DNSKEY 257 3 13 AAAA BBBB"),
				Config:           dnssecConfig(fake, "example.com", first),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionNoop),
			},
			{
				Config:           dnssecConfig(fake, "example.com", second),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionUpdate),
				Check:            keys("example.com", second),
			},
			{
				PreConfig:        setKeys(),
				Config:           dnssecConfig(fake, "example.com", second),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionCreate),
				Check:            keys("example.com", second),
			},
			{
				Config:           dnssecConfig(fake, "example.net", first),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionReplace),
				Check:            resource.ComposeAggregateTestCheckFunc(keys("example.com"), keys("example.net", first)),
			},
		},
	})
	if left := fake.Domain("example.net").DnssecKeys; len(left) != 0 {
		t.Errorf("keys left after destroy: %q", left)
	}
}

func TestDomainDNSSECRejectsWhatIsNoKey(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps:                    []resource.TestStep{{Config: dnssecConfig(fake, "example.com", "AAAABBBB"), ExpectError: regexp.MustCompile(`DNSKEY\s+record`)}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestDomainAuthCodeResource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDomain("example.com", "CA1O1")
	const it = "contabo_domain_auth_code.move"
	config := func(run string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_domain_auth_code" "move" {
  domain   = "example.com"
  triggers = { run = %q }
}`, run)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(it, "auth_code", "CODE-1"),
					resource.TestCheckResourceAttr(it, "auth_code_changed", "true"),
					resource.TestCheckResourceAttr(it, "auth_code_changed_date", "2026-12-01T09:30:00Z"),
				),
			},
			{Config: config("1"), Check: resource.TestCheckResourceAttr(it, "auth_code", "CODE-1")},
			{
				Config: config("2"), ConfigPlanChecks: domainAction(it, plancheck.ResourceActionReplace),
				Check: resource.TestCheckResourceAttr(it, "auth_code", "CODE-2"),
			},
		},
	})
	wantDomainCommands(t, fake, "auth code example.com", "auth code example.com")
}

func TestDomainTransferOutResource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDomain("example.com", "CA1O1")
	fake.AddPendingTransferOut("example.com")
	config := func(action, run string) string {
		return against(fake) + fmt.Sprintf(`
data "contabo_domain_pending_actions" "all" {}
resource "contabo_domain_transfer_out" "answer" {
  domain   = "example.com"
  action   = %q
  triggers = { run = %q }
}`, action, run)
	}
	const pending = "data.contabo_domain_pending_actions.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `data "contabo_domain_pending_actions" "all" {}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(pending, "domain_pending_actions.#", "1"),
					resource.TestCheckResourceAttr(pending, "domain_pending_actions.0.domain", "example.com"),
					resource.TestCheckResourceAttr(pending, "domain_pending_actions.0.event_type", "OUTBOUND_TRANSFER"),
					resource.TestCheckResourceAttr(pending, "domain_pending_actions.0.event_id", "event_example.com"),
					resource.TestCheckResourceAttr(pending, "domain_pending_actions.0.created_on", "2026-12-01T09:30:00Z"),
				),
			},
			{Config: config("revoke", "1")},
			{Config: config("revoke", "2"), Check: resource.TestCheckResourceAttr(pending, "domain_pending_actions.#", "0")},
			{Config: config("confirm", "2")},
			// The domain is gone, and that must not send the answer again.
			{PreConfig: func() { fake.RemoveDomain("example.com") }, Config: config("confirm", "2")},
		},
	})
	wantDomainCommands(t, fake, "revoke transfer out example.com", "revoke transfer out example.com", "confirm transfer out example.com")
}

func TestDomainTransferOutRejectsAnUnknownAction(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_domain_transfer_out" "answer" {
  domain = "example.com"
  action = "maybe"
}`,
			ExpectError: regexp.MustCompile(`must be one of`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestDomainQuestions(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDomain("example.com", "CA1O1")
	fake.AddDomain("unsigned.com", "CA1O1")
	fake.MakeDomainUnavailable("taken.com")
	tag, address := float32(2371), "203.0.113.10"
	fake.PublishDNSSECKeys(contabo.DomainDnsSecLookupResponse{
		Domain: "example.com", Status: "KEYS_FOUND",
		Keys: []contabo.DomainDnsSecLookupKeyResponse{{
			Key: "example.com. IN DNSKEY 257 3 13 AAAA", Flags: 257, Protocol: 3, Algorithm: 13, PublicKey: "AAAA", KeyTag: &tag, Role: "KSK",
		}},
		Nameservers: []contabo.DomainDnsSecLookupNameserverResponse{
			{Hostname: "ns1.example.com", Address: &address, Status: "OK"}, {Hostname: "ns2.example.com", Status: "UNRESOLVABLE"},
		},
	})
	attr, none := resource.TestCheckResourceAttr, resource.TestCheckNoResourceAttr

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
data "contabo_domain_availability" "free" { domain = "free.com" }
data "contabo_domain_availability" "taken" { domain = "taken.com" }
data "contabo_domain_suggestions" "all" { query = "myshop" }
data "contabo_domain_suggestions" "some" {
  query   = "myshop"
  tlds    = ["com", "net", "ai"]
  limit   = 2
  premium = true
}
data "contabo_domain_dnssec_keys" "signed" { domain = "example.com" }
data "contabo_domain_dnssec_keys" "unsigned" { domain = "unsigned.com" }
data "contabo_domain_tld_contact_requirements" "fr" { tld = "fr" }
data "contabo_domain_tld_contact_requirements" "com" { tld = "com" }
data "contabo_domain_tlds_contact_requirements" "all" {}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					attr("data.contabo_domain_availability.free", "available", "true"),
					attr("data.contabo_domain_availability.taken", "available", "false"),
					attr("data.contabo_domain_suggestions.all", "domain_suggestions.#", "9"),
					attr("data.contabo_domain_suggestions.some", "domain_suggestions.#", "2"),
					attr("data.contabo_domain_suggestions.some", "domain_suggestions.1.domain", "myshop.net"),
					attr("data.contabo_domain_suggestions.some", "domain_suggestions.1.available", "true"),
					attr("data.contabo_domain_suggestions.some", "domain_suggestions.1.premium", "true"),
					attr("data.contabo_domain_dnssec_keys.signed", "status", "KEYS_FOUND"),
					attr("data.contabo_domain_dnssec_keys.signed", "keys.0.flags", "257"),
					attr("data.contabo_domain_dnssec_keys.signed", "keys.0.key_tag", "2371"),
					attr("data.contabo_domain_dnssec_keys.signed", "keys.0.role", "KSK"),
					attr("data.contabo_domain_dnssec_keys.signed", "nameservers.0.address", "203.0.113.10"),
					none("data.contabo_domain_dnssec_keys.signed", "nameservers.1.address"),
					attr("data.contabo_domain_dnssec_keys.unsigned", "status", "NO_KEYS"),
					attr("data.contabo_domain_dnssec_keys.unsigned", "keys.#", "0"),
					attr("data.contabo_domain_tld_contact_requirements.fr", "roles.1.max", "3"),
					attr("data.contabo_domain_tld_contact_requirements.fr", "attributes.0.key", "AFNIC_PM_LEGAL_STATUS"),
					attr("data.contabo_domain_tld_contact_requirements.fr", "attributes.0.values.#", "3"),
					attr("data.contabo_domain_tld_contact_requirements.fr", "attributes.0.conditions.0.values.0", "PM"),
					attr("data.contabo_domain_tld_contact_requirements.fr", "local_presence.eligible_countries.1", "FR"),
					none("data.contabo_domain_tld_contact_requirements.com", "local_presence"),
					attr("data.contabo_domain_tld_contact_requirements.com", "attributes.#", "0"),
					attr("data.contabo_domain_tlds_contact_requirements.all", "tlds.#", "2"),
					attr("data.contabo_domain_tlds_contact_requirements.all", "tlds.1.tld", "it"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_domain_tld_contact_requirements" "x" { tld = "nosuch" }`,
				ExpectError: regexp.MustCompile(`Could not read the contact requirements`),
			},
		},
	})
}
