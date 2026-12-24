package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func init() { pollEvery = 10 * time.Millisecond }

// runConfig writes a check, check collection or remedy of server 4711.
func runConfig(fake *fakeapi.Server, object string, template int64, extra string) string {
	return against(fake) + fmt.Sprintf(`
resource "contabo_%[1]s" "it" {
  object_id            = "4711"
  %[1]s_template_id = %[2]d
  %[3]s
}`, object, template, extra)
}

func runAction(object string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("contabo_"+object+".it", action)}}
}

// The three resources share their life: started, waited for, never changed in
// place except for the time limit, and run again when anything else changes.
func TestTroubleshootingResources(t *testing.T) {
	for _, c := range []struct {
		object string
		checks map[string]string
		// kept is true where OpenTofu holds on to a run Contabo has dropped
		// from its records instead of running it again.
		kept bool
	}{
		{object: "check", checks: map[string]string{
			"name": "Ping check", "note": "Ping ended as successful", "internal_note": "internal: successful",
			"duration_ms": "4711", "remedy_templates.#": "1", "remedy_templates.0.id": "101",
			"remedy_templates.0.name":        "instance_restart_remedy_name",
			"remedy_templates.0.description": "instance_restart_remedy_description",
		}},
		{object: "check_collection", checks: map[string]string{
			"check_templates.#":                          "3",
			"check_templates.0.check_template_id":        "2",
			"check_templates.1.check_template_id":        "3",
			"check_templates.1.parent_check_template_id": "2",
			"check_templates.1.run_concurrent":           "true",
			"check_templates.2.ignore_errors":            "true",
			"checks.#":                                   "3",
			"checks.0.status":                            "successful",
			"checks.2.check_template_id":                 "4",
			"checks.2.remedy_templates.0.id":             "101",
		}},
		{object: "remedy", kept: true, checks: map[string]string{
			"name": "Instance restart", "note": "instance_reboot_successful",
			"internal_note": "instance_reboot_successful_internal", "duration_ms": "4711",
		}},
	} {
		t.Run(c.object, func(t *testing.T) {
			fake := fakeapi.New(t)
			template, other := fake.AddCheckCollectionTemplate("all"), fake.AddCheckCollectionTemplate("network")
			name := "contabo_" + c.object + ".it"
			var id int64
			remember := func(s *terraform.State) error {
				var err error
				id, err = strconv.ParseInt(s.RootModule().Resources[name].Primary.ID, 10, 64)
				return err
			}
			same := func(s *terraform.State) error {
				return resource.TestCheckResourceAttr(name, "id", strconv.FormatInt(id, 10))(s)
			}
			attributes := map[string]string{
				"object_type": "vserver", "object_id": "4711", c.object + "_template_id": fmt.Sprint(template),
				"status": "successful", "internal": "false", "created_date": "2026-12-01T09:30:00Z",
				"modified_date": "2026-12-01T09:30:00Z", "tenant_id": "DE", "customer_id": "54321",
			}
			for key, value := range c.checks {
				attributes[key] = value
			}
			checks := []resource.TestCheckFunc{remember}
			for key, value := range attributes {
				checks = append(checks, resource.TestCheckResourceAttr(name, key, value))
			}

			afterRemoval := plancheck.ResourceActionCreate
			if c.kept {
				afterRemoval = plancheck.ResourceActionNoop
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{
					{
						Config: runConfig(fake, c.object, template, ""),
						Check:  resource.ComposeAggregateTestCheckFunc(checks...),
					},
					{ResourceName: name, ImportState: true, ImportStateVerify: true},
					{
						ResourceName: name, ImportState: true, ImportStateId: "ping",
						ExpectError: regexp.MustCompile(`tofu import\s+contabo_` + c.object + `\.`),
					},
					{
						Config:           runConfig(fake, c.object, template, `timeouts { create = "5m" }`),
						ConfigPlanChecks: runAction(c.object, plancheck.ResourceActionUpdate),
						Check:            resource.ComposeAggregateTestCheckFunc(same, resource.TestCheckResourceAttr(name, "status", "successful")),
					},
					{
						Config:           runConfig(fake, c.object, template, `triggers = { on = "monday" }`),
						ConfigPlanChecks: runAction(c.object, plancheck.ResourceActionReplace),
						Check:            resource.TestCheckResourceAttr(name, "triggers.on", "monday"),
					},
					{
						Config:           runConfig(fake, c.object, other, ""),
						ConfigPlanChecks: runAction(c.object, plancheck.ResourceActionReplace),
						Check:            remember,
					},
					{
						PreConfig:        func() { fake.RemoveRun(id) },
						Config:           runConfig(fake, c.object, other, ""),
						ConfigPlanChecks: runAction(c.object, afterRemoval),
					},
				},
			})
			for operation, n := range fake.Calls() {
				if regexp.MustCompile("^cancel").MatchString(operation) && n > 0 {
					t.Errorf("%s was called although everything had finished", operation)
				}
			}
		})
	}
}

