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

func handleConfig(fake *fakeapi.Server, kind, lastName, more string) string {
	return against(fake) + fmt.Sprintf(`
resource "contabo_domain_handle" "owner" {
  handle_type = %q
  first_name  = "Jane"
  last_name   = %q
  email       = "jane@example.com"
  gender      = "na"
  address     = { street = "Main Street", street_number = "12", zip_code = "80331", city = "Munich", country = "DE" }
  phone       = { prefix = "+49", number = "891234567" }
  %s
}`, kind, lastName, more)
}

func TestDomainHandleResource(t *testing.T) {
	fake := fakeapi.New(t)
	const it = "contabo_domain_handle.owner"
	var id string
	remember := func(s *terraform.State) error {
		id = s.RootModule().Resources[it].Primary.Attributes["id"]
		return nil
	}
	compare := func(same bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			if got := s.RootModule().Resources[it].Primary.Attributes["id"]; (got == id) != same {
				return fmt.Errorf("handle id is %s and was %s; want the same: %t", got, id, same)
			}
			return nil
		}
	}
	everything := `
  organization           = "Example GmbH"
  alias                  = "main"
  legal_status           = "association"
  fax                    = { prefix = "+49", number = "899999" }
  birth_info             = { date = "1990-05-17", city = "Munich", zip_code = "80331", country = "DE" }
  nic_it_entity_type     = "company"
  pin                    = "MRORSS77T05E472I"
  sidn_legal_form        = "BV"
  sidn_legal_form_reg_no = "12345678"
  is_default             = true`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: handleConfig(fake, "organization", "Doe", everything),
				Check: resource.ComposeAggregateTestCheckFunc(
					remember,
					resource.TestCheckResourceAttr(it, "handle_type", "organization"),
					resource.TestCheckResourceAttr(it, "first_name", "Jane"),
					resource.TestCheckResourceAttr(it, "last_name", "Doe"),
					resource.TestCheckResourceAttr(it, "organization", "Example GmbH"),
					resource.TestCheckResourceAttr(it, "alias", "main"),
					resource.TestCheckResourceAttr(it, "email", "jane@example.com"),
					resource.TestCheckResourceAttr(it, "gender", "na"),
					resource.TestCheckResourceAttr(it, "address.street_number", "12"),
					resource.TestCheckResourceAttr(it, "address.zip_code", "80331"),
					resource.TestCheckNoResourceAttr(it, "address.region"),
					resource.TestCheckResourceAttr(it, "phone.number", "891234567"),
					resource.TestCheckResourceAttr(it, "fax.number", "899999"),
					resource.TestCheckResourceAttr(it, "birth_info.date", "1990-05-17"),
					resource.TestCheckResourceAttr(it, "legal_status", "association"),
					resource.TestCheckResourceAttr(it, "nic_it_entity_type", "company"),
					resource.TestCheckResourceAttr(it, "pin", "MRORSS77T05E472I"),
					resource.TestCheckResourceAttr(it, "sidn_legal_form", "BV"),
					resource.TestCheckResourceAttr(it, "sidn_legal_form_reg_no", "12345678"),
					resource.TestCheckResourceAttr(it, "is_default", "true"),
					resource.TestCheckResourceAttr(it, "tenant_id", "DE"),
					resource.TestCheckResourceAttrSet(it, "customer_id"),
				),
			},
			// Also shows that Contabo holds what the state says.
			{ResourceName: it, ImportState: true, ImportStateVerify: true},
			{
				// Everything optional taken out again, in place.
				Config: handleConfig(fake, "organization", "Doe", `organization = "Example GmbH"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					compare(true),
					resource.TestCheckNoResourceAttr(it, "alias"),
					resource.TestCheckNoResourceAttr(it, "birth_info"),
					resource.TestCheckNoResourceAttr(it, "fax"),
					resource.TestCheckResourceAttr(it, "is_default", "true"),
				),
			},
			{ResourceName: it, ImportState: true, ImportStateVerify: true},
			{
				Config:           handleConfig(fake, "person", "Roe", ""),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					compare(false), remember,
					resource.TestCheckNoResourceAttr(it, "legal_status"),
					resource.TestCheckResourceAttr(it, "is_default", "false"),
				),
			},
			{
				Config: handleConfig(fake, "person", "Roe", "is_default = true"),
				Check:  resource.ComposeAggregateTestCheckFunc(compare(true), resource.TestCheckResourceAttr(it, "is_default", "true")),
			},
			{
				PreConfig:        func() { fake.RemoveDomainHandle(id) },
				Config:           handleConfig(fake, "person", "Roe", ""),
				ConfigPlanChecks: domainAction(it, plancheck.ResourceActionCreate),
				Check:            compare(false),
			},
		},
	})
	if n := fake.Calls()["removeHandle"]; n != 2 {
		t.Errorf("removeHandle called %d times, want twice: for the replacement and at the end", n)
	}
}

func TestDomainHandleResourceRejectsMistakesBeforeAnyCall(t *testing.T) {
	for name, c := range map[string]struct{ kind, more, want string }{
		"unknown type":             {"company", "", `handle_type`},
		"legal status of a person": {"person", `legal_status = "company"`, `no legal status`},
		"empty birth info":         {"person", `birth_info = {}`, `Empty birth_info`},
		"bad date of birth":        {"person", `birth_info = { date = "17.5.1990" }`, `year, month and day`},
		"not the default":          {"person", `is_default = false`, `is_default`},
	} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps:                    []resource.TestStep{{Config: handleConfig(fake, c.kind, "Doe", c.more), ExpectError: regexp.MustCompile(c.want)}},
			})
			if calls := fake.Calls(); len(calls) != 0 {
				t.Errorf("Contabo was called for an invalid configuration: %v", calls)
			}
		})
	}
}

func TestDomainHandleDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	var last string
	for _, name := range []string{"Ann", "Ben", "Cem", "Dan", "Eve"} {
		last = fake.AddDomainHandle(name, "Doe")
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_domain_handles" "all" {}
data "contabo_domain_handles" "some" {
  name          = "Ben"
  search        = "Ben"
  first_name    = "Ben"
  last_name     = "Doe"
  handle_type   = "person"
  countries     = ["AT", "DE"]
  show_defaults = false
}
data "contabo_domain_handles" "none" { countries = ["AT", "CH"] }
data "contabo_domain_handle" "one" { id = %q }`, last),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_domain_handles.all", "domain_handles.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_domain_handles.all", "domain_handles.4.id", last),
				resource.TestCheckResourceAttr("data.contabo_domain_handles.some", "domain_handles.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_domain_handles.some", "domain_handles.0.first_name", "Ben"),
				resource.TestCheckResourceAttr("data.contabo_domain_handles.none", "domain_handles.#", "0"),
				resource.TestCheckResourceAttr("data.contabo_domain_handle.one", "first_name", "Eve"),
				resource.TestCheckResourceAttr("data.contabo_domain_handle.one", "address.city", "Munich"),
				resource.TestCheckResourceAttr("data.contabo_domain_handle.one", "phone.prefix", "+49"),
			),
		}},
	})
}
