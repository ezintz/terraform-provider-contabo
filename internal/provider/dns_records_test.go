package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func TestDNSRecordsResource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	fake.RespellDNS()
	fake.AddDNSZone("example.com")
	fake.AddDNSZone("example.org")
	const foreign = "panel.example.com A 192.0.2.99"
	fake.AddDNSRecord("example.com", "panel.example.com", "A", "192.0.2.99")

	const address = "contabo_dns_records.mail"
	config := func(zone, records string) string {
		return against(fake) + fmt.Sprintf("resource \"contabo_dns_records\" \"mail\" {\n  zone_name = %q\n  records = {\n%s\n  }\n}", zone, records)
	}
	ids := map[string]string{}
	attribute := func(s *terraform.State, key string) string {
		return s.RootModule().Resources[address].Primary.Attributes["records."+key+".id"]
	}
	remember := func(keys ...string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			for _, key := range keys {
				ids[key] = attribute(s, key)
			}
			return nil
		}
	}
	kept := func(key string, want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			if got := attribute(s, key); (got == ids[key]) != want {
				return fmt.Errorf("record %s has id %s and had %s; kept should be %t", key, got, ids[key], want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("example.com", `
    mx    = { type = "MX", prio = 10, data = "mail.example.com" }
    spf   = { type = "TXT", data = "v=spf1 mx -all" }
    host  = { name = "mail", type = "A", data = "192.0.2.1", ttl = 300 }
    alias = { name = "imap", type = "CNAME", data = "mail.example.com" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					remember("mx", "spf", "host", "alias"),
					resource.TestCheckResourceAttr(address, "records.%", "4"),
					resource.TestCheckResourceAttr(address, "records.mx.prio", "10"),
					resource.TestCheckResourceAttr(address, "records.mx.ttl", "86400"),
					resource.TestCheckResourceAttr(address, "records.host.name", "mail"),
					resource.TestCheckResourceAttr(address, "records.host.ttl", "300"),
					expectDNSRecords(t, fake, "example.com", foreign, "example.com MX mail.example.com",
						"example.com TXT v=spf1 mx -all", "mail.example.com A 192.0.2.1", "imap.example.com CNAME mail.example.com"),
				),
			},
			{
				ResourceName: address,
				ImportState:  true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return fmt.Sprintf("example.com/mx=%s,spf=%s,host=%s,alias=%s", ids["mx"], ids["spf"], ids["host"], ids["alias"]), nil
				},
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "zone_name",
				ImportStateVerifyIgnore:              []string{"records.mx.data", "records.spf.data", "records.alias.data"},
			},
			{
				// One changed, one renamed, one dropped, one added, and an A
				// takes the name a CNAME had.
				Config: config("example.com", `
    mx    = { type = "MX", prio = 20, data = "mail.example.com" }
    host  = { name = "mx1", type = "A", data = "192.0.2.1", ttl = 300 }
    imap4 = { name = "imap", type = "A", data = "192.0.2.1" }`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					kept("mx", true),
					kept("host", false),
					remember("mx", "host", "imap4"),
					resource.TestCheckResourceAttr(address, "records.%", "3"),
					resource.TestCheckResourceAttr(address, "records.mx.prio", "20"),
					expectDNSRecords(t, fake, "example.com", foreign, "example.com MX mail.example.com",
						"mx1.example.com A 192.0.2.1", "imap.example.com A 192.0.2.1"),
				),
			},
			{
				// A record deleted in the customer panel is made again, the
				// others stay.
				PreConfig: func() {
					id, _ := strconv.ParseInt(ids["host"], 10, 64)
					fake.RemoveDNSRecord("example.com", id)
				},
				Config: config("example.com", `
    mx    = { type = "MX", prio = 20, data = "mail.example.com" }
    host  = { name = "mx1", type = "A", data = "192.0.2.1", ttl = 300 }
    imap4 = { name = "imap", type = "A", data = "192.0.2.1" }`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionUpdate),
				Check:            resource.ComposeAggregateTestCheckFunc(kept("mx", true), kept("host", false), kept("imap4", true)),
			},
			{
				PreConfig: func() {
					id, _ := strconv.ParseInt(ids["imap4"], 10, 64)
					fake.KeepDNSRecord(id, true)
				},
				Config:      config("example.com", `mx = { type = "MX", prio = 20, data = "mail.example.com" }`),
				ExpectError: regexp.MustCompile(`(?s)left these records.*imap4`),
			},
			{
				// The record that could not be deleted is still owned, so the
				// next run tries again.
				PreConfig: func() {
					id, _ := strconv.ParseInt(ids["imap4"], 10, 64)
					fake.KeepDNSRecord(id, false)
				},
				Config: config("example.com", `mx = { type = "MX", prio = 20, data = "mail.example.com" }`),
				Check:  expectDNSRecords(t, fake, "example.com", foreign, "example.com MX mail.example.com"),
			},
			{
				Config:           config("example.org", `mx = { type = "MX", prio = 20, data = "mail.example.com" }`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					expectDNSRecords(t, fake, "example.com", foreign),
					expectDNSRecords(t, fake, "example.org", "example.org MX mail.example.com"),
				),
			},
			{
				PreConfig: func() {
					fake.RemoveDNSZone("example.org")
					fake.AddDNSZone("example.org")
				},
				Config: config("example.org", `mx = { type = "MX", prio = 20, data = "mail.example.com" }`),
				Check:  expectDNSRecords(t, fake, "example.org", "example.org MX mail.example.com"),
			},
		},
	})
	if err := expectDNSRecords(t, fake, "example.com", foreign)(nil); err != nil {
		t.Error(err)
	}
	if err := expectDNSRecords(t, fake, "example.org")(nil); err != nil {
		t.Error(err)
	}
	if n := fake.Calls()["deleteDnsZoneRecord"]; n != 0 {
		t.Errorf("deleteDnsZoneRecord called %d times; the set deletes in one call", n)
	}
}

func TestDNSRecordsKeepsWhatWasMadeBeforeAFailure(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDNSZone("example.com")
	fake.AddDNSRecord("example.com", "www.example.com", "A", "192.0.2.99")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_dns_records" "it" {
  zone_name = "example.com"
  records = {
    a = { name = "a", type = "A", data = "192.0.2.1" }
    b = { name = "www", type = "CNAME", data = "a.example.com" }
  }
}`,
			ExpectError: regexp.MustCompile(`record "b"`),
		}},
	})
	// The record made before the failure was in the state and could be
	// destroyed at the end of the test.
	if err := expectDNSRecords(t, fake, "example.com", "www.example.com A 192.0.2.99")(nil); err != nil {
		t.Error(err)
	}
}

