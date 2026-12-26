package provider

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func plannedDNS(address string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
}

func TestDNSZoneResource(t *testing.T) {
	fake := fakeapi.New(t)
	zone := func(name string) string {
		return against(fake) + `resource "contabo_dns_zone" "main" { zone_name = "` + name + `" }`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: zone("example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("contabo_dns_zone.main", "zone_name", "example.com"),
					resource.TestCheckResourceAttr("contabo_dns_zone.main", "tenant_id", "DE"),
					resource.TestCheckResourceAttr("contabo_dns_zone.main", "customer_id", "54321"),
				),
			},
			{
				ResourceName:                         "contabo_dns_zone.main",
				ImportState:                          true,
				ImportStateId:                        "example.com",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "zone_name",
			},
			{
				PreConfig:        func() { fake.RemoveDNSZone("example.com") },
				Config:           zone("example.com"),
				ConfigPlanChecks: plannedDNS("contabo_dns_zone.main", plancheck.ResourceActionCreate),
			},
			{
				Config:           zone("example.org"),
				ConfigPlanChecks: plannedDNS("contabo_dns_zone.main", plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr("contabo_dns_zone.main", "zone_name", "example.org"),
			},
		},
	})
	if calls := fake.Calls(); calls["deleteDnsZone"] != 2 {
		t.Errorf("deleteDnsZone called %d times, want twice: for the replaced zone and at the end", calls["deleteDnsZone"])
	}
}

func TestDNSZoneResourceRejectsABadNameBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	var steps []resource.TestStep
	for _, name := range []string{"example.com.", "Example.com", "example"} {
		steps = append(steps, resource.TestStep{
			Config:      against(fake) + `resource "contabo_dns_zone" "main" { zone_name = "` + name + `" }`,
			ExpectError: regexp.MustCompile(`must be a domain name`),
		})
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func dnsZoneConfig(fake *fakeapi.Server, name, more string) string {
	return against(fake) + asResource("contabo_dns_zone", "\n  zone_name = \""+name+"\"\n  "+more)
}

const testZone, force = "contabo_dns_zone.it", "force_destroy = true"

func TestDNSZoneWithRecordsIsDestroyedOnlyByForce(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	var changes int
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: dnsZoneConfig(fake, "example.com", ""),
				Check:  resource.TestCheckNoResourceAttr(testZone, "force_destroy"),
			},
			{
				PreConfig: func() {
					for _, name := range []string{"a", "b", "c", "d", "e"} {
						fake.AddDNSRecord("example.com", name+".example.com", "A", "192.0.2.1")
					}
				},
				Config:      against(fake),
				ExpectError: regexp.MustCompile(`(?s)Could not delete the DNS zone.*example\.com\s+still\s+has\s+5\s+records.*force_destroy\s+=\s+true.*tofu\s+apply`),
			},
			{
				// The setting counts only once it is applied, so it is no help
				// in the same step as the change that destroys the zone.
				PreConfig: func() {
					if n := fake.Calls()["deleteDnsZone"]; n != 0 {
						t.Errorf("deleteDnsZone called %d times for a zone with records", n)
					}
				},
				Config:      dnsZoneConfig(fake, "example.org", force),
				ExpectError: regexp.MustCompile(`still\s+has\s+5\s+records`),
			},
			{
				PreConfig:        func() { changes = fake.Changes() },
				Config:           dnsZoneConfig(fake, "example.com", force),
				ConfigPlanChecks: planned(testZone, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testZone, "force_destroy", "true"),
					resource.TestCheckResourceAttr(testZone, "tenant_id", "DE"),
					func(*terraform.State) error {
						if n := fake.Changes() - changes; n != 0 {
							return fmt.Errorf("setting force_destroy sent Contabo %d calls that change something", n)
						}
						return nil
					},
				),
			},
			{
				Config:           dnsZoneConfig(fake, "example.org", ""),
				ConfigPlanChecks: planned(testZone, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					called(fake, "deleteDnsZoneRecord", 5), called(fake, "deleteDnsZone", 1),
					resource.TestCheckResourceAttr(testZone, "zone_name", "example.org"),
				),
			},
		},
	})
}

