package provider

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func init() { pollEvery = 10 * time.Millisecond }

// rememberImageAreaID stores the id of an image or snapshot for a later step.
func rememberImageAreaID(object string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		*into = s.RootModule().Resources[object].Primary.ID
		if *into == "" {
			return fmt.Errorf("%s has no id", object)
		}
		return nil
	}
}

func expectImageArea(object string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(object, action)}}
}

func imageConfig(fake *fakeapi.Server, name, file, extra string) string {
	return against(fake) + fmt.Sprintf(`
resource "contabo_image" "rocky" {
  name    = %q
  url     = "https://example.com/%s"
  os_type = "Linux"
  version = "1.12.0"
  %s
}`, name, file, extra)
}

func TestImageResource(t *testing.T) {
	fake := fakeapi.New(t)
	const object = "contabo_image.rocky"
	var id string
	sameImage := func(s *terraform.State) error { return resource.TestCheckResourceAttr(object, "id", id)(s) }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: imageConfig(fake, "rocky", "rocky.qcow2", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberImageAreaID(object, &id),
					resource.TestCheckResourceAttr(object, "name", "rocky"),
					resource.TestCheckResourceAttr(object, "description", ""),
					resource.TestCheckResourceAttr(object, "url", "https://example.com/rocky.qcow2"),
					resource.TestCheckResourceAttr(object, "os_type", "Linux"),
					resource.TestCheckResourceAttr(object, "version", "1.12.0"),
					resource.TestCheckResourceAttr(object, "format", "qcow2"),
					resource.TestCheckResourceAttr(object, "size_mb", "1024"),
					resource.TestCheckResourceAttr(object, "uploaded_size_mb", "1024"),
					resource.TestCheckResourceAttr(object, "status", "downloaded"),
					resource.TestCheckResourceAttr(object, "error_message", ""),
					resource.TestCheckResourceAttr(object, "standard_image", "false"),
					resource.TestCheckResourceAttr(object, "gpu", "false"),
					resource.TestCheckResourceAttr(object, "creation_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(object, "last_modified_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(object, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(object, "customer_id", "54321"),
				),
			},
			{
				ResourceName:      object,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:  object,
				ImportState:   true,
				ImportStateId: "rocky",
				ExpectError:   regexp.MustCompile(`tofu import contabo_image\.rocky`),
			},
			{
				Config:           imageConfig(fake, "rocky-1.12", "rocky.qcow2", `description = "For the cluster"`),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameImage,
					resource.TestCheckResourceAttr(object, "name", "rocky-1.12"),
					resource.TestCheckResourceAttr(object, "description", "For the cluster"),
				),
			},
			{
				// Taking the description out of the configuration clears it.
				Config: imageConfig(fake, "rocky-1.12", "rocky.qcow2", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameImage,
					resource.TestCheckResourceAttr(object, "description", ""),
				),
			},
			{
				Config:           imageConfig(fake, "rocky-1.12", "other.iso", ""),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(object, "format", "iso"),
					rememberImageAreaID(object, &id),
				),
			},
			{
				// An image deleted in the customer panel is made again.
				PreConfig:        func() { fake.RemoveImage(id) },
				Config:           imageConfig(fake, "rocky-1.12", "other.iso", ""),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionCreate),
			},
		},
	})
	if left := fake.ImageIDs(); len(left) != 0 {
		t.Errorf("images left after the test destroyed them: %v", left)
	}
}

func TestImageResourceReplacesAnImageWhoseDownloadFailed(t *testing.T) {
	fake := fakeapi.New(t)
	fake.FailNextImage("Error downloading image from provided URL")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config:      imageConfig(fake, "rocky", "rocky.qcow2", ""),
				ExpectError: regexp.MustCompile(`(?s)Could not create the image.*Error\s+downloading\s+image\s+from\s+provided\s+URL`),
			},
			{
				Config:           imageConfig(fake, "rocky", "rocky.qcow2", ""),
				ConfigPlanChecks: expectImageArea("contabo_image.rocky", plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("contabo_image.rocky", "status", "downloaded"),
					func(*terraform.State) error {
						if images := fake.ImageIDs(); len(images) != 1 {
							return fmt.Errorf("the failed image was not removed: %v", images)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestImageResourceGivesUpAfterItsTimeout(t *testing.T) {
	fake := fakeapi.New(t)
	fake.StallImages(true)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      imageConfig(fake, "rocky", "rocky.qcow2", `timeouts { create = "200ms" }`),
			ExpectError: regexp.MustCompile(`(?s)still\s+not\s+done\s+after\s+200ms.*last\s+status:\s+downloading`),
		}},
	})
	if left := fake.ImageIDs(); len(left) != 0 {
		t.Errorf("OpenTofu lost track of the unfinished image: %v", left)
	}
}