func TestTroubleshootingCancelsWhatIsStillRunning(t *testing.T) {
	for object, operation := range map[string]string{
		"check": "cancelExtCheck", "check_collection": "cancelExtCheckCollection", "remedy": "cancelExtRemedy",
	} {
		t.Run(object, func(t *testing.T) {
			fake := fakeapi.New(t)
			template := fake.AddCheckCollectionTemplate("all")
			fake.StallRuns(true)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config:      runConfig(fake, object, template, `timeouts { create = "200ms" }`),
					ExpectError: regexp.MustCompile(`(?s)is\s+still\s+not\s+done\s+after\s+200ms\s+\(last\s+status:\s+running\)`),
				}},
			})
			if n := fake.Calls()[operation]; n != 1 {
				t.Errorf("%s was called %d times, want once when the test destroyed the resource", operation, n)
			}
			for _, status := range fake.RunStatuses() {
				if status != "cancelled" {
					t.Errorf("statuses after destroying: %v, want everything cancelled", fake.RunStatuses())
				}
			}
		})
	}
}

func TestFailedCheckIsAResultAndNotAnError(t *testing.T) {
	for _, object := range []string{"check", "check_collection"} {
		t.Run(object, func(t *testing.T) {
			fake := fakeapi.New(t)
			template := fake.AddCheckCollectionTemplate("all")
			fake.EndNextRunAs("failed")
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config: runConfig(fake, object, template, ""),
					Check:  resource.TestCheckResourceAttr("contabo_"+object+".it", "status", "failed"),
				}},
			})
		})
	}
}

func TestFailedRemedyIsAnErrorAndRunsAgain(t *testing.T) {
	fake := fakeapi.New(t)
	fake.EndNextRunAs("failed")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config:      runConfig(fake, "remedy", 101, ""),
				ExpectError: regexp.MustCompile(`(?s)ended\s+with\s+status\s+failed\s+\(fail_remedy_failed\)`),
			},
			{
				Config:           runConfig(fake, "remedy", 101, ""),
				ConfigPlanChecks: runAction("remedy", plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr("contabo_remedy.it", "status", "successful"),
			},
		},
	})
}