// Records in the same configuration are destroyed before the zone they refer to.
func TestDNSZoneGoesAfterItsOwnRecordsWithoutForce(t *testing.T) {
	fake := fakeapi.New(t)
	config := func(name string) string {
		return dnsZoneConfig(fake, name, "") + `
resource "contabo_dns_record" "www" {
  zone_name = contabo_dns_zone.it.zone_name
  name      = "www"
  type      = "A"
  data      = "192.0.2.1"
}
resource "contabo_dns_records" "mail" {
  zone_name = contabo_dns_zone.it.zone_name
  records = {
    host = { name = "mail", type = "A", data = "192.0.2.2" }
    mx   = { type = "MX", prio = 10, data = "mail.example.com" }
  }
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config("example.com")},
			{
				Config:           config("example.org"),
				ConfigPlanChecks: planned(testZone, plancheck.ResourceActionReplace),
				Check:            called(fake, "deleteDnsZone", 1),
			},
			{Config: against(fake), Check: called(fake, "deleteDnsZone", 2)},
		},
	})
}

// Contabo may list records of its own in a zone. Whether they are in the way is
// for Contabo to say, but only if nobody else can have made them.
func TestDNSZoneWithRecordsContaboMayHaveMade(t *testing.T) {
	fake := fakeapi.New(t)
	var delegation, host int64
	stops := func(prepare func()) resource.TestStep {
		return resource.TestStep{
			PreConfig: prepare, Config: against(fake),
			ExpectError: regexp.MustCompile(`(?s)still\s+has\s+1\s+record\.\s+Nothing\s+was\s+deleted`),
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: dnsZoneConfig(fake, "example.com", "")},
			stops(func() {
				fake.AddDNSRecord("example.com", "example.com", "SOA", "ns1.contabo.net")
				fake.AddDNSRecord("example.com", "example.com", "NS", "ns1.contabo.net")
				delegation = fake.AddDNSRecord("example.com", "sub.example.com", "NS", "ns.example.net")
			}),
			stops(func() {
				fake.RemoveDNSRecord("example.com", delegation)
				host = fake.AddDNSRecord("example.com", "example.com", "TLSA", "3 1 1 00")
			}),
			{
				PreConfig: func() {
					if n := fake.Calls()["deleteDnsZone"]; n != 0 {
						t.Errorf("deleteDnsZone called %d times for a zone with records of a user", n)
					}
					fake.RemoveDNSRecord("example.com", host)
				},
				Config:      against(fake),
				ExpectError: regexp.MustCompile(`(?s)still\s+has\s+2\s+records\..*422\s+Unprocessable`),
			},
			{
				Config: dnsZoneConfig(fake, "example.com", force),
				Check:  called(fake, "deleteDnsZone", 1),
			},
			{Config: against(fake), Check: called(fake, "deleteDnsZone", 2)},
		},
	})
}

func TestDNSZoneWhoseRecordsAreNotFound(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: dnsZoneConfig(fake, "example.com", "")},
			{
				PreConfig:   func() { fake.Misanswer("retrieveDnsZoneRecordsList", http.StatusNotFound) },
				Config:      against(fake),
				ExpectError: regexp.MustCompile(`(?s)Could not list the records of the DNS zone.*404`),
			},
			{
				PreConfig:        func() { fake.Accept() },
				Config:           dnsZoneConfig(fake, "example.com", ""),
				ConfigPlanChecks: planned(testZone, plancheck.ResourceActionNoop),
			},
			{
				Config: against(fake),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(testZone, plancheck.ResourceActionDestroy),
					afterPlanning(func() { fake.RemoveDNSZone("example.com") }),
				}},
				Check: called(fake, "deleteDnsZone", 0),
			},
		},
	})
}

// The old zone keeps the setting it had when the new one took its place.
func TestDNSZoneAlreadyReplacedIsDeletedOnceItIsEmpty(t *testing.T) {
	fake := fakeapi.New(t)
	const newFirst = "\n  lifecycle { create_before_destroy = true }"
	var id int64
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: dnsZoneConfig(fake, "example.com", newFirst)},
			{
				PreConfig:   func() { id = fake.AddDNSRecord("example.com", "a.example.com", "A", "192.0.2.1") },
				Config:      dnsZoneConfig(fake, "example.org", newFirst),
				ExpectError: regexp.MustCompile(`(?s)create_before_destroy.*only\s+deleting\s+the\s+records\s+helps`),
			},
			{
				Config:      dnsZoneConfig(fake, "example.org", force+newFirst),
				ExpectError: regexp.MustCompile(`example\.com\s+still\s+has\s+1\s+record`),
			},
			{
				PreConfig: func() { fake.RemoveDNSRecord("example.com", id) },
				Config:    dnsZoneConfig(fake, "example.org", force+newFirst),
				Check:     called(fake, "deleteDnsZone", 1),
			},
		},
	})
}

func TestDNSZoneForceNamesRefusedRecordsWhateverTheZoneAnswers(t *testing.T) {
	fake := fakeapi.New(t)
	named := func(status string) *regexp.Regexp {
		return regexp.MustCompile(`(?s)` + status + `.*a\.example\.com\s+A.*403\s+Forbidden.*Other\s+records\s+may\s+already\s+be\s+deleted`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: dnsZoneConfig(fake, "example.com", force)},
			{
				PreConfig: func() {
					fake.AddDNSRecord("example.com", "a.example.com", "A", "192.0.2.1")
					fake.Refuse("deleteDnsZoneRecord")
					fake.Misanswer("deleteDnsZone", http.StatusConflict)
				},
				Config:      against(fake),
				ExpectError: named(`409\s+Conflict`),
			},
			{
				// Nor can the records that are left be listed.
				PreConfig: func() {
					fake.Misanswer("deleteDnsZone", http.StatusUnprocessableEntity)
					fake.RefuseAfter("deleteDnsZone", "retrieveDnsZoneRecordsList")
				},
				Config:      against(fake),
				ExpectError: named(`422\s+Unprocessable`),
			},
			{
				PreConfig: func() {
					if !slices.Contains(fake.Refused(), "retrieveDnsZoneRecordsList") {
						t.Error("the records were not listed a second time")
					}
					fake.Accept()
				},
				Config: against(fake),
			},
		},
	})
}

func TestDNSZoneForceWhenARefusedRecordIsNotInTheWay(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: dnsZoneConfig(fake, "example.com", force)},
			{
				PreConfig: func() {
					fake.AddDNSRecord("example.com", "example.com", "NS", "ns1.contabo.net")
					fake.AddDNSRecord("example.com", "a.example.com", "A", "192.0.2.1")
					fake.Refuse("deleteDnsZoneRecord")
					// The stand-in itself does not delete a zone with records.
					fake.Misanswer("deleteDnsZone", http.StatusNoContent)
				},
				Config: against(fake),
				Check:  resource.ComposeAggregateTestCheckFunc(called(fake, "deleteDnsZoneRecord", 2), called(fake, "deleteDnsZone", 1)),
			},
		},
	})
}

func TestDNSZoneForceWhenRecordsAreAlreadyGone(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: dnsZoneConfig(fake, "example.com", force)},
			{
				PreConfig: func() {
					fake.AddDNSRecord("example.com", "a.example.com", "A", "192.0.2.1")
					fake.AddDNSRecord("example.com", "b.example.com", "A", "192.0.2.1")
					// As if somebody else had been quicker each time.
					fake.Misreport("deleteDnsZoneRecord", http.StatusNotFound)
				},
				Config: against(fake),
				Check:  resource.ComposeAggregateTestCheckFunc(called(fake, "deleteDnsZoneRecord", 2), called(fake, "deleteDnsZone", 1)),
			},
		},
	})
}

func TestDNSZoneForceWhenContaboKeepsRecords(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: dnsZoneConfig(fake, "example.com", force)},
			{
				PreConfig: func() {
					fake.AddDNSRecord("example.com", "a.example.com", "A", "192.0.2.1")
					fake.AddDNSRecord("example.com", "b.example.com", "TXT", "text")
					fake.Refuse("deleteDnsZoneRecord")
				},
				Config:      against(fake),
				ExpectError: regexp.MustCompile(`(?s)still\s+has\s+2\s+records.*a\.example\.com\s+A.*403\s+Forbidden.*b\.example\.com\s+TXT`),
			},
			{
				// An unclear answer is no reason to go on with the next record.
				PreConfig: func() {
					fake.Accept()
					fake.Misanswer("deleteDnsZoneRecord", http.StatusInternalServerError)
				},
				Config:      against(fake),
				ExpectError: regexp.MustCompile(`(?s)Could not delete the records of the DNS zone.*500`),
			},
			{
				PreConfig:        func() { fake.Accept() },
				Config:           dnsZoneConfig(fake, "example.com", force),
				ConfigPlanChecks: planned(testZone, plancheck.ResourceActionNoop),
				Check:            resource.ComposeAggregateTestCheckFunc(called(fake, "deleteDnsZoneRecord", 3), called(fake, "deleteDnsZone", 1)),
			},
			{
				PreConfig:   func() { fake.Refuse("retrieveDnsZoneRecordsList") },
				Config:      against(fake),
				ExpectError: refusal("list the records of the DNS zone before deleting it"),
			},
			{
				PreConfig: func() { fake.Accept() },
				Config:    against(fake),
				Check:     called(fake, "deleteDnsZone", 2),
			},
		},
	})
}

func TestDNSZoneImportedWithoutForceDestroy(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDNSZone("example.com")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: dnsZoneConfig(fake, "example.com", "") + `
import {
  to = contabo_dns_zone.it
  id = "example.com"
}`,
				ConfigPlanChecks: planned(testZone, plancheck.ResourceActionNoop),
				Check:            resource.TestCheckNoResourceAttr(testZone, "force_destroy"),
			},
			{
				Config:           dnsZoneConfig(fake, "example.com", force),
				ConfigPlanChecks: planned(testZone, plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr(testZone, "customer_id", "54321"),
			},
		},
	})
}

func TestDNSZoneDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for _, name := range []string{"a.com", "b.com", "c.org", "d.com", "e.org"} {
		fake.AddDNSZone(name)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
data "contabo_dns_zones" "all" {}
data "contabo_dns_zones" "org" { zone_name = ".org" }
data "contabo_dns_zones" "mine" {
  customer_id = "54321"
  tenant_id   = "DE"
}
data "contabo_dns_zones" "other" { tenant_id = "INT" }
data "contabo_dns_zone" "one" { zone_name = "c.org" }`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_dns_zones.all", "dns_zones.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_dns_zones.all", "dns_zones.4.zone_name", "e.org"),
					resource.TestCheckResourceAttr("data.contabo_dns_zones.org", "dns_zones.#", "2"),
					resource.TestCheckResourceAttr("data.contabo_dns_zones.mine", "dns_zones.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_dns_zones.other", "dns_zones.#", "0"),
					resource.TestCheckResourceAttr("data.contabo_dns_zone.one", "customer_id", "54321"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_dns_zone" "gone" { zone_name = "gone.com" }`,
				ExpectError: regexp.MustCompile(`Could not read the DNS zone`),
			},
		},
	})
}
