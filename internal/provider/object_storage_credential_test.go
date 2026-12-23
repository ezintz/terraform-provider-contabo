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

const testStorageUser = "6cdf5968-f9fe-4192-97c2-f349e813c5e8"

func TestObjectStorageCredentialDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	backup := fake.AddObjectStorage("backup", "EU", 1)
	media := fake.AddObjectStorage("media", "SIN", 1)
	fake.AddObjectStorageCredential(testStorageUser, backup, 11)
	fake.AddObjectStorageCredential(testStorageUser, media, 12)
	fake.AddObjectStorageCredential(testStorageUser, media, 16777217) // the client's own type rounds this one
	fake.AddObjectStorageCredential("someone-else", backup, 14)

	const one, all = "data.contabo_object_storage_credential.one", "data.contabo_object_storage_credentials.all"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_object_storage_credentials" "all" {
  user_id = %[1]q
}
data "contabo_object_storage_credentials" "eu" {
  user_id     = %[1]q
  region_name = "European Union"
}
data "contabo_object_storage_credential" "one" {
  user_id           = %[1]q
  object_storage_id = %[2]q
  id                = 16777217
}`, testStorageUser, media),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(all, "object_storage_credentials.#", "3"),
					resource.TestCheckResourceAttr(all, "object_storage_credentials.0.object_storage_id", backup),
					resource.TestCheckResourceAttr(all, "object_storage_credentials.0.access_key", "access-11"),
					resource.TestCheckResourceAttr(all, "object_storage_credentials.0.secret_key", "secret-1"),
					resource.TestCheckResourceAttr(all, "object_storage_credentials.2.id", "16777217"),
					resource.TestCheckResourceAttr("data.contabo_object_storage_credentials.eu", "object_storage_credentials.#", "1"),
					resource.TestCheckResourceAttr(one, "id", "16777217"),
					resource.TestCheckResourceAttr(one, "display_name", "media"),
					resource.TestCheckResourceAttr(one, "region_name", "Asia (Singapore)"),
					resource.TestCheckResourceAttr(one, "access_key", "access-16777217"),
					resource.TestCheckResourceAttr(one, "secret_key", "secret-3"),
					resource.TestCheckResourceAttr(one, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(one, "customer_id", "54321"),
				),
			},
			{
				Config: against(fake) + `data "contabo_object_storage_credential" "gone" {
  user_id           = "nobody"
  object_storage_id = "nothing"
  id                = 1
}`,
				ExpectError: regexp.MustCompile(`Could not read the keys`),
			},
		},
	})
}

func TestObjectStorageCredentialRegeneration(t *testing.T) {
	fake := fakeapi.New(t)
	storage := fake.AddObjectStorage("backup", "EU", 1)
	fake.AddObjectStorageCredential(testStorageUser, storage, 11)
	const object = "contabo_object_storage_credential_regeneration.leak"
	config := func(id int, run string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_object_storage_credential_regeneration" "leak" {
  user_id           = %q
  object_storage_id = %q
  credential_id     = %d
  triggers = {
    run = %q
  }
}`, testStorageUser, storage, id, run)
	}
	regenerated := func(times int) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			if got := fake.Calls()["regenerateObjectStorageCredentials"]; got != times {
				return fmt.Errorf("the key was replaced %d times, not %d", got, times)
			}
			return resource.TestCheckResourceAttr(object, "secret_key", fake.ObjectStorageSecretKey(11))(s)
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config(0, "1"), ExpectError: regexp.MustCompile(`credential_id`)},
			{
				Config: config(11, "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					regenerated(1),
					resource.TestCheckResourceAttr(object, "secret_key", "secret-2"),
					resource.TestCheckResourceAttr(object, "access_key", "access-11"),
				),
			},
			{Config: config(11, "1"), Check: regenerated(1)},
			{
				Config: config(11, "2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(object, plancheck.ResourceActionReplace),
				}},
				Check: regenerated(2),
			},
			{
				// Keys that are gone do not set off another replacement.
				PreConfig: func() { fake.RemoveObjectStorageCredential(11) },
				Config:    config(11, "2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectEmptyPlan(),
				}},
			},
		},
	})
}
