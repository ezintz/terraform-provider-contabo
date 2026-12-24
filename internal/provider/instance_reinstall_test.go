package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

var (
	aServer = regexp.MustCompile(`^/v1/compute/instances/\d+$`)

	// firstReinstallLost loses the answer to the first call that installs a
	// server again. Contabo carries it out.
	firstReinstallLost = lostAnswers{method: http.MethodPut, path: aServer, status: http.StatusBadGateway, times: 1}

	lostNow = regexp.MustCompile(`(?s)502 Bad Gateway.*will\s+not\s+install\s+server\s+\d+\s+again`)
	refused = regexp.MustCompile(`(?s)not\s+known\s+whether\s+server\s+\d+\s+was\s+installed\s+again.*tofu\s+state\s+rm.*CONTABO_INSTALL_AGAIN=[0-9a-f-]{36}`)
)

const theServer = 1001 // the first one a stand-in hands out

// installs runs steps and then compares how often Contabo installed a server again.
func installs(t *testing.T, fake *fakeapi.Server, want int, steps ...resource.TestStep) {
	t.Helper()
	// Deferred, so that it also reports when a step fails.
	defer func() {
		if n := fake.Calls()["reinstallInstance"]; n != want {
			t.Errorf("the server was installed again %d times, want %d", n, want)
		}
	}()
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
}

func countOldImageAtOnce(t *testing.T) {
	before := oldImageCounts
	oldImageCounts = 0
	t.Cleanup(func() { oldImageCounts = before })
}

func TestALostReinstallationIsFoundAtWork(t *testing.T) {
	for name, status := range map[string]int{"500": 500, "502": 502, "503": 503, "504": 504, "broken connection": 0} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			lost := firstReinstallLost
			lost.status = status
			lost.before(t, fake)
			installs(t, fake, 1,
				resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
				resource.TestStep{
					Config: instanceConfig(fake, `user_data = "two"`),
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr(web, "user_data", "two"), resource.TestCheckResourceAttr(web, "status", "running")),
				},
				resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), PlanOnly: true},
			)
		})
	}
}

