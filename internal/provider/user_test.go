package provider

import (
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func expectAccountArea(object string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(object, action)}}
}

func TestUserResource(t *testing.T) {
	fake := fakeapi.New(t)
	role := fake.AddRole("operators")
	const object = "contabo_user.jane"
	var id string
	rememberID := func(s *terraform.State) error {
		id = s.RootModule().Resources[object].Primary.Attributes["id"]
		return nil
	}
	isSame := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			if got := s.RootModule().Resources[object].Primary.Attributes["id"]; (got == id) != want {
				return fmt.Errorf("id is %s and was %s; same user wanted: %t", got, id, want)
			}
			return nil
		}
	}
	short := against(fake) + `
resource "contabo_user" "jane" {
  first_name = "Jane"
  last_name  = "Doe"
  email      = "Jane.Doe@example.com"
  locale     = "en"
}`
	full := against(fake) + fmt.Sprintf(`
resource "contabo_user" "jane" {
  first_name         = "Janet"
  last_name          = "Roe"
  email              = "Jane.Doe@example.com"
  locale             = "pt-BR"
  enabled            = false
  totp               = true
  secondary_email    = true
  send_invoice_email = true
  roles              = [%d, 1]
}`, role)
	other := against(fake) + `
resource "contabo_user" "jane" {
  first_name = "Jane"
  last_name  = "Doe"
  email      = "jane@example.org"
  locale     = "en"
}`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: short,
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberID,
					resource.TestCheckResourceAttrSet(object, "id"),
					resource.TestCheckResourceAttr(object, "first_name", "Jane"),
					resource.TestCheckResourceAttr(object, "last_name", "Doe"),
					// The stand-in stores the address in lower case.
					resource.TestCheckResourceAttr(object, "email", "Jane.Doe@example.com"),
					resource.TestCheckResourceAttr(object, "email_verified", "false"),
					resource.TestCheckResourceAttr(object, "enabled", "true"),
					resource.TestCheckResourceAttr(object, "totp", "false"),
					resource.TestCheckResourceAttr(object, "secondary_email", "false"),
					resource.TestCheckNoResourceAttr(object, "secondary_email_address"),
					resource.TestCheckResourceAttr(object, "locale", "en"),
					resource.TestCheckResourceAttr(object, "roles.#", "0"),
					resource.TestCheckResourceAttr(object, "owner", "false"),
					resource.TestCheckResourceAttr(object, "send_invoice_email", "false"),
					resource.TestCheckResourceAttr(object, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(object, "customer_id", "54321"),
				),
			},
			{
				ResourceName:            object,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"email"}, // comes back in lower case
			},
			{
				ResourceName:  object,
				ImportState:   true,
				ImportStateId: "jane.doe@example.com",
				ExpectError:   regexp.MustCompile(`Not a user id`),
			},
			{
				Config: full,
				Check: resource.ComposeAggregateTestCheckFunc(
					isSame(true),
					resource.TestCheckResourceAttr(object, "first_name", "Janet"),
					resource.TestCheckResourceAttr(object, "last_name", "Roe"),
					resource.TestCheckResourceAttr(object, "enabled", "false"),
					resource.TestCheckResourceAttr(object, "totp", "true"),
					resource.TestCheckResourceAttr(object, "secondary_email", "true"),
					resource.TestCheckResourceAttr(object, "send_invoice_email", "true"),
					resource.TestCheckResourceAttr(object, "locale", "pt-BR"),
					resource.TestCheckResourceAttr(object, "roles.#", "2"),
				),
			},
			{
				// The second factor stays when it leaves the configuration; the
				// roles do not.
				Config: short,
				Check: resource.ComposeAggregateTestCheckFunc(
					isSame(true),
					resource.TestCheckResourceAttr(object, "totp", "true"),
					resource.TestCheckResourceAttr(object, "secondary_email", "true"),
					resource.TestCheckResourceAttr(object, "roles.#", "0"),
					resource.TestCheckResourceAttr(object, "enabled", "true"),
				),
			},
			{
				PreConfig: func() {
					fake.ChangeUser(id, func(u *contabo.UserResponse) {
						u.Totp = false
						u.EmailVerified = true
					})
				},
				Config:           short,
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionNoop),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(object, "totp", "false"),
					resource.TestCheckResourceAttr(object, "email_verified", "true"),
				),
			},
			{
				Config:           other,
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					isSame(false),
					rememberID,
				),
			},
			{
				PreConfig:        func() { fake.RemoveUser(id) },
				Config:           other,
				ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionCreate),
				Check:            isSame(false),
			},
		},
	})
	if n := fake.Calls()["deleteUser"]; n != 2 {
		t.Errorf("deleteUser called %d times, want once for the replacement and once at the end", n)
	}
}

