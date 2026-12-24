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

// The gateway answers the change itself, so Contabo never hears of it. Taking
// the redirect for a success would put a name into the state that the server
// does not have.
func TestARedirectedChangeIsNotRecorded(t *testing.T) {
	for name, location := range map[string]string{"without a location": "", "with a location": "/v1/compute/instances/1001"} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			target, err := url.Parse(fake.URL)
			if err != nil {
				t.Fatal(err)
			}
			proxy := httputil.NewSingleHostReverseProxy(target)
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPatch {
					proxy.ServeHTTP(w, r)
					return
				}
				if location != "" {
					w.Header().Set("Location", location)
				}
				w.WriteHeader(http.StatusFound)
			}))
			t.Cleanup(gateway.Close)
			fake.URL = gateway.URL
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{
					{Config: instanceConfig(fake, `display_name = "one"`)},
					{Config: instanceConfig(fake, `display_name = "two"`), ExpectError: regexp.MustCompile(`(?s)rename\s+the\s+server.*302\s+Found`)},
					{Config: instanceConfig(fake, `display_name = "one"`), PlanOnly: true},
				},
			})
		})
	}
}
