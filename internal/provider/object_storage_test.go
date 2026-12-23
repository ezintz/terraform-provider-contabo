package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func init() { pollEvery = 10 * time.Millisecond }

const testStorage = "contabo_object_storage.backup"

func objectStorageConfig(fake *fakeapi.Server, region, size, extra string) string {
	return against(fake) + fmt.Sprintf(`
resource "contabo_object_storage" "backup" {
  region                   = %q
  total_purchased_space_tb = %s
  %s
}`, region, size, extra)
}

func rememberObjectStorage(into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		*into = s.RootModule().Resources[testStorage].Primary.ID
		return nil
	}
}

func expectObjectStorage(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testStorage, action)}}
}

func TestObjectStorageResource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // the import looks through all pages of data centres
	const growing = `auto_scaling = {
    state         = "enabled"
    size_limit_tb = 1
  }`
	const named = `display_name = "backup"
  `
	var id, first string
	same := func(s *terraform.State) error { return resource.TestCheckResourceAttr(testStorage, "id", id)(s) }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: objectStorageConfig(fake, "EU", "0.25", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberObjectStorage(&id),
					rememberObjectStorage(&first),
					resource.TestCheckResourceAttr(testStorage, "region", "EU"),
					resource.TestCheckResourceAttr(testStorage, "region_name", "European Union"),
					resource.TestCheckResourceAttr(testStorage, "data_center", "European Union 1"),
					resource.TestCheckResourceAttr(testStorage, "total_purchased_space_tb", "0.25"),
					resource.TestCheckResourceAttr(testStorage, "current_purchased_space_tb", "0.25"),
					resource.TestMatchResourceAttr(testStorage, "display_name", regexp.MustCompile(`^Object storage `)),
					resource.TestCheckNoResourceAttr(testStorage, "auto_scaling.state"),
					resource.TestCheckResourceAttr(testStorage, "auto_scaling_error_message", ""),
					resource.TestCheckResourceAttr(testStorage, "status", "READY"),
					resource.TestCheckResourceAttr(testStorage, "s3_url", "eu1-s3.contabo.com"),
					resource.TestMatchResourceAttr(testStorage, "s3_tenant_id", regexp.MustCompile(`^[0-9a-f]{32}$`)),
					resource.TestCheckResourceAttr(testStorage, "created_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckNoResourceAttr(testStorage, "cancel_date"),
					resource.TestCheckResourceAttr(testStorage, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(testStorage, "customer_id", "54321"),
					func(*terraform.State) error {
						storage, _ := fake.ObjectStorage(id)
						if got := storage.Ordered.AutoScaling; got == nil || got.State != "disabled" {
							return fmt.Errorf("the order did not switch automatic growth off: %+v", got)
						}
						return nil
					},
				),
			},
			{
				// A new name alone buys nothing.
				Config:           objectStorageConfig(fake, "EU", "0.25", named),
				ConfigPlanChecks: expectObjectStorage(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					same,
					resource.TestCheckResourceAttr(testStorage, "display_name", "backup"),
					func(*terraform.State) error {
						if storage, _ := fake.ObjectStorage(id); storage.Resized != nil {
							return fmt.Errorf("a rename asked for %+v", storage.Resized)
						}
						return nil
					},
				),
			},
			{
				Config:           objectStorageConfig(fake, "EU", "0.5", named+growing),
				ConfigPlanChecks: expectObjectStorage(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					same,
					resource.TestCheckResourceAttr(testStorage, "total_purchased_space_tb", "0.5"),
					resource.TestCheckResourceAttr(testStorage, "current_purchased_space_tb", "0.5"),
					resource.TestCheckResourceAttr(testStorage, "auto_scaling.state", "enabled"),
					resource.TestCheckResourceAttr(testStorage, "auto_scaling.size_limit_tb", "1"),
					resource.TestCheckResourceAttr(testStorage, "status", "READY"),
				),
			},
			{
				ResourceName:      testStorage,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:  testStorage,
				ImportState:   true,
				ImportStateId: "backup",
				ExpectError:   regexp.MustCompile(`tofu\s+import\s+contabo_object_storage\.backup`),
			},
			{
				// Space bought by automatic growth is no reason to change
				// anything, and an error in the growth is shown.
				PreConfig: func() {
					fake.ChangeObjectStorage(id, func(o *fakeapi.ObjectStorage) {
						reason := "payment failed"
						o.TotalPurchasedSpaceTB = 0.75
						o.AutoScaling.State = contabo.AutoScalingTypeResponseStateError
						o.AutoScaling.ErrorMessage = &reason
					})
				},
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testStorage, "total_purchased_space_tb", "0.5"),
					resource.TestCheckResourceAttr(testStorage, "current_purchased_space_tb", "0.75"),
					resource.TestCheckResourceAttr(testStorage, "auto_scaling.state", "enabled"),
					resource.TestCheckResourceAttr(testStorage, "auto_scaling_error_message", "payment failed"),
				),
			},
			{
				// Taking the block out stops the purchases. The larger size
				// is there already and is not bought again.
				Config: objectStorageConfig(fake, "EU", "0.75", named),
				Check: resource.ComposeAggregateTestCheckFunc(
					same,
					resource.TestCheckNoResourceAttr(testStorage, "auto_scaling.state"),
					func(*terraform.State) error {
						storage, _ := fake.ObjectStorage(id)
						if storage.AutoScaling.State != "disabled" || storage.Resized.TotalPurchasedSpaceTB != nil {
							return fmt.Errorf("asked for %+v, now %+v", storage.Resized, storage.AutoScaling)
						}
						return nil
					},
				),
			},
			{
				Config:      objectStorageConfig(fake, "EU", "0.25", named),
				ExpectError: regexp.MustCompile(`cannot shrink`),
			},
			{
				// Growth switched on in the customer panel is switched off again.
				PreConfig: func() {
					fake.ChangeObjectStorage(id, func(o *fakeapi.ObjectStorage) { o.AutoScaling.State = "enabled" })
				},
				Config:           objectStorageConfig(fake, "EU", "0.75", named),
				ConfigPlanChecks: expectObjectStorage(plancheck.ResourceActionUpdate),
			},
			{
				// Another region may start smaller: it is another storage.
				Config:           objectStorageConfig(fake, "SIN", "0.25", named),
				ConfigPlanChecks: expectObjectStorage(plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberObjectStorage(&id),
					resource.TestCheckResourceAttr(testStorage, "s3_url", "sin1-s3.contabo.com"),
				),
			},
			{
				PreConfig:        func() { fake.RemoveObjectStorage(id) },
				Config:           objectStorageConfig(fake, "SIN", "0.25", named),
				ConfigPlanChecks: expectObjectStorage(plancheck.ResourceActionCreate),
				Check:            rememberObjectStorage(&id),
			},
		},
	})
	for _, id := range []string{first, id} {
		if storage, ok := fake.ObjectStorage(id); !ok || storage.Cancellations != 1 {
			t.Errorf("storage %s was not cancelled exactly once: %+v", id, storage)
		}
	}
}

