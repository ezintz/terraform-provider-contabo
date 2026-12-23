package provider

import (
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func TestSnapshotResource(t *testing.T) {
	fake := fakeapi.New(t)
	const object = "contabo_snapshot.before"
	var id string
	sameSnapshot := func(s *terraform.State) error { return resource.TestCheckResourceAttr(object, "id", id)(s) }
	config := func(instance int, name, extra string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_snapshot" "before" {
  instance_id = %d
  name        = %q
  %s
}`, instance, name, extra)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config(12345, "before upgrade", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberImageAreaID(object, &id),
					resource.TestCheckResourceAttr(object, "instance_id", "12345"),
					resource.TestCheckResourceAttr(object, "name", "before upgrade"),
					resource.TestCheckResourceAttr(object, "description", "No description"),
					resource.TestCheckResourceAttr(object, "created_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(object, "auto_delete_date", "2026-12-31T09:30:00Z"),
					resource.TestCheckResourceAttr(object, "image_id", "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"),
					resource.TestCheckResourceAttr(object, "image_name", "ubuntu-24.04"),
					resource.TestCheckResourceAttr(object, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(object, "customer_id", "54321"),
				),
			},
			{
				ResourceName:      object,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return "12345/" + id, nil },
			},
			{
				ResourceName:  object,
				ImportState:   true,
				ImportStateId: "snap1628603855",
				ExpectError:   regexp.MustCompile(`12345/snap1628603855`),
			},
			{
				Config:           config(12345, "before-upgrade", ""),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameSnapshot,
					resource.TestCheckResourceAttr(object, "name", "before-upgrade"),
				),
			},
			{
				Config: config(12345, "before-upgrade", `description = "Old database"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameSnapshot,
					resource.TestCheckResourceAttr(object, "description", "Old database"),
				),
			},
			{
				// Contabo cannot empty a description, so leaving it out changes nothing.
				Config:           config(12345, "before-upgrade", ""),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionNoop),
				Check:            resource.TestCheckResourceAttr(object, "description", "Old database"),
			},
			{
				Config:           config(67890, "before-upgrade", ""),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(object, "instance_id", "67890"),
					rememberImageAreaID(object, &id),
				),
			},
			{
				// Contabo deletes snapshots by itself after a while.
				PreConfig:        func() { fake.RemoveSnapshot(67890, id) },
				Config:           config(67890, "before-upgrade", ""),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionCreate),
			},
		},
	})
	if n := fake.Calls()["deleteSnapshot"]; n != 2 {
		t.Errorf("deleteSnapshot called %d times, want once for the replacement and once at the end", n)
	}
}

func TestSnapshotResourceRejectsABadNameBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	config := func(name string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_snapshot" "bad" {
  instance_id = 12345
  name        = %q
}`, name)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config("before_upgrade"), ExpectError: regexp.MustCompile(`only letters, digits, spaces`)},
			{Config: config("a-name-of-more-than-thirty-chars"), ExpectError: regexp.MustCompile(`between 1 and 30`)},
		},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestSnapshotRollbackRunsOncePerTrigger(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddSnapshot(12345, "first")
	fake.AddSnapshot(12345, "newer")
	fake.AddSnapshot(67890, "other server")
	want := func(n int) resource.TestCheckFunc {
		return func(*terraform.State) error {
			expected := slices.Repeat([]fakeapi.Rollback{{InstanceID: 12345, SnapshotID: id}}, n)
			if got := fake.Rollbacks(); !slices.Equal(got, expected) {
				return fmt.Errorf("rollbacks asked for: %v, want %v", got, expected)
			}
			return nil
		}
	}
	config := func(run string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_snapshot_rollback" "undo" {
  instance_id = 12345
  snapshot_id = %q
  triggers    = { run = %q }
}`, id, run)
	}
	const object = "contabo_snapshot_rollback.undo"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					want(1),
					resource.TestCheckResourceAttr(object, "instance_id", "12345"),
					resource.TestCheckResourceAttr(object, "snapshot_id", id),
					resource.TestCheckResourceAttr(object, "triggers.run", "1"),
				),
			},
			{Config: config("1"), Check: want(1)},
			{
				Config:           config("2"),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionReplace),
				Check:            want(2),
			},
			{
				// The snapshot running out must not set off another rollback.
				PreConfig:        func() { fake.RemoveSnapshot(12345, id) },
				Config:           config("2"),
				ConfigPlanChecks: expectImageArea(object, plancheck.ResourceActionNoop),
			},
		},
	})
	if err := want(2)(nil); err != nil {
		t.Errorf("destroying the resource must do nothing: %v", err)
	}
}

func TestSnapshotRollbackFailsForAnUnknownSnapshot(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_snapshot_rollback" "undo" {
  instance_id = 12345
  snapshot_id = "snap1"
}`,
			ExpectError: regexp.MustCompile(`Could not roll the server back`),
		}},
	})
}

func TestSnapshotRollbackRejectsABadServerBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_snapshot_rollback" "undo" {
  instance_id = 0
  snapshot_id = "snap1"
}`,
			ExpectError: regexp.MustCompile(`at least 1`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestSnapshotDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // five snapshots come in three pages
	for _, name := range []string{"daily-1", "daily-2", "weekly-1", "daily-3"} {
		fake.AddSnapshot(12345, name)
	}
	id := fake.AddSnapshot(12345, "weekly-2")
	fake.AddSnapshot(67890, "daily-1")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_snapshots" "all" {
  instance_id = 12345
}
data "contabo_snapshots" "daily" {
  instance_id = 12345
  name        = "daily"
}
data "contabo_snapshot" "weekly" {
  instance_id = 12345
  id          = %q
}`, id),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_snapshots.all", "snapshots.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_snapshots.all", "snapshots.4.id", id),
				resource.TestCheckResourceAttr("data.contabo_snapshots.all", "snapshots.4.instance_id", "12345"),
				resource.TestCheckResourceAttr("data.contabo_snapshots.daily", "snapshots.#", "3"),
				resource.TestCheckResourceAttr("data.contabo_snapshot.weekly", "name", "weekly-2"),
				resource.TestCheckResourceAttr("data.contabo_snapshot.weekly", "auto_delete_date", "2026-12-31T09:30:00Z"),
			),
		}},
	})
}

func TestSnapshotDataSourceFailsForAnUnknownSnapshot(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `data "contabo_snapshot" "gone" { 
  instance_id = 12345
  id          = "snap1"
}`,
			ExpectError: regexp.MustCompile(`Could not read the snapshot`),
		}},
	})
}