func TestDNSRecordsWhoseZoneIsGone(t *testing.T) {
	fake := fakeapi.New(t)
	const address, zone = "contabo_dns_records.mail", "contabo_dns_zone.main"
	const wanted = "mail.example.com A 192.0.2.1"
	records := func(zoneName string) string {
		return `
resource "contabo_dns_records" "mail" {
  zone_name = ` + zoneName + `
  records   = { host = { name = "mail", type = "A", data = "192.0.2.1" } }
}`
	}
	withZone := against(fake) + `resource "contabo_dns_zone" "main" { zone_name = "example.com" }` + records("contabo_dns_zone.main.zone_name")
	withoutZone := against(fake) + records(`"example.com"`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: withZone, Check: expectDNSRecords(t, fake, "example.com", wanted)},
			{
				// The zone took its records along, so both are made again.
				PreConfig: func() { fake.RemoveDNSZone("example.com") },
				Config:    withZone,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(zone, plancheck.ResourceActionCreate),
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionCreate),
				}},
				Check: expectDNSRecords(t, fake, "example.com", wanted),
			},
			{
				// A zone OpenTofu does not manage has to be made by its owner.
				PreConfig:   func() { fake.RemoveDNSZone("example.com") },
				Config:      withoutZone,
				ExpectError: regexp.MustCompile(`(?s)Could not create the DNS records.*record "host".*404`),
			},
			{
				PreConfig: func() { fake.AddDNSZone("example.com") },
				Config:    withoutZone,
				Check:     expectDNSRecords(t, fake, "example.com", wanted),
			},
			{
				// Taking the records out of the configuration works as well when
				// there is no zone left to delete them from.
				PreConfig: func() { fake.RemoveDNSZone("example.com") },
				Config:    against(fake),
			},
		},
	})
}

// Between the plan and the apply nothing is read again, so here the deletion
// itself meets the missing zone.
func TestDNSRecordsZoneThatGoesBeforeTheyAreDeleted(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDNSZone("example.com")
	config := against(fake) + `
resource "contabo_dns_records" "mail" {
  zone_name = "example.com"
  records   = { host = { name = "mail", type = "A", data = "192.0.2.1" } }
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config},
			{
				Config: against(fake),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					afterPlanning(func() { fake.RemoveDNSZone("example.com") }),
				}},
			},
		},
	})
	if n := fake.Calls()["bulkDeleteDnsZoneRecords"]; n != 1 {
		t.Errorf("bulkDeleteDnsZoneRecords called %d times, want once: the test must reach the deletion", n)
	}
}

// afterPlanning runs between the plan and the apply of a test step.
type afterPlanning func()

func (f afterPlanning) CheckPlan(context.Context, plancheck.CheckPlanRequest, *plancheck.CheckPlanResponse) {
	f()
}