func TestTroubleshootingStartsInACollection(t *testing.T) {
	fake := fakeapi.New(t)
	// Above 2^24 and odd, so that a 32-bit float anywhere on the way would
	// round them.
	const collection, template = 1<<24 + 7, 1<<24 + 9
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
resource "contabo_check" "it" {
  object_id           = "4711"
  check_template_id   = %[2]d
  check_collection_id = %[1]d
}
resource "contabo_remedy" "it" {
  object_id            = "4711"
  remedy_template_id   = %[2]d
  remedy_collection_id = %[1]d
}
data "contabo_checks" "in_it" {
  check_collection_id = contabo_check.it.check_collection_id
  depends_on          = [contabo_check.it]
}
data "contabo_remedies" "in_it" {
  remedy_collection_id = contabo_remedy.it.remedy_collection_id
  depends_on           = [contabo_remedy.it]
}`, collection, template),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("contabo_check.it", "check_collection_id", strconv.Itoa(collection)),
				resource.TestCheckResourceAttr("contabo_remedy.it", "remedy_collection_id", strconv.Itoa(collection)),
				resource.TestCheckResourceAttr("data.contabo_checks.in_it", "checks.0.check_template_id", strconv.Itoa(template)),
				resource.TestCheckResourceAttr("data.contabo_remedies.in_it", "remedies.0.remedy_template_id", strconv.Itoa(template)),
				resource.TestCheckResourceAttrPair("data.contabo_checks.in_it", "checks.0.id", "contabo_check.it", "id"),
				resource.TestCheckResourceAttrPair("data.contabo_remedies.in_it", "remedies.0.id", "contabo_remedy.it", "id"),
			),
		}},
	})
}

func TestTroubleshootingRejectsWrongValuesBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	var steps []resource.TestStep
	for config, message := range map[string]string{
		`resource "contabo_check" "it" {
  object_type       = "image"
  object_id         = "1"
  check_template_id = 1
}`: `(?s)object_type.*vserver`,
		`resource "contabo_check_collection" "it" {
  object_id                    = "1"
  check_collection_template_id = 0
}`: `check_collection_template_id`,
		`resource "contabo_remedy" "it" {
  object_id          = ""
  remedy_template_id = 1
}`: `object_id`,
		`data "contabo_checks" "it" { status = "done" }`:                                      `(?s)status.*successful`,
		`data "contabo_remedies" "it" { creation_start_time = "yesterday" }`:                  `must be a time such as`,
		`data "contabo_check_collections" "it" { exclude_check_statuses = ["successfully"] }`: `exclude_check_statuses`,
	} {
		steps = append(steps, resource.TestStep{Config: against(fake) + config, ExpectError: regexp.MustCompile(message)})
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestCheckDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for i := range 4 {
		fake.AddCheck("4711", int64(i+1), "successful")
	}
	failed := fake.AddCheck("4712", 9, "failed")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_checks" "all" {}
data "contabo_checks" "failed" { status = "failed" }
data "contabo_checks" "server" {
  object_type       = "vserver"
  object_id         = "4711"
  check_template_id = 3
}
data "contabo_checks" "later" { creation_start_time = "2026-12-02T00:00:00Z" }
data "contabo_checks" "within" {
  creation_start_time     = "2026-12-01T00:00:00Z"
  creation_end_time       = "2026-12-02T00:00:00+01:00"
  modification_start_time = "2026-12-01T00:00:00Z"
  modification_end_time   = "2026-12-02T00:00:00Z"
}
data "contabo_check" "one" { id = %d }`, failed),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_checks.all", "checks.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_checks.all", "checks.4.id", fmt.Sprint(failed)),
					resource.TestCheckNoResourceAttr("data.contabo_checks.all", "checks.4.check_collection_id"),
					resource.TestCheckResourceAttr("data.contabo_checks.failed", "checks.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_checks.server", "checks.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_checks.server", "checks.0.check_template_id", "3"),
					resource.TestCheckResourceAttr("data.contabo_checks.later", "checks.#", "0"),
					resource.TestCheckResourceAttr("data.contabo_checks.within", "checks.#", "5"),
					resource.TestCheckResourceAttr("data.contabo_check.one", "object_id", "4712"),
					resource.TestCheckResourceAttr("data.contabo_check.one", "note", "Ping ended as failed"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_check" "gone" { id = 42 }`,
				ExpectError: regexp.MustCompile(`Could not read the check`),
			},
		},
	})
}

func TestCheckCollectionDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	template, other := fake.AddCheckCollectionTemplate("all"), fake.AddCheckCollectionTemplate("network")
	fake.AddCheckCollectionTemplate("disk")
	fake.AddCheckCollection("4711", template)
	fake.AddCheckCollection("4712", template)
	fake.EndNextRunAs("failed")
	one := fake.AddCheckCollection("4711", other)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_check_collections" "all" {}
