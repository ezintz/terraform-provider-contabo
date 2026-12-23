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

func TestTagResource(t *testing.T) {
	fake := fakeapi.New(t)
	var id int64
	rememberID := func(s *terraform.State) error {
		var err error
		id, err = strconv.ParseInt(s.RootModule().Resources["contabo_tag.web"].Primary.Attributes["id"], 10, 64)
		return err
	}
	sameTag := func(s *terraform.State) error {
		if got := s.RootModule().Resources["contabo_tag.web"].Primary.Attributes["id"]; got != strconv.FormatInt(id, 10) {
			return fmt.Errorf("tag was replaced: id %s, was %d", got, id)
		}
		return nil
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
resource "contabo_tag" "web" {
  name  = "web"
  color = "#0A78C3"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberID,
					resource.TestCheckResourceAttr("contabo_tag.web", "name", "web"),
					resource.TestCheckResourceAttr("contabo_tag.web", "color", "#0A78C3"),
					resource.TestCheckResourceAttr("contabo_tag.web", "description", ""),
					resource.TestCheckResourceAttr("contabo_tag.web", "tenant_id", "DE"),
					resource.TestCheckResourceAttrSet("contabo_tag.web", "customer_id"),
				),
			},
			{
				ResourceName:      "contabo_tag.web",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: against(fake) + `
resource "contabo_tag" "web" {
  name        = "web-servers"
  color       = "#ff0000"
  description = "Everything that serves HTTP"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					sameTag,
					resource.TestCheckResourceAttr("contabo_tag.web", "name", "web-servers"),
					resource.TestCheckResourceAttr("contabo_tag.web", "color", "#ff0000"),
					resource.TestCheckResourceAttr("contabo_tag.web", "description", "Everything that serves HTTP"),
				),
			},
			{
				// Taking the description out of the configuration clears it.
				Config: against(fake) + `
resource "contabo_tag" "web" {
  name  = "web-servers"
  color = "#ff0000"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					sameTag,
					resource.TestCheckResourceAttr("contabo_tag.web", "description", ""),
				),
			},
			{
				// A tag deleted in the customer panel is made again.
				PreConfig: func() { fake.RemoveTag(id) },
				Config: against(fake) + `
resource "contabo_tag" "web" {
  name  = "web-servers"
  color = "#ff0000"
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("contabo_tag.web", plancheck.ResourceActionCreate),
					},
				},
				Check: func(s *terraform.State) error {
					if got := s.RootModule().Resources["contabo_tag.web"].Primary.Attributes["id"]; got == strconv.FormatInt(id, 10) {
						return fmt.Errorf("tag kept id %s after it was deleted", got)
					}
					return nil
				},
			},
		},
	})

	if left := fake.Calls()["deleteTag"]; left != 1 {
		t.Errorf("deleteTag called %d times, want once when the test destroyed the tag", left)
	}
}

func TestTagResourceRejectsABadColourBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_tag" "web" {
  name  = "web"
  color = "blue"
}`,
			ExpectError: regexp.MustCompile(`six hexadecimal digits`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestTagDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // five tags come in three pages
	for _, name := range []string{"web-1", "web-2", "db-1", "web-3", "db-2"} {
		fake.AddTag(name, "#0A78C3")
	}
	one := fake.AddTag("cache", "#00ff00")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_tags" "all" {}
data "contabo_tags" "web" {
  name = "web"
}
data "contabo_tag" "cache" {
  id = %d
}`, one),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_tags.all", "tags.#", "6"),
				resource.TestCheckResourceAttr("data.contabo_tags.all", "tags.0.name", "web-1"),
				resource.TestCheckResourceAttr("data.contabo_tags.all", "tags.5.name", "cache"),
				resource.TestCheckResourceAttr("data.contabo_tags.web", "tags.#", "3"),
				resource.TestCheckResourceAttr("data.contabo_tags.web", "tags.2.name", "web-3"),
				resource.TestCheckResourceAttr("data.contabo_tag.cache", "name", "cache"),
				resource.TestCheckResourceAttr("data.contabo_tag.cache", "color", "#00ff00"),
			),
		}},
	})
	if pages := fake.Calls()["retrieveTagList"]; pages < 5 {
		t.Errorf("retrieveTagList called %d times; six tags two at a time need three calls per read of the full list", pages)
	}
}

func TestTagDataSourceFailsForAnUnknownTag(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      against(fake) + `data "contabo_tag" "gone" { id = 42 }`,
			ExpectError: regexp.MustCompile(`Could not read the tag`),
		}},
	})
}