func TestALostReinstallationIsNotRepeatedByTheNextApply(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	firstReinstallLost.before(t, fake)
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: lostNow},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: refused},
		resource.TestStep{
			// What the new installation changed on the server does not make the
			// same change look like another one, nor does leaving out an argument.
			PreConfig: func() {
				fake.ChangeInstance(theServer, func(i *contabo.InstanceResponse) {
					i.SshKeys, i.ApplicationId = []int64{99}, "app-9"
				})
			},
			Config: instanceConfig(fake, `user_data = "two"`), ExpectError: refused,
		},
		// Going back to the old value plans nothing, but the server may not have it.
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`), PlanOnly: true},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: refused},
	)
}

func TestALostReinstallationIsAlsoRefusedWhenItsValueBecomesKnownDuringTheApply(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	firstReinstallLost.before(t, fake)
	from := func(input string) string {
		return instanceConfig(fake, `user_data = terraform_data.source.output`) +
			fmt.Sprintf("resource \"terraform_data\" \"source\" {\n  input = \"two\"\n  triggers_replace = %q\n}\n", input)
	}
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: from("a"), ExpectError: lostNow},
		resource.TestStep{Config: from("b"), ExpectError: refused},
	)
}

func TestALostReinstallationIsRecordedOnceTheAuditLogShowsIt(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	firstReinstallLost.before(t, fake)
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: lostNow},
		resource.TestStep{
			// Somebody else's change of the same server proves nothing.
			PreConfig: func() {
				fake.AddAudit("/v1/compute/instances/audits", "UPDATED", map[string]any{"instanceId": theServer}, nil)
			},
			Config: instanceConfig(fake, `user_data = "two"`), ExpectError: refused,
		},
		resource.TestStep{
			PreConfig: func() {
				fake.AddAudit("/v1/compute/instances/audits", "UPDATED", map[string]any{
					"instanceId": theServer, "requestId": fake.InstanceRequestID(theServer, "reinstallInstance")}, nil)
			},
			Config:           instanceConfig(fake, `user_data = "two"`),
			ConfigPlanChecks: planned(web, plancheck.ResourceActionUpdate),
			Check:            resource.TestCheckResourceAttr(web, "user_data", "two"),
		},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), PlanOnly: true},
	)
}

func TestALostReinstallationIsRecognisedByItsImage(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	firstReinstallLost.before(t, fake)
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, "image_id = \"image-1\"\nuser_data = \"one\"")},
		resource.TestStep{
			Config: instanceConfig(fake, "image_id = \"image-2\"\nuser_data = \"two\""),
			Check:  resource.TestCheckResourceAttr(web, "user_data", "two"),
		},
	)
}

func TestAReinstallationThatNeverArrivedIsSentAgain(t *testing.T) {
	fake := fakeapi.New(t)
	lost := firstReinstallLost
	lost.undelivered = true
	lost.before(t, fake)
	two := instanceConfig(fake, "image_id = \"image-2\"\nuser_data = \"two\"")
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, "image_id = \"image-1\"\nuser_data = \"one\"")},
		resource.TestStep{Config: two, ExpectError: lostNow},
		resource.TestStep{Config: two, ExpectError: regexp.MustCompile(`(?s)still\s+reports\s+the\s+old\s+image.*plan\s+again`)},
		resource.TestStep{
			PreConfig: func() { countOldImageAtOnce(t) },
			Config:    two,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(web, "user_data", "two"), resource.TestCheckResourceAttr(web, "image_id", "image-2")),
		},
		resource.TestStep{Config: two, PlanOnly: true},
	)
}

// While the server is neither running nor stopped, the old image proves nothing.
func TestTheOldImageOfAnUnsettledServerProvesNothing(t *testing.T) {
	countOldImageAtOnce(t)
	fake := fakeapi.New(t)
	lost := firstReinstallLost
	lost.undelivered = true
	lost.before(t, fake)
	hold := func() {
		fake.ChangeInstance(theServer, func(i *contabo.InstanceResponse) { i.Status = contabo.InstanceStatusError })
	}
	installs(t, fake, 0,
		resource.TestStep{Config: instanceConfig(fake, `image_id = "image-1"`)},
		resource.TestStep{Config: instanceConfig(fake, `image_id = "image-2"`), ExpectError: lostNow},
		resource.TestStep{PreConfig: hold, Config: instanceConfig(fake, `image_id = "image-2"`), ExpectError: refused},
	)
}

func TestTheUserCanSayThatALostReinstallationDidNotHappen(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	firstReinstallLost.before(t, fake)
	two := instanceConfig(fake, `user_data = "two"`)
	installs(t, fake, 2,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: two, ExpectError: lostNow},
		resource.TestStep{
			PreConfig: func() { t.Setenv(installAgainEnv, "11111111-1111-4111-8111-111111111111") },
			Config:    two, ExpectError: refused,
		},
		resource.TestStep{
			PreConfig: func() {
				t.Setenv(installAgainEnv, "11111111-1111-4111-8111-111111111111, "+fake.InstanceRequestID(theServer, "reinstallInstance"))
			},
			Config: two,
			Check:  resource.TestCheckResourceAttr(web, "user_data", "two"),
		},
		resource.TestStep{Config: two, PlanOnly: true},
	)
}

func TestTheUserCanSayThatALostReinstallationHappened(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	firstReinstallLost.before(t, fake)
	two := instanceConfig(fake, `user_data = "two"`)
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: two, ExpectError: lostNow},
		// The block does what `tofu state rm` does.
		resource.TestStep{Config: against(fake) + "removed {\n  from = " + web + "\n  lifecycle {\n    destroy = false\n  }\n}\n"},
		resource.TestStep{
			Config: two + importing(theServer),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(web, "user_data", "two"), called(fake, "cancelInstance", 0)),
		},
		resource.TestStep{Config: two, PlanOnly: true},
	)
}

// Other values need an installation whatever became of the lost one.
func TestAnotherChangeIsInstalledAfterALostReinstallation(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	firstReinstallLost.before(t, fake)
	installs(t, fake, 2,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: lostNow},
		resource.TestStep{
			Config: instanceConfig(fake, `user_data = "three"`),
			Check: func(*terraform.State) error {
				return sameJSON("reinstallInstance", fake.InstanceRequest(theServer, "reinstallInstance"),
					`{"imageId":"afecbb85-e2fc-46f0-9684-b46b1faf00bb","defaultUser":"admin","userData":"three"}`)
			},
		},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "three"`), PlanOnly: true},
	)
}