func TestUserResourceRejectsBadValuesBeforeAnyCall(t *testing.T) {
	for name, test := range map[string]struct{ email, locale, want string }{
		"address":  {"jane", "en", `must be an e-mail address`},
		"language": {"jane@example.com", "fr", `value must be one of`},
	} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config: against(fake) + fmt.Sprintf(`
resource "contabo_user" "jane" {
  first_name = "Jane"
  last_name  = "Doe"
  email      = %q
  locale     = %q
}`, test.email, test.locale),
					ExpectError: regexp.MustCompile(test.want),
				}},
			})
			if calls := fake.Calls(); len(calls) != 0 {
				t.Errorf("Contabo was called for an invalid configuration: %v", calls)
			}
		})
	}
}

func TestUserDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2 // the owner and four users come in three pages
	role := fake.AddRole("operators")
	jane := fake.AddUser("jane@example.com", role)
	fake.AddUser("joe@example.com")
	fake.AddUser("ann@example.org")
	off := fake.AddUser("off@example.org")
	second := "jane@example.net"
	fake.ChangeUser(jane, func(u *contabo.UserResponse) { u.SecondaryEmail, u.SecondaryEmailAddress = true, &second })
	fake.ChangeUser(off, func(u *contabo.UserResponse) { u.Enabled, u.LastName = false, "Gone" })

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_users" "all" {}
data "contabo_users" "org" { email = "example.org" }
data "contabo_users" "off" { enabled = false }
data "contabo_users" "owner" { owner = true }
data "contabo_users" "others" { default = false }
data "contabo_users" "gone" { search = "Gone" }
data "contabo_user" "jane" { id = %q }`, jane),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_users.all", "users.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_users.all", "users.4.id", off),
				resource.TestCheckResourceAttr("data.contabo_users.org", "users.#", "2"),
				resource.TestCheckResourceAttr("data.contabo_users.off", "users.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_users.owner", "users.0.id", fakeapi.OwnUserID),
				resource.TestCheckResourceAttr("data.contabo_users.others", "users.#", "4"),
				resource.TestCheckResourceAttr("data.contabo_users.gone", "users.0.id", off),
				resource.TestCheckResourceAttr("data.contabo_user.jane", "email", "jane@example.com"),
				resource.TestCheckResourceAttr("data.contabo_user.jane", "secondary_email_address", second),
				resource.TestCheckResourceAttr("data.contabo_user.jane", "roles.0", fmt.Sprint(role)),
			),
		}},
	})
}

func TestUserDataSourceFailsForAnUnknownUser(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      against(fake) + `data "contabo_user" "gone" { id = "nobody" }`,
			ExpectError: regexp.MustCompile(`Could not read the user`),
		}},
	})
}

func TestUserCommandsRunOncePerTrigger(t *testing.T) {
	const redirect = "https://example.com/welcome"
	for typeName, test := range map[string]struct {
		operation string
		redirect  bool
	}{
		"contabo_user_password_reset":       {"resetPassword", true},
		"contabo_user_email_verification":   {"resendEmailVerification", true},
		"contabo_user_email_change_request": {"requestEmailChange", false},
		"contabo_user_recovery_codes_reset": {"requestRecoveryCodesReset", false},
	} {
		t.Run(typeName, func(t *testing.T) {
			fake := fakeapi.New(t)
			fake.ChangeUser(fakeapi.OwnUserID, func(u *contabo.UserResponse) { u.Totp = true })
			expected := fakeapi.UserCommand{Operation: test.operation, UserID: fakeapi.OwnUserID}
			line := ""
			if test.redirect {
				expected.RedirectURL = redirect
				line = fmt.Sprintf("redirect_url = %q", redirect)
			}
			want := func(n int) resource.TestCheckFunc {
				return func(*terraform.State) error {
					if got := fake.UserCommands(); !slices.Equal(got, slices.Repeat([]fakeapi.UserCommand{expected}, n)) {
						return fmt.Errorf("commands received: %+v, want %d times %+v", got, n, expected)
					}
					return nil
				}
			}
			config := func(run string) string {
				return against(fake) + fmt.Sprintf(`