data "contabo_check_collections" "server" { object_id = "4711" }
data "contabo_check_collections" "of_template" {
  check_collection_template_id = %[1]d
  exclude_check_statuses       = ["successful", "skipped"]
}
data "contabo_check_collection" "one" { id = %[2]d }
data "contabo_check_collection" "attention" {
  id                     = %[2]d
  exclude_check_statuses = ["successful", "warn"]
}
data "contabo_check_collection_templates" "all" { object_type = "vserver" }
data "contabo_check_collection_templates" "later" { modification_start_time = "2026-12-02T00:00:00Z" }
data "contabo_check_collection_template" "one" { id = %[1]d }`, other, one),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_check_collections.all", "check_collections.#", "3"),
					resource.TestCheckResourceAttr("data.contabo_check_collections.all", "check_collections.2.id", fmt.Sprint(one)),
					resource.TestCheckResourceAttr("data.contabo_check_collections.all", "check_collections.0.checks.#", "3"),
					resource.TestCheckResourceAttr("data.contabo_check_collections.server", "check_collections.#", "2"),
					resource.TestCheckResourceAttr("data.contabo_check_collections.of_template", "check_collections.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_check_collections.of_template", "check_collections.0.checks.#", "0"),
					resource.TestCheckResourceAttr("data.contabo_check_collection.one", "checks.#", "3"),
					resource.TestCheckResourceAttr("data.contabo_check_collection.one", "checks.0.check_collection_id", fmt.Sprint(one)),
					resource.TestCheckResourceAttrPair("data.contabo_check_collection.one", "check_templates.1.check_id", "data.contabo_check_collection.one", "checks.1.id"),
					resource.TestCheckResourceAttr("data.contabo_check_collection.attention", "checks.#", "0"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_templates.all", "check_collection_templates.#", "3"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_templates.all", "check_collection_templates.2.name", "disk"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_templates.later", "check_collection_templates.#", "0"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_template.one", "name", "network"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_template.one", "description", "What network does"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_template.one", "check_templates.#", "3"),
					resource.TestCheckNoResourceAttr("data.contabo_check_collection_template.one", "check_templates.0.parent_check_template_id"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_template.one", "check_templates.2.parent_check_template_id", "2"),
					resource.TestCheckResourceAttr("data.contabo_check_collection_template.one", "check_templates.2.remedy_templates.0.id", "101"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_check_collection" "gone" { id = 42 }`,
				ExpectError: regexp.MustCompile(`Could not read the check collection`),
			},
			{
				Config:      against(fake) + `data "contabo_check_collection_template" "gone" { id = 42 }`,
				ExpectError: regexp.MustCompile(`Could not read the check collection template`),
			},
		},
	})
}

func TestRemedyDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for range 3 {
		fake.AddRemedy("4711", 101, "successful")
	}
	failed := fake.AddRemedy("4712", 102, "failed")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + fmt.Sprintf(`
data "contabo_remedies" "all" {}
data "contabo_remedies" "failed" { status = "failed" }
data "contabo_remedies" "restarts" {
  object_id          = "4711"
  remedy_template_id = 101
}
data "contabo_remedy" "one" { id = %d }`, failed),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_remedies.all", "remedies.#", "4"),
					resource.TestCheckResourceAttr("data.contabo_remedies.all", "remedies.3.id", fmt.Sprint(failed)),
					resource.TestCheckResourceAttr("data.contabo_remedies.failed", "remedies.#", "1"),
					resource.TestCheckResourceAttr("data.contabo_remedies.restarts", "remedies.#", "3"),
					resource.TestCheckResourceAttr("data.contabo_remedy.one", "note", "fail_remedy_failed"),
					resource.TestCheckResourceAttr("data.contabo_remedy.one", "object_id", "4712"),
				),
			},
			{
				Config:      against(fake) + `data "contabo_remedy" "gone" { id = 42 }`,
				ExpectError: regexp.MustCompile(`Could not read the remedy`),
			},
		},
	})
}

// The stand-in cannot answer like this, because the description promises a
// number for each of these fields.
func TestRunsMayLackNumbers(t *testing.T) {
	var check contabo.ExtCheckResponse
	if err := json.Unmarshal([]byte(`{"checkId":12345.0,"checkCollectionId":null,"durationMs":null}`), &check); err != nil {
		t.Fatal(err)
	}
	var remedy contabo.ExtRemedyResponse
	if err := json.Unmarshal([]byte(`{"remedyId":12345.0,"remedyCollectionId":null,"durationMs":null}`), &remedy); err != nil {
		t.Fatal(err)
	}
	var diags diag.Diagnostics
	c, r := checkFromAPI(check, &diags), remedyFromAPI(remedy)
	if diags.HasError() || c.ID.ValueInt64() != 12345 || !c.CheckCollectionID.IsNull() || c.DurationMs.ValueInt64() != 0 {
		t.Errorf("check: %+v, %v", c, diags)
	}
	if r.ID.ValueInt64() != 12345 || !r.RemedyCollectionID.IsNull() || r.DurationMs.ValueInt64() != 0 {
		t.Errorf("remedy: %+v", r)
	}
}

