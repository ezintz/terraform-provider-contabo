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

func TestTagAssignmentResource(t *testing.T) {
	fake := fakeapi.New(t)
	tag := fake.AddTag("web", "#0A78C3")
	const object = "contabo_tag_assignment.web"
	const image = "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"
	config := func(kind, id string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_tag_assignment" "web" {
  tag_id        = %d
  resource_type = %q
  resource_id   = %q
}`, tag, kind, id)
	}
	action := func(a plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(object, a)}}
	}
	importID := func(kind, id string) resource.ImportStateIdFunc {
		return func(*terraform.State) (string, error) { return fmt.Sprintf("%d/%s/%s", tag, kind, id), nil }
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("instance", "23456"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(object, "tag_id", fmt.Sprint(tag)),
					resource.TestCheckResourceAttr(object, "resource_type", "instance"),
					resource.TestCheckResourceAttr(object, "resource_id", "23456"),
					resource.TestCheckResourceAttr(object, "tag_name", "web"),
					resource.TestCheckResourceAttr(object, "resource_name", "name of 23456"),
					resource.TestCheckResourceAttr(object, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(object, "customer_id", "54321"),
				),
			},
			{
				ResourceName:                         object,
				ImportState:                          true,
				ImportStateIdFunc:                    importID("instance", "23456"),
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "resource_id",
			},
			{
				ResourceName:      object,
				ImportState:       true,
				ImportStateIdFunc: importID("server", "23456"),
				ExpectError:       regexp.MustCompile(`tofu import contabo_tag_assignment\.web`),
			},
			{
				Config:           config("image", image),
				ConfigPlanChecks: action(plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(object, "resource_id", image),
			},
			{
				// A tag taken off in the customer panel is put on again.
				PreConfig:        func() { fake.UnassignTag(tag, "image", image) },
				Config:           config("image", image),
				ConfigPlanChecks: action(plancheck.ResourceActionCreate),
			},
			{
				// Deleting the tag itself takes it off everything, and
				// destroying the assignment afterwards must not fail.
				PreConfig:          func() { fake.RemoveTag(tag) },
				Config:             config("image", image),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
	if n := fake.Calls()["deleteAssignment"]; n < 1 {
		t.Errorf("deleteAssignment called %d times, want at least once for the replacement", n)
	}
}

func TestTagAssignmentRejectsAnUnknownKindBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_tag_assignment" "web" {
  tag_id        = 1
  resource_type = "server"
  resource_id   = "23456"
}`,
			ExpectError: regexp.MustCompile(`(?s)resource_type.*object-storage`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestTagAssignmentDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	tag, other := fake.AddTag("web", "#0A78C3"), fake.AddTag("db", "#00ff00")
	for id := 1; id <= 4; id++ {
		fake.AssignTag(tag, "instance", fmt.Sprint(id))
	}
	fake.AssignTag(tag, "object-storage", "store")
	fake.AssignTag(other, "instance", "1")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_tag_assignments" "all" { tag_id = %[1]d }
data "contabo_tag_assignments" "stores" {
  tag_id        = %[1]d
  resource_type = "object-storage"
}
data "contabo_tag_assignment" "one" {
  tag_id        = %[1]d
  resource_type = "instance"
  resource_id   = "3"
}`, tag),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_tag_assignments.all", "tag_assignments.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_tag_assignments.all", "tag_assignments.3.resource_id", "4"),
					resource.TestCheckResourceAttr("data.contabo_tag_assignments.stores", "tag_assignments.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_tag_assignments.stores", "tag_assignments.0.resource_id", "store"),
					resource.TestCheckResourceAttr("data.contabo_tag_assignment.one", "resource_name", "name of 3"),
					resource.TestCheckResourceAttr("data.contabo_tag_assignment.one", "tag_name", "web"),
				),
			},
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_tag_assignment" "none" {
  tag_id        = %d
  resource_type = "instance"
  resource_id   = "99"
}`, tag),
				ExpectError: regexp.MustCompile(`Could not read the tag assignment`),
			},
		},
	})
}
