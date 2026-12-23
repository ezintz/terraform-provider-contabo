package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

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