// With two answers lost, the server can have the values of either.
func TestGoingBackToTheFirstOfTwoLostReinstallationsIsRefused(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideReinstallations()
	lost := firstReinstallLost
	lost.times = 2
	lost.before(t, fake)
	installs(t, fake, 2,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: lostNow},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "three"`), ExpectError: lostNow},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), ExpectError: refused},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "three"`), ExpectError: refused},
	)
}

func TestTheRecordOfALostReinstallationHoldsNoUserData(t *testing.T) {
	record := func(keys ...attr.Value) string {
		l := lostReinstall{RequestID: "a"}
		l.Values = l.valuesOf(instanceResourceModel{
			instanceFields: instanceFields{SSHKeys: types.SetValueMust(types.Int64Type, keys)},
			UserData:       types.StringValue("secret-text"),
		})
		raw, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	one := record(types.Int64Value(11), types.Int64Value(12))
	if strings.Contains(one, "secret-text") {
		t.Errorf("the record is %s", one)
	}
	if other := record(types.Int64Value(12), types.Int64Value(11)); one != other {
		t.Errorf("the record depends on the order of the keys: %s, %s", one, other)
	}
}

// shortInstallation lets a server install as briefly as was once seen at Contabo,
// 30 seconds, and leave no other trace: the image stays the same and the audit log
// says nothing. Everything runs 50 times as fast as in real use.
func shortInstallation(t *testing.T, fake *fakeapi.Server) time.Duration {
	const faster = 50
	before := pollEvery
	pollEvery = lookEvery / faster
	t.Cleanup(func() { pollEvery = before })
	fake.ShowReinstallationsFor(30 * time.Second / faster)
	return 30 * time.Second / faster
}

func recordsUserData(t *testing.T, fake *fakeapi.Server) {
	t.Helper()
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), Check: resource.TestCheckResourceAttr(web, "user_data", "two")},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`), PlanOnly: true},
	)
}

func TestAShortInstallationIsSeenAfterALostAnswer(t *testing.T) {
	fake := fakeapi.New(t)
	shortInstallation(t, fake)
	firstReinstallLost.before(t, fake)
	recordsUserData(t, fake)
}

// A gateway can give up only after the installation is over.
func TestAShortInstallationIsSeenBeforeTheAnswerIsLost(t *testing.T) {
	fake := fakeapi.New(t)
	lost := firstReinstallLost
	lost.status, lost.late = http.StatusGatewayTimeout, 2*shortInstallation(t, fake)
	lost.before(t, fake)
	recordsUserData(t, fake)
}

// What lost the answer can also spoil the first looks at the server.
func TestAShortInstallationIsSeenAlthoughTheFirstLooksFail(t *testing.T) {
	fake := fakeapi.New(t)
	shortInstallation(t, fake)
	firstReinstallLost.before(t, fake)
	// Not a gateway error, which the client would repeat after real seconds.
	failing := lostAnswers{method: http.MethodGet, path: aServer, status: http.StatusForbidden, times: 2,
		when: func() bool { return fake.Calls()["reinstallInstance"] > 0 }}
	failing.before(t, fake)
	recordsUserData(t, fake)
}

func TestTheOldImageCountsAfterAQuarterOfAnHour(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddInstance("web")
	client, err := contabo.New(contabo.Options{
		BaseURL: fake.URL, TokenURL: fake.TokenURL,
		Credentials: contabo.Credentials{
			ClientID: fakeapi.ClientID, ClientSecret: fakeapi.ClientSecret, Username: fakeapi.APIUser, Password: fakeapi.APIPassword,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := instanceResource{resourceClient{client}}
	for age, want := range map[time.Duration]verdict{14 * time.Minute: cannotTell, 16 * time.Minute: notCarriedOut} {
		sent := time.Now().Add(-age)
		got, _, why := r.lookUp(t.Context(), id, lostReinstall{
			RequestID: "11111111-1111-4111-8111-111111111111", SentAt: sent, ImageBefore: *fake.Instance(id).ImageId, Image: "image-2",
		})
		if got != want {
			t.Errorf("after %s: verdict %d (%s), want %d", age, got, why, want)
		}
		if again := sent.Add(15 * time.Minute).UTC().Format(time.RFC3339); want == cannotTell && !strings.Contains(why, again) {
			t.Errorf("after %s the reader is told %q, want the time %s", age, why, again)
		}
	}
}

func reinstalling(at time.Time) (map[string]any, map[string]any) {
	return map[string]any{"instanceId": theServer, "timestamp": at.UTC().Format("2006-01-02T15:04:05.000Z")},
		map[string]any{"prev": map[string]any{"status": nil}, "new": map[string]any{"status": "reinstalling"}}
}

// Otherwise the old image and the time passed would be enough to send the call again.
func TestAnInstallationBySomebodyElseIsNotErased(t *testing.T) {
	fake := fakeapi.New(t)
	countOldImageAtOnce(t)
	lost := firstReinstallLost
	lost.undelivered = true
	lost.before(t, fake)
	two := instanceConfig(fake, `image_id = "image-2"`)
	installs(t, fake, 0,
		resource.TestStep{Config: instanceConfig(fake, `image_id = "image-1"`)},
		resource.TestStep{Config: two, ExpectError: lostNow},
		resource.TestStep{
			PreConfig: func() {
				about, changes := reinstalling(time.Now())
				fake.AddAudit("/v1/compute/instances/audits", "UPDATED", about, changes)
			},
			Config: two, ExpectError: regexp.MustCompile(`(?s)an\s+installation\s+of\s+this\s+server\s+began\s+on.*under\s+another\s+request\s+id`),
		},
	)
}

func TestOnlyAnInstallationAfterTheLostCallCounts(t *testing.T) {
	fake := fakeapi.New(t)
	countOldImageAtOnce(t)
	lost := firstReinstallLost
	lost.undelivered = true
	lost.before(t, fake)
	two := instanceConfig(fake, `image_id = "image-2"`)
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, `image_id = "image-1"`)},
		resource.TestStep{Config: two, ExpectError: lostNow},
		resource.TestStep{
			PreConfig: func() {
				about, changes := reinstalling(time.Now().Add(-10 * time.Minute))
				fake.AddAudit("/v1/compute/instances/audits", "UPDATED", about, changes)
				// The order of the server.
				fake.AddAudit("/v1/compute/instances/audits", "CREATED",
					map[string]any{"instanceId": theServer, "timestamp": time.Now().UTC().Format(time.RFC3339)},
					map[string]any{"prev": map[string]any{}, "new": map[string]any{"instanceId": theServer}})
				// Contabo's own changes to a server, and an entry without any.
				fake.AddAudit("/v1/compute/instances/audits", "UPDATED", map[string]any{"instanceId": theServer, "traceId": nil},
					map[string]any{"prev": map[string]any{"ramMb": 1}, "new": map[string]any{"ramMb": 2}})
				fake.AddAudit("/v1/compute/instances/audits", "UPDATED", map[string]any{"instanceId": theServer, "timestamp": time.Now().UTC().Format(time.RFC3339)}, nil)
			},
			Config: two,
		},
	)
}

func TestTheStandInLogsAnInstallationAsContaboDoes(t *testing.T) {
	fake := fakeapi.New(t)
	const log = "data.contabo_instance_audits.log"
	installs(t, fake, 1,
		resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
		resource.TestStep{Config: instanceConfig(fake, `user_data = "two"`)},
		resource.TestStep{
			Config: instanceConfig(fake, `user_data = "two"`) + "data \"contabo_instance_audits\" \"log\" { instance_id = " + web + ".id }\n",
			Check: func(s *terraform.State) error {
				// The log of the server can have entries of other calls as well.
				entries, call := s.RootModule().Resources[log].Primary.Attributes, fake.InstanceRequestID(theServer, "reinstallInstance")
				var statuses []string
				for i := 0; entries[fmt.Sprintf("entries.%d.request_id", i)] != ""; i++ {
					if entries[fmt.Sprintf("entries.%d.request_id", i)] != call {
						continue
					}
					var changes struct{ New struct{ Status string } }
					if err := json.Unmarshal([]byte(entries[fmt.Sprintf("entries.%d.changes", i)]), &changes); err != nil {
						return err
					}
					statuses = append(statuses, changes.New.Status)
				}
				if want := []string{"reinstalling", "transferring", "installing", "running"}; !slices.Equal(statuses, want) {
					return fmt.Errorf("the log has the statuses %q for the installation, want %q", statuses, want)
				}
				return nil
			},
		},
	)
}
