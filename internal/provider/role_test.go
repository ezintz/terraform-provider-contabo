package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func TestRoleResource(t *testing.T) {
	fake := fakeapi.New(t)
	const object = "contabo_role.operators"
	var id int64
	rememberID := func(s *terraform.State) error {
		_, err := fmt.Sscan(s.RootModule().Resources[object].Primary.Attributes["id"], &id)
		return err
	}
	isSame := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			if got := s.RootModule().Resources[object].Primary.Attributes["id"]; (got == fmt.Sprint(id)) != want {
				return fmt.Errorf("id is %s and was %d; same role wanted: %t", got, id, want)
			}
			return nil
		}
	}
	bare := against(fake) + `
resource "contabo_role" "operators" {
  name = "everyone"
}`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
resource "contabo_role" "operators" {
  name = "operators"
  permissions = [
    { api_name = "/v1/tags", actions = ["READ"], resources = [7] },
    { api_name = "/v1/compute/instances", actions = ["READ", "UPDATE"], resources = [12, 7] },
  ]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberID,
					resource.TestCheckResourceAttr(object, "name", "operators"),
					resource.TestCheckResourceAttr(object, "admin", "false"),
					resource.TestCheckResourceAttr(object, "access_all_resources", "false"),
					resource.TestCheckResourceAttr(object, "type", "custom"),
					resource.TestCheckResourceAttr(object, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(object, "customer_id", "54321"),
					resource.TestCheckResourceAttr(object, "permissions.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(object, "permissions.*", map[string]string{
						"api_name": "/v1/compute/instances", "actions.#": "2", "resources.#": "2", "resources.0": "7",
					}),
				),
			},
			{ResourceName: object, ImportState: true, ImportStateVerify: true},
			{
				ResourceName: object, ImportState: true, ImportStateId: "operators",
				ExpectError: regexp.MustCompile(`Not a role id`),
			},
			{
				Config: against(fake) + `
resource "contabo_role" "operators" {
  name                 = "all"
  admin                = true
  access_all_resources = true
  permissions          = [{ api_name = "/v1/tags", actions = ["CREATE"] }]
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					isSame(true),
					resource.TestCheckResourceAttr(object, "name", "all"),
					resource.TestCheckResourceAttr(object, "admin", "true"),
					resource.TestCheckResourceAttr(object, "access_all_resources", "true"),
					resource.TestCheckResourceAttr(object, "permissions.#", "1"),
					resource.TestCheckResourceAttr(object, "permissions.0.actions.0", "CREATE"),
				),
			},
			{
				// What leaves the configuration is taken away from the role.
				Config: bare,
				Check: resource.ComposeAggregateTestCheckFunc(
					isSame(true),
					resource.TestCheckResourceAttr(object, "admin", "false"),
					resource.TestCheckResourceAttr(object, "access_all_resources", "false"),
					resource.TestCheckResourceAttr(object, "permissions.#", "0"),
				),
			},
			{
				PreConfig:        func() { fake.RemoveRole(id) },
				Config:           bare,
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionCreate),
				Check:            isSame(false),
			},
		},
	})
	if n := fake.Calls()["deleteRole"]; n != 1 {
		t.Errorf("deleteRole called %d times, want once at the end", n)
	}
}

func TestRoleGivenToAUserOfTheSameConfiguration(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_role" "readers" {
  name        = "readers"
  permissions = [{ api_name = "/v1/tags", actions = ["READ"] }]
}
resource "contabo_user" "jane" {
  first_name = "Jane"
  last_name  = "Doe"
  email      = "jane@example.com"
  locale     = "en"
  roles      = [contabo_role.readers.id]
}`,
			Check: resource.TestCheckResourceAttrPair("contabo_user.jane", "roles.0", "contabo_role.readers", "id"),
		}},
	})
}

func TestRoleForAllObjectsMayNotNameTags(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_role" "bad" {
  name                 = "bad"
  access_all_resources = true
  permissions          = [{ api_name = "/v1/tags", actions = ["READ"], resources = [7] }]
}`,
			ExpectError: regexp.MustCompile(`Tags in a role for all objects`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestRoleResourceRejectsBadValuesBeforeAnyCall(t *testing.T) {
	for name, test := range map[string]struct{ permission, want string }{
		"action":       {`{ api_name = "/v1/tags", actions = ["WRITE"] }`, `value must be one of`},
		"no action":    {`{ api_name = "/v1/tags", actions = [] }`, `at least 1`},
		"no resources": {`{ api_name = "/v1/tags", actions = ["READ"], resources = [] }`, `at least 1`},
		"tags on some": {`{ api_name = "/v1/tags", actions = ["READ"] }, { api_name = "/v1/secrets", actions = ["READ"], resources = [7] }`, `Some permissions name tags and others none`},
	} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config: against(fake) + `
resource "contabo_role" "bad" {
  name        = "bad"
  permissions = [` + test.permission + `]
}`,
					ExpectError: regexp.MustCompile(test.want),
				}},
			})
			if calls := fake.Calls(); len(calls) != 0 {
				t.Errorf("Contabo was called for an invalid configuration: %v", calls)
			}
		})
	}
}

func TestRoleDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // the role Contabo provides and four more come in three pages
	fake.AddRole("web-1")
	fake.AddRole("web-2")
	fake.AddRole("db")
	tagged := fake.AddRole("tagged", contabo.PermissionResponse{
		ApiName: "/v1/tags", Actions: []contabo.PermissionResponseActions{"READ"},
		Resources: &[]contabo.ResourcePermissionsResponse{{TagId: 7, TagName: "blue"}},
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_roles" "all" {}
data "contabo_roles" "web" { name = "web" }
data "contabo_roles" "provided" { type = "default" }
data "contabo_roles" "tags" { api_name = "/v1/tags" }
data "contabo_roles" "blue" { tag_name = "blue" }
data "contabo_role" "tagged" { id = %d }`, tagged),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_roles.all", "roles.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_roles.all", "roles.4.name", "tagged"),
				resource.TestCheckResourceAttr("data.contabo_roles.web", "roles.#", "2"),
				resource.TestCheckResourceAttr("data.contabo_roles.provided", "roles.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_roles.provided", "roles.0.admin", "true"),
				resource.TestCheckResourceAttr("data.contabo_roles.tags", "roles.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_roles.blue", "roles.0.name", "tagged"),
				resource.TestCheckResourceAttr("data.contabo_role.tagged", "name", "tagged"),
				resource.TestCheckResourceAttr("data.contabo_role.tagged", "permissions.0.resources.0", "7"),
			),
		}},
	})
}

func TestAPIPermissionsDataSource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // five entries come in three pages
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
data "contabo_api_permissions" "all" {}
data "contabo_api_permissions" "servers" { api_name = "/v1/compute/instances" }`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_api_permissions.all", "api_permissions.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_api_permissions.all", "api_permissions.4.api_name", "/v1/users/audits"),
				resource.TestCheckResourceAttr("data.contabo_api_permissions.servers", "api_permissions.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_api_permissions.servers", "api_permissions.0.actions.#", "3"),
			),
		}},
	})
}
