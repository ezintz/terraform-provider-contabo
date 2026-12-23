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

// idOf reads the numeric id of a resource from the state.
func idOf(s *terraform.State, address string) (int64, error) {
	found, ok := s.RootModule().Resources[address]
	if !ok {
		return 0, fmt.Errorf("%s is not in the state", address)
	}
	return strconv.ParseInt(found.Primary.Attributes["id"], 10, 64)
}

func TestSecretResourceWithAStoredValue(t *testing.T) {
	fake := fakeapi.New(t)
	var id int64
	held := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			current, err := idOf(s, "contabo_secret.key")
			if err != nil {
				return err
			}
			if id != 0 && current != id {
				return fmt.Errorf("secret was replaced: id %d, was %d", current, id)
			}
			id = current
			if got := fake.SecretValue(id); got != want {
				return fmt.Errorf("Contabo holds %q, want %q", got, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
resource "contabo_secret" "key" {
  name  = "laptop"
  type  = "ssh"
  value = "ssh-ed25519 AAAAC3Nz first"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					held("ssh-ed25519 AAAAC3Nz first"),
					resource.TestCheckResourceAttr("contabo_secret.key", "name", "laptop"),
					resource.TestCheckResourceAttr("contabo_secret.key", "type", "ssh"),
					resource.TestCheckResourceAttr("contabo_secret.key", "value", "ssh-ed25519 AAAAC3Nz first"),
					resource.TestCheckResourceAttr("contabo_secret.key", "created_at", "2026-12-01T09:30:00Z"),
					resource.TestCheckNoResourceAttr("contabo_secret.key", "value_wo"),
				),
			},
			{
				// The value is not imported: the configuration is the source
				// of it, and the next apply sends it.
				ResourceName:            "contabo_secret.key",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"value"},
			},
			{
				Config: against(fake) + `
resource "contabo_secret" "key" {
  name  = "laptop-2026"
  type  = "ssh"
  value = "ssh-ed25519 AAAAC3Nz second"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					held("ssh-ed25519 AAAAC3Nz second"),
					resource.TestCheckResourceAttr("contabo_secret.key", "name", "laptop-2026"),
				),
			},
			{
				// A secret cannot change its type, so a new one is made.
				Config: against(fake) + `
resource "contabo_secret" "key" {
  name  = "laptop-2026"
  type  = "password"
  value = "Sup3r-secret"
}`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("contabo_secret.key", plancheck.ResourceActionReplace),
					},
				},
			},
		},
	})
}

func TestSecretResourceKeepsAWriteOnlyValueOutOfTheState(t *testing.T) {
	fake := fakeapi.New(t)
	config := func(value string, version int) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_secret" "root" {
  name             = "root"
  type             = "password"
  value_wo         = %q
  value_wo_version = %d
}`, value, version)
	}
	holds := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			id, err := idOf(s, "contabo_secret.root")
			if err != nil {
				return err
			}
			if got := fake.SecretValue(id); got != want {
				return fmt.Errorf("Contabo holds %q, want %q", got, want)
			}
			for name, value := range s.RootModule().Resources["contabo_secret.root"].Primary.Attributes {
				if value == want {
					return fmt.Errorf("the state holds the secret in %q", name)
				}
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("First-passw0rd", 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					holds("First-passw0rd"),
					resource.TestCheckNoResourceAttr("contabo_secret.root", "value"),
					resource.TestCheckResourceAttr("contabo_secret.root", "value_wo_version", "1"),
				),
			},
			{
				// OpenTofu cannot see that the value changed, so nothing is
				// planned and Contabo keeps the first one.
				Config: config("Second-passw0rd", 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: holds("First-passw0rd"),
			},
			{
				Config: config("Second-passw0rd", 2),
				Check:  holds("Second-passw0rd"),
			},
			{
				// A change of name alone does not send the value again.
				PreConfig: func() {},
				Config: against(fake) + `
resource "contabo_secret" "root" {
  name             = "root-renamed"
  type             = "password"
  value_wo         = "Third-passw0rd-that-must-not-be-sent"
  value_wo_version = 2
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					holds("Second-passw0rd"),
					resource.TestCheckResourceAttr("contabo_secret.root", "name", "root-renamed"),
				),
			},
		},
	})
}

func TestSecretResourceWantsExactlyOneValue(t *testing.T) {
	fake := fakeapi.New(t)
	for name, tc := range map[string]struct{ arguments, want string }{
		"both":       {`value = "a-Passw0rd"` + "\n" + `value_wo = "a-Passw0rd"` + "\n" + `value_wo_version = 1`, `(?s)2\s+attributes\s+specified|Invalid Attribute Combination`},
		"neither":    {``, `(?s)No\s+attribute\s+specified|Missing Attribute Configuration|Invalid Attribute Combination`},
		"no version": {`value_wo = "a-Passw0rd"`, `value_wo_version`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config: against(fake) + fmt.Sprintf(`
resource "contabo_secret" "root" {
  name = "root"
  type = "password"
  %s
}`, tc.arguments),
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestSecretIsMadeAgainAfterItWasDeletedOutside(t *testing.T) {
	fake := fakeapi.New(t)
	var id int64
	config := against(fake) + `
resource "contabo_secret" "key" {
  name  = "laptop"
  type  = "ssh"
  value = "ssh-ed25519 AAAAC3Nz first"
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) (err error) {
					id, err = idOf(s, "contabo_secret.key")
					return err
				},
			},
			{
				PreConfig: func() { fake.RemoveSecret(id) },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("contabo_secret.key", plancheck.ResourceActionCreate),
					},
				},
			},
		},
	})
}

func TestSecretDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	fake.AddSecret("root", "password", "Passw0rd-1")
	laptop := fake.AddSecret("laptop", "ssh", "ssh-ed25519 AAAA laptop")
	fake.AddSecret("desktop", "ssh", "ssh-ed25519 AAAA desktop")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_secrets" "all" {}
data "contabo_secrets" "keys" {
  type = "ssh"
}
data "contabo_secrets" "top" {
  name = "top"
}
data "contabo_secret" "laptop" {
  id = %d
}`, laptop),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_secrets.all", "secrets.#", "3"),
				resource.TestCheckResourceAttr("data.contabo_secrets.keys", "secrets.#", "2"),
				resource.TestCheckResourceAttr("data.contabo_secrets.keys", "secrets.0.name", "laptop"),
				resource.TestCheckResourceAttr("data.contabo_secrets.top", "secrets.#", "2"),
				resource.TestCheckResourceAttr("data.contabo_secret.laptop", "name", "laptop"),
				resource.TestCheckResourceAttr("data.contabo_secret.laptop", "type", "ssh"),
				resource.TestCheckResourceAttr("data.contabo_secret.laptop", "value", "ssh-ed25519 AAAA laptop"),
			),
		}},
	})
}
