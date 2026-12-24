package provider

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

var aServer = regexp.MustCompile(`^/v1/compute/instances/\d+$`)

func TestALostReinstallationIsNotRepeatedByTheNextApply(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	lostAnswers{method: http.MethodPut, path: aServer, status: http.StatusBadGateway, times: 1}.before(t, fake)
	defer func() {
		if n := fake.Calls()["reinstallInstance"]; n != 1 {
			t.Errorf("the server was installed again %d times, want once", n)
		}
	}()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: instanceConfig(fake, `user_data = "one"`)},
			{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: regexp.MustCompile(`502 Bad Gateway`)},
			{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: regexp.MustCompile(`not\s+known`)},
		},
	})
}