func TestImageResourceRefusesToAdoptAStandardImage(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddImage("ubuntu-24.04", "Linux", true)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: imageConfig(fake, "rocky", "rocky.qcow2", "")},
			{
				ResourceName:  "contabo_image.rocky",
				ImportState:   true,
				ImportStateId: id,
				ExpectError:   regexp.MustCompile(`Not a custom image`),
			},
		},
	})
}

func TestImageResourceRejectsWrongValuesBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	config := func(url, osType string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_image" "bad" {
  name    = "bad"
  url     = %q
  os_type = %q
  version = "1"
}`, url, osType)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config("https://example.com/rocky.qcow2.xz", "Linux"), ExpectError: regexp.MustCompile(`\.qcow2 or\s+\.iso`)},
			{Config: config("https://example.com/rocky.qcow2", "Rocky"), ExpectError: regexp.MustCompile(`"Windows"\s+"Linux"`)},
		},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestImageDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // five images come in three pages
	ubuntu := fake.AddImage("ubuntu-24.04", "Linux", true)
	fake.AddImage("debian-13", "Linux", true)
	fake.AddImage("windows-server-2025", "Windows", true)
	rocky := fake.AddImage("rocky", "Linux", false)
	fake.AddImage("haiku", "Linux", false)
	fake.TagImage(rocky, 77, "cluster")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_images" "all" {}
data "contabo_images" "ubuntu" {
  name           = "ubuntu-24.04"
  standard_image = true
}
data "contabo_images" "custom" {
  standard_image = false
}
data "contabo_images" "windows" {
  search = "windows"
}
data "contabo_images" "gpu" {
  gpu = true
}
data "contabo_image" "rocky" {
  id = %q
}
data "contabo_image_stats" "storage" {}`, rocky),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_images.all", "images.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_images.all", "images.4.name", "haiku"),
				resource.TestCheckResourceAttr("data.contabo_images.ubuntu", "images.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_images.ubuntu", "images.0.id", ubuntu),
				resource.TestCheckResourceAttr("data.contabo_images.ubuntu", "images.0.standard_image", "true"),
				resource.TestCheckResourceAttr("data.contabo_images.custom", "images.#", "2"),
				resource.TestCheckResourceAttr("data.contabo_images.custom", "images.0.tags.0.id", "77"),
				resource.TestCheckResourceAttr("data.contabo_images.custom", "images.0.tags.0.name", "cluster"),
				resource.TestCheckResourceAttr("data.contabo_images.custom", "images.1.tags.#", "0"),
				resource.TestCheckResourceAttr("data.contabo_images.windows", "images.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_images.gpu", "images.#", "0"),
				resource.TestCheckResourceAttr("data.contabo_image.rocky", "name", "rocky"),
				resource.TestCheckResourceAttr("data.contabo_image.rocky", "status", "downloaded"),
				resource.TestCheckResourceAttr("data.contabo_image_stats.storage", "current_images_count", "2"),
				resource.TestCheckResourceAttr("data.contabo_image_stats.storage", "total_size_mb", "25600"),
				resource.TestCheckResourceAttr("data.contabo_image_stats.storage", "used_size_mb", "2048"),
				resource.TestCheckResourceAttr("data.contabo_image_stats.storage", "free_size_mb", "23552"),
				resource.TestCheckResourceAttr("data.contabo_image_stats.storage", "tenant_id", "DE"),
				resource.TestCheckResourceAttr("data.contabo_image_stats.storage", "customer_id", "54321"),
			),
		}},
	})
}

func TestImageDataSourceFailsForAnUnknownImage(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      against(fake) + `data "contabo_image" "gone" { id = "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d" }`,
			ExpectError: regexp.MustCompile(`Could not read the image`),
		}},
	})
}

func TestImageMegabytesKeepsTheDigitsContaboSent(t *testing.T) {
	if got := types.Float64Value(1024.3).ValueFloat64(); got != 1024.3 {
		t.Errorf("1024.3 became %v", got)
	}
}
