package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func TestPTRRecordOfAnIPv4Address(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddPTR("192.0.2.10", "vmd1.contaboserver.net")
	fake.AddPTR("192.0.2.11", "vmd2.contaboserver.net")
	const address = "contabo_ptr_record.mail"
	config := func(ip, name string) string {
		return against(fake) + `
resource "contabo_ptr_record" "mail" {
  ip  = "` + ip + `"
  ptr = "` + name + `"
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("192.0.2.10", "mail.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "ip", "192.0.2.10"),
					resource.TestCheckResourceAttr(address, "ptr", "mail.example.com"),
					resource.TestCheckResourceAttr(address, "ttl", "3600"),
					resource.TestCheckResourceAttr(address, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(address, "customer_id", "54321"),
				),
			},
			{
				ResourceName:                         address,
				ImportState:                          true,
				ImportStateId:                        "192.0.2.10",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "ip",
			},
			{
				Config:           config("192.0.2.10", "mail.example.com."),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionNoop),
			},
			{
				Config:           config("192.0.2.10", "mx.example.com"),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionUpdate),
			},
			{
				Config:           config("192.0.2.11", "mx.example.com"),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionReplace),
			},
		},
	})
	for _, ip := range []string{"192.0.2.10", "192.0.2.11"} {
		if got := fake.PTR(ip); got != "mx.example.com" {
			t.Errorf("%s has the name %q after the destroy, want the last one set", ip, got)
		}
	}
	if calls := fake.Calls(); calls["createPtrRecord"]+calls["deletePtrRecord"] != 0 {
		t.Errorf("an IPv4 name was created or deleted, which Contabo allows for IPv6 only: %v", calls)
	}
}

func TestPTRRecordOfAnIPv6Address(t *testing.T) {
	fake := fakeapi.New(t)
	const address = "contabo_ptr_record.mail"
	config := func(ip, rest string) string {
		return against(fake) + `
resource "contabo_ptr_record" "mail" {
  ip = "` + ip + `"
` + rest + `
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("2001:db8::10", `ptr = "mail.example.com"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "ip", "2001:db8::10"),
					resource.TestCheckResourceAttr(address, "ttl", "86400"),
				),
			},
			{
				// Imported in the short spelling and kept in it.
				ResourceName:                         address,
				ImportState:                          true,
				ImportStateId:                        "2001:db8::10",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "ip",
			},
			{
				Config:           config("2001:0db8:0:0:0:0:0:10", `ptr = "mail.example.com"`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionNoop),
			},
			{
				Config:           config("2001:db8::10", `ptr = "mx.example.com"`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr(address, "ptr", "mx.example.com"),
			},
			{
				Config:           config("2001:db8::10", "ptr = \"mx.example.com\"\nttl = 600"),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(address, "ttl", "600"),
			},
			{
				PreConfig:        func() { fake.RemovePTR("2001:db8::10") },
				Config:           config("2001:db8::10", "ptr = \"mx.example.com\"\nttl = 600"),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionCreate),
			},
		},
	})
	if got := fake.PTR("2001:db8::10"); got != "" {
		t.Errorf("the name %q is still there after the destroy", got)
	}
}

func TestPTRRecordRejectsBadValuesBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	var steps []resource.TestStep
	for body, problem := range map[string]string{
		"ip = \"192.0.2.0/24\"\nptr = \"mail.example.com\"":           `Not an IP address`,
		"ip = \"192.0.2.10\"\nptr = \"mail\"":                         `must be a full host name`,
		"ip = \"192.0.2.10\"\nptr = \"mail.example.com\"\nttl = 3600": `ttl cannot be set`,
	} {
		steps = append(steps, resource.TestStep{
			Config:      against(fake) + "resource \"contabo_ptr_record\" \"mail\" {\n" + body + "\n}",
			ExpectError: regexp.MustCompile(problem),
		})
	}
	steps = append(steps, resource.TestStep{
		Config:      against(fake) + `data "contabo_ptr_records" "all" {}`,
		ExpectError: regexp.MustCompile(`(?s)At least one`),
	})
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestPTRRecordDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for ip, name := range map[string]string{
		"192.0.2.1": "a.example.com", "192.0.2.2": "b.example.com", "192.0.2.3": "c.example.org",
		"192.0.2.4": "d.example.com", "2001:db8::1": "a.example.com",
	} {
		fake.AddPTR(ip, name)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
data "contabo_ptr_records" "all" {
  customer_id = "54321"
  tenant_id   = "DE"
}
data "contabo_ptr_records" "some" { ips = ["2001:db8::1", "192.0.2.3"] }
data "contabo_ptr_records" "org" {
  customer_id = "54321"
  search      = "example.org"
}
data "contabo_ptr_record" "one" { ip = "2001:db8::1" }`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_ptr_records.all", "ptr_records.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_ptr_records.some", "ptr_records.#", "2"),
					resource.TestCheckResourceAttr("data.contabo_ptr_records.some", "ptr_records.0.ip", "2001:db8::1"),
					resource.TestCheckResourceAttr("data.contabo_ptr_records.some", "ptr_records.1.ptr", "c.example.org"),
					resource.TestCheckResourceAttr("data.contabo_ptr_records.org", "ptr_records.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_ptr_record.one", "ptr", "a.example.com"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_ptr_record" "gone" { ip = "192.0.2.200" }`,
				ExpectError: regexp.MustCompile(`Could not read the reverse DNS name`),
			},
		},
	})
}
