package provider

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// losingAnswers puts a gateway before the stand-in that passes on the calls with
// this method and path, and answers them with status whatever came back.
func losingAnswers(t *testing.T, fake *fakeapi.Server, method string, path *regexp.Regexp, status int) {
	t.Helper()
	target, err := url.Parse(fake.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == method && path.MatchString(r.URL.Path) {
			proxy.ServeHTTP(httptest.NewRecorder(), r)
			w.WriteHeader(status)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(gateway.Close)
	fake.URL = gateway.URL
}

// Contabo has begun to erase the disk, but nobody was told. The provider cannot
// know either, so the error has to keep the reader from applying once more.
func TestAReinstallationWhoseAnswerIsLostWarnsOfTheNextApply(t *testing.T) {
	fake := fakeapi.New(t)
	losingAnswers(t, fake, http.MethodPut, regexp.MustCompile(`^/v1/compute/instances/\d+$`), http.StatusBadGateway)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: instanceConfig(fake, `user_data = "one"`)},
			{
				Config:      instanceConfig(fake, `user_data = "two"`),
				ExpectError: regexp.MustCompile(`(?s)502 Bad Gateway.*installation\s+may\s+have\s+started.*before\s+applying\s+again`),
			},
		},
	})
	if n := fake.Calls()["reinstallInstance"]; n != 1 {
		t.Errorf("the server was installed again %d times, want once", n)
	}
}

func TestAClientSecretWhoseAnswerIsLostIsReplacedOnce(t *testing.T) {
	fake := fakeapi.New(t)
	losingAnswers(t, fake, http.MethodPut, regexp.MustCompile(`^/v1/users/client/secret$`), http.StatusBadGateway)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      against(fake) + "\nresource \"contabo_user_client_secret\" \"new\" {}\n",
			ExpectError: regexp.MustCompile(`(?s)502 Bad Gateway.*may\s+have\s+replaced\s+the\s+secret.*customer\s+panel`),
		}},
	})
	if n := fake.Calls()["generateClientSecret"]; n != 1 {
		t.Errorf("the secret was replaced %d times, want once", n)
	}
}