resource %q "it" {
  user_id  = %q
  triggers = { run = %q }
  %s
}`, typeName, fakeapi.OwnUserID, run, line)
			}
			object := typeName + ".it"

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{
					{
						Config: config("1"),
						Check: resource.ComposeAggregateTestCheckFunc(
							want(1),
							resource.TestCheckResourceAttr(object, "user_id", fakeapi.OwnUserID),
							resource.TestCheckResourceAttr(object, "triggers.run", "1"),
						),
					},
					{Config: config("1"), Check: want(1)},
					{Config: config("2"), ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionReplace), Check: want(2)},
					{
						PreConfig:        func() { fake.RemoveUser(fakeapi.OwnUserID) },
						Config:           config("2"),
						ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionNoop),
					},
				},
			})
			if err := want(2)(nil); err != nil {
				t.Errorf("destroying the resource must do nothing: %v", err)
			}
		})
	}
}

func TestUserCommandsReportARefusal(t *testing.T) {
	fake := fakeapi.New(t)
	jane := fake.AddUser("jane@example.com")
	step := func(typeName, user, want string) resource.TestStep {
		return resource.TestStep{
			Config:      against(fake) + fmt.Sprintf("resource %q \"it\" {\n user_id = %q\n}", typeName, user),
			ExpectError: regexp.MustCompile(want),
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			step("contabo_user_password_reset", "", `at least 1`),
			step("contabo_user_password_reset", "nobody", `Could not send the e-mail for a new password`),
			step("contabo_user_email_change_request", jane, `403`),
			step("contabo_user_recovery_codes_reset", fakeapi.OwnUserID, `2FA is not set up`),
		},
	})
	if got := fake.UserCommands(); len(got) != 0 {
		t.Errorf("commands carried out: %+v", got)
	}
}

func TestUserClientSecret(t *testing.T) {
	fake := fakeapi.New(t)
	const object = "contabo_user_client_secret.new"
	replaced := func(n int) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			if got := fake.Calls()["generateClientSecret"]; got != n {
				return fmt.Errorf("the secret was replaced %d times, want %d", got, n)
			}
			return resource.TestCheckResourceAttr(object, "secret", fake.CurrentClientSecret())(s)
		}
	}
	config := func(run string) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_user_client_secret" "new" {
  triggers = { run = %q }
}`, run)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config("1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					replaced(1),
					resource.TestCheckResourceAttr(object, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(object, "customer_id", "54321"),
				),
			},
			{Config: config("1"), Check: replaced(1)},
			{Config: config("2"), ConfigPlanChecks: expectAccountArea(object, plancheck.ResourceActionReplace), Check: replaced(2)},
			{
				Config: config("2") + `
data "contabo_user_client" "this" {}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_user_client.this", "client_id", fakeapi.ClientID),
					resource.TestCheckResourceAttrPair("data.contabo_user_client.this", "secret", object, "secret"),
					resource.TestCheckResourceAttrSet("data.contabo_user_client.this", "id"),
				),
			},
		},
	})
	if n := fake.Calls()["generateClientSecret"]; n != 2 {
		t.Errorf("destroying the resource must do nothing, but the secret was replaced %d times", n)
	}
}

func TestUserIsPasswordSetDataSource(t *testing.T) {
	fake := fakeapi.New(t)
	jane := fake.AddUser("jane@example.com")
	config := against(fake) + fmt.Sprintf(`
data "contabo_user_is_password_set" "me" {}
data "contabo_user_is_password_set" "jane" { user_id = %q }`, jane)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_user_is_password_set.me", "is_password_set", "true"),
					resource.TestCheckResourceAttr("data.contabo_user_is_password_set.jane", "is_password_set", "false"),
				),
			},
			{
				PreConfig: func() { fake.SetPassword(jane) },
				Config:    config,
				Check:     resource.TestCheckResourceAttr("data.contabo_user_is_password_set.jane", "is_password_set", "true"),
			},
		},
	})
}
