package provider

import (
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

var upgradeFrom = flag.String("upgrade-from", "", "released version, such as 0.1.0, whose state and configurations have to keep working; "+
	"it is downloaded from the OpenTofu registry")

// TestUpgradeFromARelease creates every resource with a released provider and
// then goes on with this build, as a user does who raises the version. The
// state has to be read as it was written, nothing may be planned, and Contabo
// may not be sent a change.
func TestUpgradeFromARelease(t *testing.T) {
	if *upgradeFrom == "" {
		t.Skip("needs the registry; run `make test-upgrade`")
	}
	// Without the cache every one of these tests downloads the release again.
	// The second variable lets tofu use it in a directory that has no lock file.
	t.Setenv("TF_PLUGIN_CACHE_DIR", t.TempDir())
	t.Setenv("TF_PLUGIN_CACHE_MAY_BREAK_DEPENDENCY_LOCK_FILE", "1")
	released := map[string]resource.ExternalProvider{
		"contabo": {Source: "registry.opentofu.org/ezintz/contabo", VersionConstraint: *upgradeFrom},
	}

	for _, key := range slices.Sorted(maps.Keys(resourceConfigs)) {
		t.Run(key, func(t *testing.T) {
			fake := fakeapi.New(t)
			config := asResource(key, resourceConfigs[key](fake))
			address := strings.Fields(strings.ReplaceAll(config, `"`, ""))[1] + ".it"
			var written map[string]string
			var changes int
			resource.UnitTest(t, resource.TestCase{
				Steps: []resource.TestStep{
					{
						ExternalProviders: released,
						Config:            against(fake) + config,
						Check: func(s *terraform.State) error {
							written, changes = maps.Clone(s.RootModule().Resources[address].Primary.Attributes), fake.Changes()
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
							if now := s.RootModule().Resources[address].Primary.Attributes; !maps.Equal(now, written) {
								return fmt.Errorf("the state changed with the upgrade.\n%s wrote: %v\nthis build has: %v", *upgradeFrom, written, now)
							}
							if now := fake.Changes(); now != changes {
								return fmt.Errorf("the upgrade sent Contabo %d calls that change something: %v", now-changes, fake.Calls())
							}
							return nil
						},
					},
				},
			})
		})
	}
}
