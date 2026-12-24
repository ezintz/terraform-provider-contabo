package provider

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func TestPrivateNetworkResource(t *testing.T) {
	fake := fakeapi.New(t)
	const name = "contabo_private_network.backend"
	var id string
	config := func(attributes string) string {
		return against(fake) + "resource \"contabo_private_network\" \"backend\" {\n" + attributes + "\n}"
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config(`name = "backend"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					remember(name, "id", &id),
					resource.TestCheckResourceAttr(name, "name", "backend"),
					resource.TestCheckResourceAttr(name, "description", ""),
					resource.TestCheckResourceAttr(name, "region", "EU"),
					resource.TestCheckResourceAttr(name, "region_name", "European Union"),
					resource.TestCheckResourceAttr(name, "data_center", "European Union 1"),
					resource.TestCheckResourceAttr(name, "cidr", "10.0.0.0/22"),
					resource.TestCheckResourceAttr(name, "available_ips", "1022"),
					resource.TestCheckResourceAttr(name, "created_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(name, "tenant_id", "DE"),
					resource.TestCheckResourceAttrSet(name, "customer_id"),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config: config("name = \"database\"\ndescription = \"Replication\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					unchanged(name, "id", &id),
					resource.TestCheckResourceAttr(name, "name", "database"),
					resource.TestCheckResourceAttr(name, "description", "Replication"),
				),
			},
			{
				Config:           config("name = \"database\"\nregion = \"US-east\""),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					remember(name, "id", &id),
					resource.TestCheckResourceAttr(name, "region", "US-east"),
				),
			},
			{
				PreConfig: func() {
					number, _ := strconv.ParseInt(id, 10, 64)
					fake.RemovePrivateNetwork(number)
				},
				Config:           config("name = \"database\"\nregion = \"US-east\""),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionCreate),
			},
		},
	})
}

func TestPrivateNetworkRejectsABadNameBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      against(fake) + `resource "contabo_private_network" "backend" { name = "my network" }`,
			ExpectError: regexp.MustCompile(`may only contain`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestPrivateNetworkAssignmentResource(t *testing.T) {
	fake := fakeapi.New(t)
	first, second := fake.AddPrivateNetwork("first", "EU"), fake.AddPrivateNetwork("second", "EU")
	fake.AssignPrivateNetwork(second, 200)
	const name = "contabo_private_network_assignment.db"
	config := func(server int) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_private_network_assignment" "db" {
  private_network_id = %d
  instance_id        = %d
}`, first, server)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config(100),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "private_network_id", strconv.FormatInt(first, 10)),
					resource.TestCheckResourceAttr(name, "instance_id", "100"),
					resource.TestCheckResourceAttr(name, "status", "reinstall"),
					resource.TestCheckResourceAttr(name, "private_ips.#", "1"),
					resource.TestCheckResourceAttr(name, "private_ips.0", "10.0.0.2"),
				),
			},
			{
				ResourceName:                         name,
				ImportState:                          true,
				ImportStateId:                        fmt.Sprintf("%d/100", first),
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "private_network_id",
			},
			{
				ResourceName:  name,
				ImportState:   true,
				ImportStateId: "backend/100",
				ExpectError:   regexp.MustCompile(`<private network id>/<instance id>`),
			},
			{
				Config:           config(200),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(name, "status", "restart"),
			},
			{
				PreConfig:        func() { fake.UnassignPrivateNetwork(first, 200) },
				Config:           config(200),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionCreate),
			},
			{
				PreConfig:   func() { fake.BreakServer(300) },
				Config:      config(300),
				ExpectError: regexp.MustCompile(`reinstallation\s+failed:\s+The\s+host\s+does\s+not\s+answer`),
			},
		},
	})
	if n := fake.Calls()["unassignInstancePrivateNetwork"]; n != 3 {
		t.Errorf("servers were taken out %d times, want 3: twice by a replacement and once at the end", n)
	}
}

func TestPrivateNetworkDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for i := range 4 {
		fake.AddPrivateNetwork(fmt.Sprintf("net-%d", i), "EU")
	}
	id := fake.AddPrivateNetwork("asia", "SIN")
	fake.AssignPrivateNetwork(id, 100)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_private_networks" "all" {}
data "contabo_private_networks" "asia" { region = "SIN" }
data "contabo_private_networks" "named" { name = "net-3" }
data "contabo_private_networks" "place" { data_center = "European Union 1" }
data "contabo_private_networks" "of_server" { instance_ids = [100] }
data "contabo_private_network" "asia" { id = %d }`, id),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_private_networks.all", "private_networks.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_private_networks.asia", "private_networks.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_private_networks.named", "private_networks.0.name", "net-3"),
					resource.TestCheckResourceAttr("data.contabo_private_networks.place", "private_networks.#", "4"),
					resource.TestCheckResourceAttr("data.contabo_private_networks.of_server", "private_networks.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_private_network.asia", "name", "asia"),
					resource.TestCheckResourceAttr("data.contabo_private_network.asia", "instances.0.instance_id", "100"),
					resource.TestCheckResourceAttr("data.contabo_private_network.asia", "instances.0.status", "ok"),
					resource.TestCheckResourceAttr("data.contabo_private_network.asia", "instances.0.private_ip_config.v4.0.ip", "10.0.0.2"),
					resource.TestCheckResourceAttr("data.contabo_private_network.asia", "instances.0.ip_config.v6.ip", "2001:db8::7"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_private_network" "gone" { id = 42 }`,
				ExpectError: regexp.MustCompile(`Could not read the private network`),
			},
		},
	})
}

func TestPrivateNetworkWithItsServer(t *testing.T) {
	fake := fakeapi.New(t)
	config := against(fake) + `
resource "contabo_private_network" "backend" { name = "backend" }
resource "contabo_private_network_assignment" "db" {
  private_network_id = contabo_private_network.backend.id
  instance_id        = 100
  timeouts {
    create = "1m"
    delete = "1m"
  }
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		CheckDestroy: func(*terraform.State) error {
			if n := fake.Calls()["deletePrivateNetwork"]; n != 1 {
				return fmt.Errorf("deletePrivateNetwork called %d times, want once", n)
			}
			return nil
		},
		Steps: []resource.TestStep{{Config: config}},
	})
}

// Changing the time limits is the one change that is made in place. Taking the
// server out and adding it again could require a reinstallation.
func TestPrivateNetworkAssignmentUpdate(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddPrivateNetwork("backend", "EU")
	const name = "contabo_private_network_assignment.db"
	config := func(timeouts string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_private_network_assignment" "db" {
  private_network_id = %d
  instance_id        = 100
  %s
}`, id, timeouts)
	}
	same := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(name, "private_network_id", strconv.FormatInt(id, 10)),
		resource.TestCheckResourceAttr(name, "instance_id", "100"),
		resource.TestCheckResourceAttr(name, "status", "reinstall"),
		resource.TestCheckResourceAttr(name, "private_ips.0", "10.0.0.2"),
		called(fake, "assignInstancePrivateNetwork", 1), called(fake, "unassignInstancePrivateNetwork", 0))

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