func TestCancelRun(t *testing.T) {
	refused := errors.New("already finished")
	gone := &contabo.APIError{StatusCode: http.StatusNotFound}
	for name, c := range map[string]struct {
		statuses   []string // what each look finds; "" for a run that is gone
		refusal    error
		wantCancel bool
		wantErr    error
	}{
		"finished":                {statuses: []string{"warn"}},
		"gone":                    {statuses: []string{""}},
		"running":                 {statuses: []string{"running"}, wantCancel: true},
		"an unknown status":       {statuses: []string{"paused"}, wantCancel: true},
		"finished in between":     {statuses: []string{"running", "successful"}, refusal: refused, wantCancel: true},
		"gone in between":         {statuses: []string{"running"}, refusal: gone, wantCancel: true},
		"cannot be cancelled now": {statuses: []string{"running", "running"}, refusal: refused, wantCancel: true, wantErr: refused},
	} {
		t.Run(name, func(t *testing.T) {
			cancelled := false
			left := slices.Clone(c.statuses)
			err := cancelRun(context.Background(), func(context.Context) (types.String, error) {
				status := left[0]
				left = left[1:]
				if status == "" {
					return types.StringNull(), gone
				}
				return types.StringValue(status), nil
			}, func(context.Context) error {
				cancelled = true
				return c.refusal
			})
			if !errors.Is(err, c.wantErr) || cancelled != c.wantCancel {
				t.Errorf("error %v, cancelled %t; want %v, %t", err, cancelled, c.wantErr, c.wantCancel)
			}
		})
	}
}

// A remedy restarts or moves a server. Contabo dropping it from its records
// must not make OpenTofu carry it out once more.
func TestRemedyThatContaboForgets(t *testing.T) {
	const name = "contabo_remedy.it"
	remember := func(id *int64) resource.TestCheckFunc {
		return func(s *terraform.State) (err error) {
			*id, err = strconv.ParseInt(s.RootModule().Resources[name].Primary.ID, 10, 64)
			return err
		}
	}

	t.Run("finished", func(t *testing.T) {
		fake := fakeapi.New(t)
		var id int64
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{Config: runConfig(fake, "remedy", 101, ""), Check: remember(&id)},
				{
					PreConfig:        func() { fake.RemoveRun(id) },
					Config:           runConfig(fake, "remedy", 101, ""),
					ConfigPlanChecks: runAction("remedy", plancheck.ResourceActionNoop),
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr(name, "status", "successful"),
						resource.TestCheckResourceAttr(name, "note", "instance_reboot_successful"),
						called(fake, "startExtRemedy", 1)),
				},
				{
					// It is only not repeated by itself; asking for it still works.
					Config:           runConfig(fake, "remedy", 101, `triggers = { again = "1" }`),
					ConfigPlanChecks: runAction("remedy", plancheck.ResourceActionReplace),
					Check:            called(fake, "startExtRemedy", 2),
				},
			},
		})
	})

	t.Run("unfinished", func(t *testing.T) {
		fake := fakeapi.New(t)
		fake.StallRuns(true)
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{
					Config:      runConfig(fake, "remedy", 101, `timeouts { create = "200ms" }`),
					ExpectError: regexp.MustCompile(`still\s+not\s+done`),
				},
				{
					// Nobody knows how it ended, so it is run again.
					PreConfig: func() {
						fake.StallRuns(false)
						fake.RemoveRun(fake.RemedyIDs()[0])
					},
					Config:           runConfig(fake, "remedy", 101, ""),
					ConfigPlanChecks: runAction("remedy", plancheck.ResourceActionCreate),
					Check:            resource.TestCheckResourceAttr(name, "status", "successful"),
				},
			},
		})
	})

	t.Run("never there", func(t *testing.T) {
		fake := fakeapi.New(t)
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{{
				Config:      runConfig(fake, "remedy", 101, "") + "\nimport {\n  to = contabo_remedy.it\n  id = \"4242\"\n}",
				ExpectError: regexp.MustCompile(`(?i)non-existent`),
			}},
		})
		if n := fake.Calls()["startExtRemedy"]; n != 0 {
			t.Errorf("importing a remedy that does not exist started %d", n)
		}
	})
}
