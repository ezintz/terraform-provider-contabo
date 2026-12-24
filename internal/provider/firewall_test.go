package provider

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func init() { pollEvery = 10 * time.Millisecond }

func remember(name, attribute string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		*into = s.RootModule().Resources[name].Primary.Attributes[attribute]
		return nil
	}
}

func unchanged(name, attribute string, was *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if got := s.RootModule().Resources[name].Primary.Attributes[attribute]; got != *was {
			return fmt.Errorf("%s was replaced: %s %s, was %s", name, attribute, got, *was)
		}
		return nil
	}
}

func planned(name string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(name, action)}}
}

func sshFromAnywhere() contabo.FirewallRuleRequest {
	return contabo.FirewallRuleRequest{
		Protocol: "tcp", DestPorts: []string{"22"}, Action: "accept", Status: "active",
		SrcCidr: contabo.SrcCidr{Ipv4: &[]string{"0.0.0.0/0"}},
	}
}

func TestFirewallResource(t *testing.T) {
	fake := fakeapi.New(t)
	var id string
	const name = "contabo_firewall.web"
	const twoRules = `
resource "contabo_firewall" "web" {
  name = "web"
  rules = { inbound = [
    {
      protocol     = "tcp"
      dest_ports   = ["443", "80", "8000-8100"]
      src_cidr     = { ipv4 = ["AnyIPv4", "10.1.2.3/8"], ipv6 = ["AnyIPv6"] }
      display_name = "HTTP"
    },
    { protocol = "icmp" },
  ] }
}`
	const oneRule = `
resource "contabo_firewall" "web" {
  name        = "web-servers"
  description = "HTTP only"
  status      = "inactive"
  rules = { inbound = [
    { protocol = "", src_cidr = { ipv6 = ["2001:db8::/32"] }, status = "inactive" },
  ] }
}`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				// The test library plans again after each step and fails on any
				// difference. The stand-in returns AnyIPv4 as 0.0.0.0/0 and
				// leaves empty sources out, so this covers both.
				Config: against(fake) + twoRules,
				Check: resource.ComposeAggregateTestCheckFunc(
					remember(name, "id", &id),
					resource.TestCheckResourceAttr(name, "name", "web"),
					resource.TestCheckResourceAttr(name, "description", ""),
					resource.TestCheckResourceAttr(name, "status", "active"),
					resource.TestCheckResourceAttr(name, "rules.inbound.#", "2"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.protocol", "tcp"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.dest_ports.0", "443"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.src_cidr.ipv4.0", "AnyIPv4"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.src_cidr.ipv4.1", "10.1.2.3/8"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.src_cidr.ipv6.0", "AnyIPv6"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.action", "accept"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.status", "active"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.display_name", "HTTP"),
					resource.TestCheckResourceAttr(name, "rules.inbound.1.protocol", "icmp"),
					resource.TestCheckResourceAttr(name, "rules.inbound.1.dest_ports.#", "0"),
					resource.TestCheckResourceAttr(name, "rules.inbound.1.src_cidr.ipv4.#", "0"),
					resource.TestCheckResourceAttr(name, "created_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(name, "updated_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(name, "tenant_id", "DE"),
					resource.TestCheckResourceAttrSet(name, "customer_id"),
					func(*terraform.State) error {
						label := "HTTP"
						want := []contabo.FirewallRuleRequest{
							{Protocol: "tcp", DestPorts: []string{"443", "80", "8000-8100"}, Action: "accept", Status: "active", DisplayName: &label,
								SrcCidr: contabo.SrcCidr{Ipv4: &[]string{"AnyIPv4", "10.1.2.3/8"}, Ipv6: &[]string{"AnyIPv6"}}},
							{Protocol: "icmp", DestPorts: []string{}, Action: "accept", Status: "active",
								SrcCidr: contabo.SrcCidr{Ipv4: &[]string{}, Ipv6: &[]string{}}},
						}
						if got := fake.FirewallRules(id); !reflect.DeepEqual(got, want) {
							return fmt.Errorf("rules sent to Contabo: %+v, want %+v", got, want)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
				// An import has no configuration to take the spelling from.
				ImportStateVerifyIgnore: []string{"rules.inbound.0.src_cidr"},
			},
			{
				// A server someone else put there stays through every change.
				PreConfig: func() { fake.AssignFirewall(id, 555) },
				Config:    against(fake) + oneRule,
				Check: resource.ComposeAggregateTestCheckFunc(
					unchanged(name, "id", &id),
					resource.TestCheckResourceAttr(name, "name", "web-servers"),
					resource.TestCheckResourceAttr(name, "description", "HTTP only"),
					resource.TestCheckResourceAttr(name, "status", "inactive"),
					resource.TestCheckResourceAttr(name, "rules.inbound.#", "1"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.protocol", ""),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.status", "inactive"),
					resource.TestCheckResourceAttr(name, "rules.inbound.0.src_cidr.ipv6.0", "2001:db8::/32"),
					func(*terraform.State) error {
						if got := fake.FirewallServers(id); !slices.Equal(got, []int64{555}) {
							return fmt.Errorf("servers on the firewall: %v, want 555 untouched", got)
						}
						return nil
					},
				),
			},
			{
				// A rule opened in the customer panel is closed again.
				PreConfig:        func() { fake.SetFirewallRules(id, sshFromAnywhere()) },
				Config:           against(fake) + oneRule,
				ConfigPlanChecks: planned(name, plancheck.ResourceActionUpdate),
				Check: func(*terraform.State) error {
					if got := fake.FirewallRules(id); len(got) != 1 || got[0].Protocol != "" {
						return fmt.Errorf("rules after repair: %+v", got)
					}
					return nil
				},
			},
			{
				PreConfig:        func() { fake.RemoveFirewall(id) },
				Config:           against(fake) + oneRule,
				ConfigPlanChecks: planned(name, plancheck.ResourceActionCreate),
			},
		},
	})
	if n := fake.Calls()["deleteFirewall"]; n != 1 {
		t.Errorf("deleteFirewall called %d times, want once when the test destroyed the firewall", n)
	}
}

