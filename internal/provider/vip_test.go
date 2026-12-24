package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func TestVipAssignmentResource(t *testing.T) {
	fake := fakeapi.New(t)
	const ip = "203.0.113.10"
	const name = "contabo_vip_assignment.web"
	fake.AddVIP(ip)
	config := func(kind string, server int) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_vip_assignment" "web" {
  ip            = %q
  resource_type = %s
  resource_id   = %d
}`, ip, kind, server)
	}
	isOn := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := fake.VIPServer(ip); got != want {
				return fmt.Errorf("address is on server %q, want %q", got, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("null", 100),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "ip", ip),
					resource.TestCheckResourceAttr(name, "resource_type", "instances"),
					resource.TestCheckResourceAttr(name, "resource_id", "100"),
					isOn("100"),
				),
			},
			{
				ResourceName:                         name,
				ImportState:                          true,
				ImportStateId:                        ip + "/instances/100",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "ip",
			},
			{
				ResourceName:  name,
				ImportState:   true,
				ImportStateId: ip + "/100",
				ExpectError:   regexp.MustCompile(`203.0.113.10/instances/12345`),
			},
			{
				Config:           config(`"bare-metal"`, 200),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionReplace),
				Check:            isOn("200"),
			},
			{
				PreConfig:        func() { fake.AssignVIP(ip, 0) },
				Config:           config(`"bare-metal"`, 200),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionCreate),
				Check:            isOn("200"),
			},
			{
				// Moved elsewhere in the customer panel: it is not taken back
				// without being asked.
				PreConfig:   func() { fake.AssignVIP(ip, 300) },
				Config:      config(`"bare-metal"`, 200),
				ExpectError: regexp.MustCompile(`is\s+on\s+server\s+300`),
			},
		},
	})
	if got := fake.VIPServer(ip); got != "300" {
		t.Errorf("address is on server %q, want it left on 300", got)
	}
}

func TestVipAssignmentRejectsABadAddressBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_vip_assignment" "web" {
  ip          = "2001:db8::1"
  resource_id = 100
}`,
			ExpectError: regexp.MustCompile(`Not an IPv4 address`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestVipDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for i := range 5 {
		fake.AddVIP(fmt.Sprintf("203.0.113.1%d", i))
	}
	fake.AssignVIP("203.0.113.12", 100)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
data "contabo_vips" "all" {}
data "contabo_vips" "free" { resource_type = "null" }
data "contabo_vips" "of_server" { resource_id = "100" }
data "contabo_vips" "listed" { ips = ["203.0.113.10", "203.0.113.14"] }
data "contabo_vips" "none" { type = "floating" }
data "contabo_vip" "used" { ip = "203.0.113.12" }
data "contabo_vip" "free" { ip = "203.0.113.10" }`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_vips.all", "vips.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_vips.free", "vips.#", "4"),
					resource.TestCheckResourceAttr("data.contabo_vips.of_server", "vips.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_vips.of_server", "vips.0.ip", "203.0.113.12"),
					resource.TestCheckResourceAttr("data.contabo_vips.listed", "vips.#", "2"),
					resource.TestCheckResourceAttr("data.contabo_vips.none", "vips.#", "0"),
					resource.TestCheckResourceAttr("data.contabo_vip.used", "resource_id", "100"),
					resource.TestCheckResourceAttr("data.contabo_vip.used", "resource_type", "instances"),
					resource.TestCheckResourceAttr("data.contabo_vip.used", "resource_name", "vmi100"),
					resource.TestCheckResourceAttr("data.contabo_vip.used", "type", "additional"),
					resource.TestCheckResourceAttr("data.contabo_vip.used", "v4.gateway", "203.0.113.1"),
					resource.TestCheckNoResourceAttr("data.contabo_vip.free", "resource_id"),
					resource.TestCheckNoResourceAttr("data.contabo_vip.free", "resource_type"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_vip" "gone" { ip = "198.51.100.1" }`,
				ExpectError: regexp.MustCompile(`Could not read the VIP address`),
			},
		},
	})
}

// Changing the time limits is the one change that is made in place. The address
// must stay on its server meanwhile.
func TestVipAssignmentUpdate(t *testing.T) {
	fake := fakeapi.New(t)
	const ip = "203.0.113.10"
	const name = "contabo_vip_assignment.web"
	fake.AddVIP(ip)
	config := func(timeouts string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_vip_assignment" "web" {
  ip          = %q
  resource_id = 100
  %s
}`, ip, timeouts)
	}
	same := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(name, "ip", ip),
		resource.TestCheckResourceAttr(name, "resource_type", "instances"),
		resource.TestCheckResourceAttr(name, "resource_id", "100"),
		called(fake, "assignIp", 1), called(fake, "unassignIp", 0))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config(`timeouts { create = "1m" }`), Check: same},
			{
				Config:           config("timeouts {\n    create = \"2m\"\n    delete = \"3m\"\n  }"),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(same,
					resource.TestCheckResourceAttr(name, "timeouts.create", "2m"),
					resource.TestCheckResourceAttr(name, "timeouts.delete", "3m")),
			},
			{
				Config:           config(""),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionUpdate),
				Check:            resource.ComposeAggregateTestCheckFunc(same, resource.TestCheckNoResourceAttr(name, "timeouts.create")),
			},
		},
	})
}
