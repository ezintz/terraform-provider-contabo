package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func TestAccountDefaultResource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddAccount("DE", "111", "one@example.com")
	fake.AddAccount("INT", "222", "two@example.com")
	const object = "contabo_account_default.this"
	config := func(tenant, customer string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_account_default" "this" {
  tenant_id   = %q
  customer_id = %q
}`, tenant, customer)
	}
	isDefault := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := fake.DefaultAccount(); got != want {
				return fmt.Errorf("the default account is %s, want %s", got, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("DE", "111"),
				Check: resource.ComposeAggregateTestCheckFunc(
					isDefault("DE/111"),
					resource.TestCheckResourceAttr(object, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(object, "customer_id", "111"),
					resource.TestCheckResourceAttrSet(object, "user_id"),
				),
			},
			{
				ResourceName: object, ImportState: true, ImportStateId: "DE/111", ImportStateVerify: true,
				ImportStateVerifyIdentifierAttribute: "customer_id",
			},
			{
				ResourceName: object, ImportState: true, ImportStateId: "111",
				ExpectError: regexp.MustCompile(`Not an account`),
			},
			{
				Config:           config("INT", "222"),
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionUpdate),
				Check:            isDefault("INT/222"),
			},
			{
				PreConfig:        func() { fake.SetDefaultAccount("DE", "111") },
				Config:           config("INT", "222"),
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionUpdate),
				Check:            isDefault("INT/222"),
			},
			{
				PreConfig:        func() { fake.SetDefaultAccount("DE", "111") },
				Config:           config("INT", "999"),
				ExpectError:      regexp.MustCompile(`Could not make the account the default`),
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionUpdate),
			},
		},
	})
	if got := fake.DefaultAccount(); got != "DE/111" {
		t.Errorf("destroying the resource must do nothing, but the default is now %s", got)
	}
}

func TestAccountDefaultRejectsAnEmptyCustomerBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
resource "contabo_account_default" "this" {
  tenant_id   = "DE"
  customer_id = ""
}`,
			ExpectError: regexp.MustCompile(`at least 1`),
		}},
	})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestAccountsDataSource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // the login's own account and four more come in three pages
	for i := range 4 {
		fake.AddAccount("INT", fmt.Sprint(100+i), fmt.Sprintf("customer-%d@example.org", i))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
data "contabo_accounts" "all" {}
data "contabo_accounts" "default" { default = true }
data "contabo_accounts" "one" { email = "customer-2" }`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_accounts.all", "accounts.#", "5"),
				resource.TestCheckNoResourceAttr("data.contabo_accounts.all", "accounts.0.account_details.company"),
				resource.TestCheckResourceAttr("data.contabo_accounts.all", "accounts.4.customer_id", "103"),
				resource.TestCheckResourceAttr("data.contabo_accounts.default", "accounts.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_accounts.default", "accounts.0.owner", "true"),
				resource.TestCheckResourceAttr("data.contabo_accounts.one", "accounts.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_accounts.one", "accounts.0.role_name", "Support"),
				resource.TestCheckResourceAttr("data.contabo_accounts.one", "accounts.0.account_details.type", "business"),
			),
		}},
	})
}

func TestAccountDefaultWhenNoDefaultIsLeft(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddAccount("DE", "111", "one@example.com")
	const object = "contabo_account_default.this"
	config := against(fake) + `
resource "contabo_account_default" "this" {
  tenant_id   = "DE"
  customer_id = "111"
}`
	isDefault := func(*terraform.State) error {
		if got := fake.DefaultAccount(); got != "DE/111" {
			return fmt.Errorf("the default account is %q, want DE/111", got)
		}
		return nil
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config, Check: isDefault},
			{
				PreConfig:        fake.ClearDefaultAccount,
				Config:           config,
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionCreate),
				Check:            isDefault,
			},
			{
				PreConfig: fake.ClearDefaultAccount,
				Config:    against(fake),
			},
		},
	})
	if got := fake.DefaultAccount(); got != "" {
		t.Errorf("removing the resource must not choose a default, but it is now %s", got)
	}
}

// The echo provider copies ephemeral values into its own state, which is the
// only way a test can see them.
func TestAccountEphemeralTokens(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddAccount("INT", "222", "two@example.com")
	providers := maps.Clone(testProviders)
	providers["echo"] = echoprovider.NewProviderServer()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providers,
		Steps: []resource.TestStep{
			{
				Config: against(fake) + `
ephemeral "contabo_user_sso_token" "panel" {}
ephemeral "contabo_account_token" "other" {
  tenant_id   = "INT"
  customer_id = "222"
  email       = "fake@example.com"
}
provider "echo" {
  data = {
    sso   = ephemeral.contabo_user_sso_token.panel
    other = ephemeral.contabo_account_token.other
  }
}
resource "echo" "seen" {}`,
				ExpectNonEmptyPlan: plansListEphemerals(t),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPreRefresh:  []plancheck.PlanCheck{nothingButEphemerals{}},
					PostApplyPostRefresh: []plancheck.PlanCheck{nothingButEphemerals{}},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("echo.seen", "data.sso.sso_token", regexp.MustCompile(`^sso-\d+$`)),
					resource.TestMatchResourceAttr("echo.seen", "data.sso.url", regexp.MustCompile(`^https://my.contabo.com/account/sso/sso-\d+$`)),
					resource.TestCheckResourceAttr("echo.seen", "data.sso.tenant_id", "DE"),
					resource.TestCheckResourceAttr("echo.seen", "data.sso.customer_id", "54321"),
					resource.TestCheckResourceAttr("echo.seen", "data.other.token", "token-for-222-fake@example.com"),
					resource.TestCheckResourceAttr("echo.seen", "data.other.refresh_token", "refresh-for-222"),
				),
			},
			{
				Config: against(fake) + `
ephemeral "contabo_account_token" "other" {
  tenant_id   = "INT"
  customer_id = "999"
  email       = "fake@example.com"
}`,
				ExpectError: regexp.MustCompile(`Could not get tokens for the account`),
			},
		},
	})
	if got := fake.DefaultAccount(); got != "DE/54321" {
		t.Errorf("asking for tokens changed the default account to %s", got)
	}
}

// plansListEphemerals reports whether the installed tofu names the ephemeral
// resources it will open among the changes of a JSON plan. 1.11 does, later
// versions do not. The test library takes such a plan for one with changes.
func plansListEphemerals(t *testing.T) bool {
	t.Helper()
	out, err := exec.Command("tofu", "version", "-json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var installed struct {
		Version string `json:"terraform_version"`
	}
	if err := json.Unmarshal(out, &installed); err != nil {
		t.Fatal(err)
	}
	return strings.HasPrefix(installed.Version, "1.11.")
}

type nothingButEphemerals struct{}

func (nothingButEphemerals) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, change := range req.Plan.ResourceChanges {
		if change.Mode != "ephemeral" && !change.Change.Actions.NoOp() {
			resp.Error = fmt.Errorf("%s is planned to change: %v", change.Address, change.Change.Actions)
			return
		}
	}
}
