package provider

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func init() { pollEvery = 10 * time.Millisecond }

// domainConfig is a domain with one handle in every role.
func domainConfig(fake *fakeapi.Server, name, handle, more string) string {
	if !strings.Contains(more, "nameservers") {
		more += "\n  nameservers = [{ hostname = \"ns1.contabo.net\" }, { hostname = \"ns2.contabo.net\" }]"
	}
	return against(fake) + fmt.Sprintf(`
resource "contabo_domain" "main" {
  domain  = %q
  handles = { owner = %[2]q, admin = %[2]q, tech = %[2]q, zone = %[2]q }
  %[3]s
}`, name, handle, more)
}

func domainAction(name string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, action)}}
}

func domainCheck(problem func() string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if text := problem(); text != "" {
			return fmt.Errorf("%s", text)
		}
		return nil
	}
}

func wantDomainCommands(t *testing.T, fake *fakeapi.Server, want ...string) {
	t.Helper()
	if got := fake.DomainCommands(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands sent to Contabo: %q, want %q", got, want)
	}
}

func TestDomainResource(t *testing.T) {
	fake := fakeapi.New(t)
	first, second := fake.AddDomainHandle("Jane", "Doe"), fake.AddDomainHandle("John", "Roe")
	const it = "contabo_domain.main"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(fake, "example.com", first, `
  resource_type = "instance"
  resource_id   = "1234"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(it, "domain", "example.com"),
					resource.TestCheckResourceAttr(it, "handles.owner", first),
					resource.TestCheckResourceAttr(it, "handles.zone", first),
					resource.TestCheckResourceAttr(it, "nameservers.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(it, "nameservers.*", map[string]string{"hostname": "ns1.contabo.net"}),
					resource.TestCheckResourceAttr(it, "sld", "example"),
					resource.TestCheckResourceAttr(it, "tld", "com"),
					resource.TestCheckResourceAttr(it, "domain_puny", "example.com"),
					resource.TestCheckResourceAttr(it, "status", "ready"),
					resource.TestCheckNoResourceAttr(it, "status_error_message"),
					resource.TestCheckResourceAttr(it, "registration_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(it, "renewal_date", "2027-12-01T09:30:00Z"),
					resource.TestCheckNoResourceAttr(it, "termination_date"),
					resource.TestCheckNoResourceAttr(it, "cancel_date"),
					resource.TestCheckResourceAttr(it, "cancelled", "false"),
					resource.TestCheckResourceAttr(it, "locked", "false"),
					resource.TestCheckResourceAttr(it, "transfer_out_confirmation", "false"),
					resource.TestCheckResourceAttr(it, "tenant_id", "DE"),
					resource.TestCheckResourceAttrSet(it, "customer_id"),
					domainCheck(func() string {
						order := fake.DomainOrder("example.com")
						if order.AuthCode != nil || order.ResourceId == nil || *order.ResourceId != "1234" || *order.ResourceType != "instance" {
							return fmt.Sprintf("wrong order: %+v", order)
						}
						return ""
					}),
				),
			},
			{
				ResourceName: it, ImportState: true, ImportStateId: "example.com",
				ImportStateVerify: true, ImportStateVerifyIdentifierAttribute: "domain",
				// Contabo does not report what the domain was ordered for.
				ImportStateVerifyIgnore: []string{"resource_type", "resource_id"},
			},
			{
				Config: domainConfig(fake, "example.com", second, `
  nameservers = [{ hostname = "ns1.example.com", ip_v4 = ["192.0.2.1"], ip_v6 = ["2001:db8::1"] }, { hostname = "ns2.contabo.net" }]`),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(it, "handles.tech", second),
					resource.TestCheckTypeSetElemNestedAttrs(it, "nameservers.*", map[string]string{
						"hostname": "ns1.example.com", "ip_v4.0": "192.0.2.1", "ip_v6.0": "2001:db8::1"}),
					domainCheck(func() string {
						d := fake.Domain("example.com")
						if d.Handles.Admin != second || !reflect.DeepEqual(d.Nameservers, []string{"ns1.example.com", "ns2.contabo.net"}) {
							return fmt.Sprintf("Contabo has %+v", d)
						}
						return ""
					}),
				),
			},
			{
				// Name servers changed in the customer panel are put back.
				PreConfig: func() {
					fake.ChangeDomain("example.com", func(d *contabo.DomainResponse) { d.Nameservers = []string{"ns9.example.net"} })
				},
				Config:           domainConfig(fake, "example.com", second, ""),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr(it, "nameservers.#", "2"),
			},
			{
				Config: domainConfig(fake, "example.com", second, `
  cancelled             = true
  cancel_reason         = "Other"
  cancel_reason_text    = "Moving on"
  requested_cancel_date = "2027-06-30T00:00:00Z"`),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(it, "cancelled", "true"),
					resource.TestCheckResourceAttr(it, "cancel_date", "2027-06-30T00:00:00Z"),
				),
			},
			{
				// Leaving the attribute out must not renew the domain.
				Config: domainConfig(fake, "example.com", second, ""),
				Check:  resource.TestCheckResourceAttr(it, "cancelled", "true"),
			},
			{
				Config: domainConfig(fake, "example.com", second, "cancelled = false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(it, "cancelled", "false"),
					resource.TestCheckNoResourceAttr(it, "cancel_date"),
				),
			},
			{
				Config:           domainConfig(fake, "example.net", second, `cancel_reason = "Missing features"`),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(it, "tld", "net"),
			},
			{
				PreConfig:        func() { fake.RemoveDomain("example.net") },
				Config:           domainConfig(fake, "example.net", second, `cancel_reason = "Missing features"`),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionCreate),
			},
		},
	})
	wantDomainCommands(t, fake, "cancel example.com (Other: Moving on)", "revoke cancellation example.com",
		"cancel example.com", "cancel example.net (Missing features)")
}

func TestDomainAlreadyCancelledIsNotCancelledAgain(t *testing.T) {
	fake := fakeapi.New(t)
	handle := fake.AddDomainHandle("Jane", "Doe")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: domainConfig(fake, "example.com", handle, "")},
			{Config: domainConfig(fake, "example.com", handle, "cancelled = true")},
		},
	})
	wantDomainCommands(t, fake, "cancel example.com")
}

func TestDomainThatLeftIsNotCancelled(t *testing.T) {
	fake := fakeapi.New(t)
	handle := fake.AddDomainHandle("Jane", "Doe")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: domainConfig(fake, "example.com", handle, "")},
			{
				PreConfig: func() {
					fake.ChangeDomain("example.com", func(d *contabo.DomainResponse) { d.Status = "transferred" })
				},
				Config: domainConfig(fake, "example.com", handle, ""),
				Check:  resource.TestCheckResourceAttr("contabo_domain.main", "status", "transferred"),
			},
		},
	})
	wantDomainCommands(t, fake)
}

func TestDomainTransferIn(t *testing.T) {
	for attribute, stored := range map[string]bool{"auth_code": true, "auth_code_wo": false} {
		t.Run(attribute, func(t *testing.T) {
			fake := fakeapi.New(t)
			handle := fake.AddDomainHandle("Jane", "Doe")
			inState := resource.TestCheckNoResourceAttr("contabo_domain.main", attribute)
			if stored {
				inState = resource.TestCheckResourceAttr("contabo_domain.main", attribute, "SECRET-1")
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{
					{
						Config: domainConfig(fake, "example.com", handle, attribute+` = "SECRET-1"`),
						Check: resource.ComposeAggregateTestCheckFunc(
							inState,
							resource.TestCheckResourceAttr("contabo_domain.main", "status", "transferring in"),
							domainCheck(func() string {
								if code := fake.DomainOrder("example.com").AuthCode; code == nil || *code != "SECRET-1" {
									return "the auth code did not reach Contabo"
								}
								return ""
							}),
						),
					},
					{
						// The code is of no use after the transfer and may go.
						Config: domainConfig(fake, "example.com", handle, ""),
						Check:  resource.TestCheckNoResourceAttr("contabo_domain.main", attribute),
					},
				},
			})
			if n := fake.Calls()["orderDomain"]; n != 1 {
				t.Errorf("domain ordered %d times, want once", n)
			}
			if n := fake.Calls()["updateDomain"]; n != 0 {
				t.Errorf("updateDomain called %d times for an attribute Contabo does not know", n)
			}
		})
	}
}

// A slow registry must not lead to a second order.
func TestDomainOrderThatTakesTooLongStands(t *testing.T) {
	fake := fakeapi.New(t)
	fake.SlowDomainOrders(1_000_000)
	handle := fake.AddDomainHandle("Jane", "Doe")
	config := domainConfig(fake, "example.com", handle, `timeouts {
    create = "100ms"
  }`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestCheckResourceAttr("contabo_domain.main", "status", "processing")},
			{Config: config, ConfigPlanChecks: domainAction("contabo_domain.main", plancheck.ResourceActionNoop)},
		},
	})
	if n := fake.Calls()["orderDomain"]; n != 1 {
		t.Errorf("domain ordered %d times, want once", n)
	}
}

func TestDomainOrderThatFailsNamesTheReason(t *testing.T) {
	fake := fakeapi.New(t)
	fake.FailDomainOrder("example.eu", "Owner from U.K. cannot register EU domains")
	handle := fake.AddDomainHandle("Jane", "Doe")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      domainConfig(fake, "example.eu", handle, ""),
			ExpectError: regexp.MustCompile(`(?s)could not register example\.eu.*cannot\s+register\s+EU\s+domains`),
		}},
	})
	// The failed order is known to OpenTofu, so the test's destroy cancels it.
	wantDomainCommands(t, fake, "cancel example.eu")
}

func TestDomainLockedRefusesAChange(t *testing.T) {
	fake := fakeapi.New(t)
	handle := fake.AddDomainHandle("Jane", "Doe")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: domainConfig(fake, "example.com", handle, "")},
			{
				PreConfig: func() {
					fake.ChangeDomain("example.com", func(d *contabo.DomainResponse) { d.Locked = true })
				},
				Config:      domainConfig(fake, "example.com", handle, `nameservers = [{ hostname = "ns1.example.net" }]`),
				ExpectError: regexp.MustCompile(`(?s)Could not change the domain.*locked`),
			},
		},
	})
}

func TestDomainResourceRejectsMistakesBeforeAnyCall(t *testing.T) {
	for name, c := range map[string]struct{ domain, more, want string }{
		"capital letters":    {"Example.com", "", `small letters`},
		"no name servers":    {"example.com", `nameservers = []`, `at least 1`},
		"unknown reason":     {"example.com", `cancel_reason = "bored"`, `cancel_reason`},
		"text without Other": {"example.com", "cancel_reason = \"Missing features\"\n cancel_reason_text = \"x\"", `only with cancel_reason`},
		"bad date":           {"example.com", `requested_cancel_date = "15-8-2027"`, `time zone`},
		"half a product":     {"example.com", `resource_type = "instance"`, `resource_id`},
		"two auth codes":     {"example.com", "auth_code = \"a\"\n auth_code_wo = \"b\"", `auth_code_wo`},
		"born cancelled":     {"example.com", `cancelled = true`, `cancelled domain cannot be ordered`},
	} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config: domainConfig(fake, c.domain, "CA1O1", c.more), ExpectError: regexp.MustCompile(c.want),
				}},
			})
			if calls := fake.Calls(); len(calls) != 0 {
				t.Errorf("Contabo was called for an invalid configuration: %v", calls)
			}
		})
	}
}

func TestDomainDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	jane, john := fake.AddDomainHandle("Jane", "Doe"), fake.AddDomainHandle("John", "Roe")
	for _, name := range []string{"a-shop.com", "b-shop.de", "c-blog.com", "d-shop.com"} {
		fake.AddDomain(name, jane)
	}
	fake.AddDomain("e-blog.net", john)
	fake.ChangeDomain("e-blog.net", func(d *contabo.DomainResponse) {
		d.Status = "cancelled"
		d.DnssecKeys = []string{"e-blog.net. IN DNSKEY 257 3 13 AAAA"}
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_domains" "all" {}
data "contabo_domains" "shops" {
  sld = "shop"
  tld = "com"
}
data "contabo_domains" "gone" { status = "cancelled" }
data "contabo_domains" "john" { handle_id = %q }
data "contabo_domain" "one" { domain = "e-blog.net" }
`, john),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_domains.all", "domains.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_domains.all", "domains.4.domain", "e-blog.net"),
				resource.TestCheckResourceAttr("data.contabo_domains.shops", "domains.#", "2"),
				resource.TestCheckResourceAttr("data.contabo_domains.shops", "domains.1.domain", "d-shop.com"),
				resource.TestCheckResourceAttr("data.contabo_domains.gone", "domains.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_domains.john", "domains.0.handles.owner", john),
				resource.TestCheckResourceAttr("data.contabo_domain.one", "nameservers.0", "ns1.contabo.net"),
				resource.TestCheckResourceAttr("data.contabo_domain.one", "cancelled", "true"),
				resource.TestCheckResourceAttr("data.contabo_domain.one", "dnssec_keys.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_domain.one", "renewal_date", "2027-12-01T09:30:00Z"),
			),
		}},
	})
}

func TestDomainDataSourceFailsForAnUnknownDomain(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      against(fake) + `data "contabo_domain" "gone" { domain = "gone.example" }`,
			ExpectError: regexp.MustCompile(`Could not read the domain`),
		}},
	})
}
