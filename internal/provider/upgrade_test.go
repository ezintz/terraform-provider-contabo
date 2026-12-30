package provider

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

var upgradeFrom = flag.String("upgrade-from", "", "released version, such as 0.2.0, whose state and configurations have to keep working; "+
	"it is built from its git tag")

// actionFor names the changed argument in the error of a plan check, which else
// says only which resource it is about.
type actionFor struct {
	argument string
	plancheck.PlanCheck
}

func (a actionFor) CheckPlan(ctx context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	a.PlanCheck.CheckPlan(ctx, req, resp)
	if resp.Error != nil {
		resp.Error = fmt.Errorf("after a change of %s: %w", a.argument, resp.Error)
	}
}

// stateValues returns the attributes of a resource without their number, which
// also counts an argument the release did not have yet and that is not set.
func stateValues(s *terraform.State, address string) map[string]string {
	values := maps.Clone(s.RootModule().Resources[address].Primary.Attributes)
	delete(values, "%")
	return values
}

// buildRelease builds a released version from its git tag and returns the
// directory tofu can install it from. Not downloaded, so that the test does not
// depend on what the registry lists or still has.
func buildRelease(t *testing.T, version string) string {
	t.Helper()
	source, mirror := t.TempDir(), t.TempDir()
	archive := filepath.Join(t.TempDir(), "source.tar")
	binary := filepath.Join(mirror, "registry.opentofu.org/ezintz/contabo", version, runtime.GOOS+"_"+runtime.GOARCH, "terraform-provider-contabo_v"+version)
	build := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", binary, ".")
	build.Dir = source
	for _, step := range []*exec.Cmd{
		exec.Command("git", "-C", "../..", "archive", "--output", archive, "v"+version),
		exec.Command("tar", "-xf", archive, "-C", source),
		build,
	} {
		if out, err := step.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", step.Args, err, out)
		}
	}
	return mirror
}

// TestUpgradeFromARelease creates every resource with a released provider and
// then goes on with this build, as a user does who raises the version. The
// state has to be read as it was written, nothing may be planned, and Contabo
// may not be sent a change. After that, a change of an argument in planChanges has
// to be planned as it was before.
func TestUpgradeFromARelease(t *testing.T) {
	if *upgradeFrom == "" {
		t.Skip("needs the git tag of a release; run `just test-upgrade`")
	}
	t.Setenv("TF_CLI_CONFIG_FILE", settingsForMirror(t, buildRelease(t, *upgradeFrom)))
	released := map[string]resource.ExternalProvider{
		"contabo": {Source: "registry.opentofu.org/ezintz/contabo", VersionConstraint: *upgradeFrom},
	}

	for _, key := range slices.Sorted(maps.Keys(resourceConfigs)) {
		t.Run(key, func(t *testing.T) {
			if lastReleaseWithout[key] == *upgradeFrom {
				t.Skipf("version %s does not have the argument yet", *upgradeFrom)
			}
			fake := fakeapi.New(t)
			config := asResource(key, resourceConfigs[key](fake))
			address := strings.Fields(strings.ReplaceAll(config, `"`, ""))[1] + ".it"
			var written map[string]string
			var changes int
			steps := []resource.TestStep{
				{
					ExternalProviders: released,
					Config:            against(fake) + config,
					Check: func(s *terraform.State) error {
						written, changes = stateValues(s, address), fake.Changes()
						if changes == 0 {
							return fmt.Errorf("%s was created without a call that changes anything", address)
						}
						// Rules out that this build was compared with itself.
						if by := fake.UserAgent(); !strings.HasPrefix(by, "terraform-provider-contabo/"+*upgradeFrom+" ") {
							return fmt.Errorf("%s was created by %q, want version %s", address, by, *upgradeFrom)
						}
						return nil
					},
				},
				{
					ProtoV6ProviderFactories: testProviders,
					Config:                   against(fake) + config,
					ConfigPlanChecks:         resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
					Check: func(s *terraform.State) error {
						if now := stateValues(s, address); !maps.Equal(now, written) {
							return fmt.Errorf("the state changed with the upgrade.\n%s wrote: %v\nthis build has: %v", *upgradeFrom, written, now)
						}
						if now := fake.Changes(); now != changes {
							return fmt.Errorf("the upgrade sent Contabo %d calls that change something: %v", now-changes, fake.Calls())
						}
						return nil
					},
				},
			}
			for _, change := range planChanges[key] {
				if strings.Count(config, change.from) != 1 {
					t.Fatalf("%q is not in the configuration exactly once", change.from)
				}
				steps = append(steps, resource.TestStep{
					ProtoV6ProviderFactories: testProviders,
					Config:                   against(fake) + strings.Replace(config, change.from, change.to, 1),
					PlanOnly:                 true,
					ExpectNonEmptyPlan:       true,
					ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPreRefresh: []plancheck.PlanCheck{
						actionFor{change.argument, plancheck.ExpectResourceAction(address, change.action)},
					}},
				})
			}
			resource.UnitTest(t, resource.TestCase{Steps: steps})
		})
	}
}