func TestFirewallNameChangeLeavesTheRulesAlone(t *testing.T) {
	fake := fakeapi.New(t)
	config := func(name string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_firewall" "web" {
  name  = %q
  rules = { inbound = [] }
}`, name)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps:                    []resource.TestStep{{Config: config("web")}, {Config: config("www")}},
	})
	if calls := fake.Calls(); calls["putFirewall"] != 0 || calls["patchFirewall"] != 1 {
		t.Errorf("a new name was sent with %d rule changes and %d other changes, want 0 and 1", calls["putFirewall"], calls["patchFirewall"])
	}
}

func TestFirewallChangeReportsAServerItDidNotReach(t *testing.T) {
	fake := fakeapi.New(t)
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
resource "contabo_firewall" "web" {
  name  = "web"
  rules = { inbound = [] }
}`,
				Check: remember("contabo_firewall.web", "id", &id),
			},
			{
				PreConfig: func() {
					fake.AssignFirewall(id, 555)
					fake.BreakServer(555)
				},
				Config: against(fake) + `
resource "contabo_firewall" "web" {
  name  = "web"
  rules = { inbound = [{ protocol = "tcp", dest_ports = ["22"] }] }
}`,
				ExpectError: regexp.MustCompile(`(?s)not in effect on a server.*server\s+555\s+failed:\s+The\s+host\s+does\s+not\s+answer`),
			},
			{
				// Contabo refuses to delete a firewall with a server on it.
				PreConfig: func() { fake.UnassignFirewall(id, 555) },
				Config:    against(fake),
			},
		},
	})
}

func TestFirewallRejectsWrongValuesBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	for _, wrong := range []struct{ rule, message string }{
		{`{ protocol = "sctp" }`, `value must be one of`},
		{`{ dest_ports = ["22"] }`, `"protocol" is required`},
		{`{ protocol = "icmp", dest_ports = ["22"] }`, `ICMP has no ports`},
		{`{ protocol = "tcp", dest_ports = ["99999"] }`, `Not a port`},
		{`{ protocol = "tcp", dest_ports = ["90-80"] }`, `Not a port`},
		{`{ protocol = "tcp", src_cidr = { ipv4 = ["AnyIPv6"] } }`, `Not an address range`},
		{`{ protocol = "tcp", src_cidr = { ipv4 = ["10.0.0.1"] } }`, `Not an address range`},
		{`{ protocol = "tcp", src_cidr = { ipv6 = ["10.0.0.0/8"] } }`, `Not an address range`},
		{`{ protocol = "tcp", action = "drop" }`, `value must be one of`},
	} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{{
				Config: against(fake) + `
resource "contabo_firewall" "web" {
  name  = "web"
  rules = { inbound = [` + wrong.rule + `] }
}`,
				ExpectError: regexp.MustCompile(wrong.message),
			}},
		})
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestFirewallAssignmentResource(t *testing.T) {
	fake := fakeapi.New(t)
	other := fake.AddFirewall("other")
	const name = "contabo_firewall_assignment.web"
	config := func(firewall string, server int) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_firewall" "web" {
  name  = "web"
  rules = { inbound = [{ protocol = "tcp", dest_ports = ["22"] }] }
}
resource "contabo_firewall_assignment" "web" {
  firewall_id = %s
  instance_id = %d
  timeouts { create = "1m" }
}`, firewall, server)
	}
	var id string
	onFirewall := func(want ...int64) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := fake.FirewallServers(id); !slices.Equal(got, want) {
				return fmt.Errorf("servers on the firewall: %v, want %v", got, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("contabo_firewall.web.id", 100),
				Check: resource.ComposeTestCheckFunc(
					remember(name, "firewall_id", &id),
					resource.TestCheckResourceAttrPair(name, "firewall_id", "contabo_firewall.web", "id"),
					resource.TestCheckResourceAttr(name, "instance_id", "100"),
					resource.TestCheckResourceAttr(name, "status", "ok"),
					onFirewall(100),
				),
			},
			{
				ResourceName:                         name,
				ImportState:                          true,
				ImportStateIdFunc:                    func(*terraform.State) (string, error) { return id + "/100", nil },
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "firewall_id",
				ImportStateVerifyIgnore:              []string{"timeouts"},
			},
			{
				ResourceName:  name,
				ImportState:   true,
				ImportStateId: "100",
				ExpectError:   regexp.MustCompile(`<firewall id>/<instance id>`),
			},
			{
				// Another server on the same firewall is none of its business.
				PreConfig:        func() { fake.AssignFirewall(id, 555) },
				Config:           config("contabo_firewall.web.id", 200),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionReplace),
				Check:            onFirewall(555, 200),
			},
			{
				PreConfig:        func() { fake.UnassignFirewall(id, 200) },
				Config:           config("contabo_firewall.web.id", 200),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionCreate),
				Check:            onFirewall(555, 200),
			},
			{
				PreConfig:        func() { fake.UnassignFirewall(id, 555) },
				Config:           config(fmt.Sprintf("%q", other), 200),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionReplace),
				Check:            onFirewall(),
			},
			{
				// The firewall is destroyed right after its last assignment,
				// which Contabo accepts only once the server is really off it.
				Config: config("contabo_firewall.web.id", 200),
			},
		},
	})
	if left := fake.FirewallServers(other); len(left) != 0 {
		t.Errorf("servers left on the other firewall: %v", left)
	}
}

func TestFirewallAssignmentReportsAFailure(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddFirewall("web")
	fake.BreakServer(100)
	fake.AssignFirewall(id, 200)
	assignment := func(server int) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_firewall_assignment" "web" {
  firewall_id = %q
  instance_id = %d
}`, id, server)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: assignment(200), ExpectError: regexp.MustCompile(`already assigned`)},
			{Config: assignment(100), ExpectError: regexp.MustCompile(`server\s+100\s+failed:\s+The\s+host\s+does\s+not\s+answer`)},
			{
				PreConfig: func() { fake.UnassignFirewall(id, 100) },
				Config:    against(fake),
			},
		},
	})
}

func TestFirewallDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for i := range 4 {
		fake.AddFirewall(fmt.Sprintf("fw-%d", i))
	}
	id := fake.AddFirewall("ssh", sshFromAnywhere())
	fake.AssignFirewall(id, 100)
	for _, preset := range []string{"SSH", "HTTP", "HTTPS", "DNS", "SMTP"} {
		fake.AddPresetRules(preset, "22")
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_firewalls" "all" {}
data "contabo_firewalls" "named" { name = "fw-2" }
data "contabo_firewalls" "of_server" { instance_ids = [7, 100] }
data "contabo_firewall" "ssh" { id = %q }
data "contabo_firewall_preset_rules" "all" {}
data "contabo_firewall_preset_rules" "ssh" { name = "SSH" }
resource "contabo_firewall" "preset" {
  name  = "preset"
  rules = { inbound = data.contabo_firewall_preset_rules.all.preset_rules["SSH"].inbound }
  depends_on = [data.contabo_firewalls.all]
}`, id),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_firewalls.all", "firewalls.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_firewalls.all", "firewalls.4.name", "ssh"),
				resource.TestCheckResourceAttr("data.contabo_firewalls.named", "firewalls.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_firewalls.named", "firewalls.0.name", "fw-2"),
				resource.TestCheckResourceAttr("data.contabo_firewalls.of_server", "firewalls.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_firewalls.of_server", "firewalls.0.id", id),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "name", "ssh"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "status", "active"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "rules.inbound.0.src_cidr.ipv4.0", "0.0.0.0/0"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "rules.inbound.0.src_cidr.ipv6.#", "0"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "instance_status.0.instance_id", "100"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "instance_status.0.status", "ok"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "instances.0.name", "vmi100"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "instances.0.data_center_slug", "EU2"),
				resource.TestCheckResourceAttr("data.contabo_firewall.ssh", "instances.0.ip_config.v4.ip", "203.0.113.7"),
				resource.TestCheckResourceAttr("data.contabo_firewall_preset_rules.all", "preset_rules.%", "5"),
				resource.TestCheckResourceAttr("data.contabo_firewall_preset_rules.ssh", "preset_rules.%", "1"),
				resource.TestCheckResourceAttr("data.contabo_firewall_preset_rules.ssh", "preset_rules.SSH.inbound.0.protocol", "tcp"),
				resource.TestCheckResourceAttr("contabo_firewall.preset", "rules.inbound.0.dest_ports.0", "22"),
			),
		}},
	})
}

func TestFirewallDataSourceFailsForAnUnknownFirewall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      against(fake) + `data "contabo_firewall" "gone" { id = "b943b25a-c8b5-4570-9135-4bbaa7615b81" }`,
			ExpectError: regexp.MustCompile(`Could not read the firewall`),
		}},
	})
}

// Changing the time limits is the one change that is made in place. It must not
// touch the server, which would be without its firewall for a moment.
func TestFirewallAssignmentUpdate(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddFirewall("web")
	const name = "contabo_firewall_assignment.web"
	config := func(timeouts string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_firewall_assignment" "web" {
  firewall_id = %q
  instance_id = 100
  %s
}`, id, timeouts)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config(`timeouts { create = "1m" }`)},
			{
				Config:           config("timeouts {\n    create = \"2m\"\n    delete = \"3m\"\n  }"),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "timeouts.create", "2m"),
					resource.TestCheckResourceAttr(name, "timeouts.delete", "3m"),
					resource.TestCheckResourceAttr(name, "firewall_id", id),
					resource.TestCheckResourceAttr(name, "instance_id", "100"),
					resource.TestCheckResourceAttr(name, "status", "ok"),
					called(fake, "assignInstanceFirewall", 1), called(fake, "unassignInstanceFirewall", 0)),
			},
			{
				Config:           config(""),
				ConfigPlanChecks: planned(name, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "timeouts.create"),
					resource.TestCheckResourceAttr(name, "status", "ok"),
					called(fake, "assignInstanceFirewall", 1), called(fake, "unassignInstanceFirewall", 0)),
			},
		},
	})
}
