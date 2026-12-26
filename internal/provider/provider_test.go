package provider

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// The test library runs configurations through a real command line tool and
// downloads Terraform when none is named. This provider is for OpenTofu only,
// so the tests name the installed tofu and refuse to run without it.
func TestMain(m *testing.M) {
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		fmt.Fprintln(os.Stderr, "These tests run the provider through OpenTofu. Install it (https://opentofu.org/docs/intro/install/) and make sure `tofu` is on the PATH.")
		os.Exit(1)
	}
	os.Setenv("TF_ACC_TERRAFORM_PATH", tofu)
	os.Setenv("TF_ACC_PROVIDER_HOST", "registry.opentofu.org")
	os.Setenv("TF_ACC_PROVIDER_NAMESPACE", "ezintz")

	// A developer's own credentials must not leak into tests that are meant
	// to talk to the stand-in only.
	for _, name := range []string{"CONTABO_CLIENT_ID", "CONTABO_CLIENT_SECRET", "CONTABO_API_USER", "CONTABO_API_PASSWORD", "CONTABO_API_URL", "CONTABO_TOKEN_URL", installAgainEnv} {
		os.Unsetenv(name)
	}
	// The migration tests run go build. With HOME replaced below, Go would
	// download every module into the temporary home, and it writes them
	// read-only, so removing that home would fail and leave them on disk.
	for _, name := range []string{"GOMODCACHE", "GOCACHE"} {
		out, err := exec.Command("go", "env", name).Output()
		if err != nil {
			fmt.Fprintf(os.Stderr, "go env %s: %v\n", name, err)
			os.Exit(1)
		}
		os.Setenv(name, strings.TrimSpace(string(out)))
	}
	home, err := os.MkdirTemp("", "contabo-provider-test-home")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("HOME", home)

	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "removing the temporary home:", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

var testProviders = map[string]func() (tfprotov6.ProviderServer, error){
	"contabo": providerserver.NewProtocol6WithError(New("test")()),
}

// against returns the provider block that points the provider at the stand-in.
func against(fake *fakeapi.Server) string {
	return fmt.Sprintf(`
provider "contabo" {
  client_id     = %q
  client_secret = %q
  api_user      = %q
  api_password  = %q
  api_url       = %q
  token_url     = %q
}
`, fakeapi.ClientID, fakeapi.ClientSecret, fakeapi.APIUser, fakeapi.APIPassword, fake.URL, fake.TokenURL)
}

func TestProviderSaysWhichCredentialsAreMissing(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "contabo" {
  client_id = "DE-1"
  api_user  = "someone@example.com"
  api_url   = %q
  token_url = %q
}
data "contabo_tags" "all" {}
`, fake.URL, fake.TokenURL),
			ExpectError: regexp.MustCompile(`No client secret, API password found`),
		}},
	})
}

func TestProviderExplainsARefusedLogin(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "contabo" {
  client_id     = %q
  client_secret = %q
  api_user      = %q
  api_password  = "the-panel-password"
  api_url       = %q
  token_url     = %q
}
data "contabo_tags" "all" {}
`, fakeapi.ClientID, fakeapi.ClientSecret, fakeapi.APIUser, fake.URL, fake.TokenURL),
			ExpectError: regexp.MustCompile(`(?s)Invalid user credentials.*not\s+the\s+panel\s+password`),
		}},
	})
}

func TestProviderReadsCredentialsFromEnvironmentThenCntbFile(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddTag("web", "#0A78C3")

	// The client secret and password come from the file, the rest from the
	// environment, to show that each value is looked up on its own.
	t.Setenv("CONTABO_CLIENT_ID", fakeapi.ClientID)
	t.Setenv("CONTABO_API_USER", fakeapi.APIUser)
	t.Setenv("CONTABO_API_URL", fake.URL)
	t.Setenv("CONTABO_TOKEN_URL", fake.TokenURL)
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := fmt.Sprintf("oauth2-clientid: ignored-because-the-environment-has-one\noauth2-client-secret: %s\noauth2-password: %s\n",
		fakeapi.ClientSecret, fakeapi.APIPassword)
	if err := os.WriteFile(home+"/.cntb.yaml", []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: `data "contabo_tags" "all" {}`,
			Check:  resource.TestCheckResourceAttr("data.contabo_tags.all", "tags.0.name", "web"),
		}},
	})
}