func TestObjectStorageDestroyAcceptsAStorageAlreadyCancelled(t *testing.T) {
	fake := fakeapi.New(t)
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: objectStorageConfig(fake, "EU", "0.25", ""), Check: rememberObjectStorage(&id)},
			{
				PreConfig: func() {
					fake.ChangeObjectStorage(id, func(o *fakeapi.ObjectStorage) { o.CancelDate.Time = time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC) })
				},
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr(testStorage, "cancel_date", "2027-01-31"),
			},
		},
	})
}

func TestObjectStorageKeepsAnOrderThatIsNotFinished(t *testing.T) {
	fake := fakeapi.New(t)
	fake.StallObjectStorages(true)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      objectStorageConfig(fake, "EU", "0.25", `timeouts { create = "200ms" }`),
			ExpectError: regexp.MustCompile(`(?s)still\s+not\s+done\s+after\s+200ms.*ORDER_PROCESSING.*tofu\s+untaint`),
		}},
	})
	// OpenTofu can only cancel a storage whose id it has saved.
	if calls := fake.Calls(); calls["CancelObjectStorage"] != 1 {
		t.Errorf("OpenTofu lost track of the order: %v", calls)
	}
}

func TestObjectStorageReportsAnOrderThatFails(t *testing.T) {
	fake := fakeapi.New(t)
	fake.FailNextObjectStorage("LIMIT_EXCEEDED")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      objectStorageConfig(fake, "EU", "0.25", ""),
			ExpectError: regexp.MustCompile(`LIMIT_EXCEEDED`),
		}},
	})
}

func TestObjectStorageRejectsWrongValuesBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: objectStorageConfig(fake, "European Union", "1", ""), ExpectError: regexp.MustCompile(`"US-central"`)},
			{Config: objectStorageConfig(fake, "EU", "0", ""), ExpectError: regexp.MustCompile(`total_purchased_space_tb`)},
			{Config: objectStorageConfig(fake, "EU", "1", `display_name = ""`), ExpectError: regexp.MustCompile(`display_name`)},
			{Config: objectStorageConfig(fake, "EU", "1", `auto_scaling = {
    state         = "on"
    size_limit_tb = 1
  }`), ExpectError: regexp.MustCompile(`"enabled"`)},
		},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestObjectStorageDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	backup := fake.AddObjectStorage("backup", "EU", 2)
	fake.AddObjectStorage("media", "US-central", 1)
	fake.AddObjectStorage("logs", "SIN", 1)
	fake.ChangeObjectStorage(backup, func(o *fakeapi.ObjectStorage) {
		o.UsedSpaceTB, o.NumberOfObjects = 0.5, 1234
		o.AutoScaling = contabo.AutoScalingTypeResponse{State: "enabled", SizeLimitTB: 3}
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_object_storages" "all" {}
data "contabo_object_storages" "eu" {
  region = "EU"
}
data "contabo_object_storages" "none" {
  display_name     = "media"
  data_center_name = "Asia (Singapore) 1"
}
data "contabo_object_storage" "backup" {
  id = %[1]q
}
data "contabo_object_storage_stats" "backup" {
  object_storage_id = %[1]q
}
data "contabo_data_centers" "all" {}
data "contabo_data_centers" "eu" {
  region_slug = "EU"
}`, backup),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_object_storages.all", "object_storages.#", "3"),
					resource.TestCheckResourceAttr("data.contabo_object_storages.all", "object_storages.2.display_name", "logs"),
					resource.TestCheckResourceAttr("data.contabo_object_storages.eu", "object_storages.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_object_storages.eu", "object_storages.0.id", backup),
					resource.TestCheckResourceAttr("data.contabo_object_storages.none", "object_storages.#", "0"),
					resource.TestCheckResourceAttr("data.contabo_object_storage.backup", "display_name", "backup"),
					resource.TestCheckResourceAttr("data.contabo_object_storage.backup", "region_name", "European Union"),
					resource.TestCheckResourceAttr("data.contabo_object_storage.backup", "total_purchased_space_tb", "2"),
					resource.TestCheckResourceAttr("data.contabo_object_storage.backup", "auto_scaling.state", "enabled"),
					resource.TestCheckResourceAttr("data.contabo_object_storage.backup", "auto_scaling.size_limit_tb", "3"),
					resource.TestCheckResourceAttr("data.contabo_object_storage.backup", "auto_scaling.error_message", ""),
					resource.TestCheckNoResourceAttr("data.contabo_object_storage.backup", "cancel_date"),
					resource.TestCheckResourceAttr("data.contabo_object_storage_stats.backup", "used_space_tb", "0.5"),
					resource.TestCheckResourceAttr("data.contabo_object_storage_stats.backup", "used_space_percentage", "25"),
					resource.TestCheckResourceAttr("data.contabo_object_storage_stats.backup", "number_of_objects", "1234"),
					resource.TestCheckResourceAttr("data.contabo_data_centers.all", "data_centers.#", "4"),
					resource.TestCheckResourceAttr("data.contabo_data_centers.eu", "data_centers.#", "2"),
					resource.TestCheckResourceAttr("data.contabo_data_centers.eu", "data_centers.1.slug", "EU2"),
					resource.TestCheckResourceAttr("data.contabo_data_centers.eu", "data_centers.1.name", "European Union 2"),
					resource.TestCheckResourceAttr("data.contabo_data_centers.eu", "data_centers.1.region_name", "European Union"),
					resource.TestCheckResourceAttr("data.contabo_data_centers.eu", "data_centers.1.s3_url", "eu2-s3.contabo.com"),
					resource.TestCheckResourceAttr("data.contabo_data_centers.eu", "data_centers.1.capabilities.1", "Object-Storage"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_object_storage" "gone" { id = "4a6f95be-2ac0-4e3c-8eed-0dc67afed640" }`,
				ExpectError: regexp.MustCompile(`Could not read the object storage`),
			},
		},
	})
}

type cannedAnswer struct{ body string }

func (c cannedAnswer) Do(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(c.body)),
	}, nil
}

// The stand-in cannot show this: its answers must match the description, which
// allows neither null nor an empty text.
func TestObjectStorageCopesWithEveryFormOfCancelDate(t *testing.T) {
	for sent, want := range map[string]string{
		`null`: "", `""`: "", `"2027-01-31"`: "2027-01-31", `"2027-01-31T00:00:00.000Z"`: "2027-01-31",
	} {
		client := withCancelDates(&contabo.ClientWithResponses{ClientInterface: &contabo.Client{
			Server: "http://contabo.invalid/",
			Client: cannedAnswer{body: `{"data":[{"objectStorageId":"a","cancelDate": ` + sent + `}]}`},
		}})
		storage, err := readObjectStorage(context.Background(), client, "a")
		if err != nil {
			t.Errorf("cancelDate %s: %v", sent, err)
			continue
		}
		if got := objectStorageCancelDate(storage).ValueString(); got != want {
			t.Errorf("cancelDate %s became %q, not %q", sent, got, want)
		}
	}
}
