package contabo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/ezintz/terraform-provider-contabo/api"
)

// contaboDouble stands in for both of Contabo's servers: the login server
// under /token and the API under everything else.
type contaboDouble struct {
	*httptest.Server
	logins    atomic.Int32
	lifetime  int // seconds a token is valid for
	loginFail func(w http.ResponseWriter) bool

	mu    sync.Mutex
	calls []recorded
	api   http.HandlerFunc
}

type recorded struct {
	method, path, requestID, traceID, authorization, body string
}

func newDouble(t *testing.T, api http.HandlerFunc) *contaboDouble {
	t.Helper()
	d := &contaboDouble{lifetime: 300, api: api}
	d.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			n := d.logins.Add(1)
			if d.loginFail != nil && d.loginFail(w) {
				return
			}
			_ = r.ParseForm()
			if r.PostForm.Get("grant_type") != "password" || r.PostForm.Get("password") != "api-password" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":"invalid_grant","error_description":"Invalid user credentials"}`)
				return
			}
			fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":%d}`, n, d.lifetime)
			return
		}
		body, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		d.calls = append(d.calls, recorded{r.Method, r.URL.Path, r.Header.Get("x-request-id"), r.Header.Get("x-trace-id"), r.Header.Get("Authorization"), string(body)})
		d.mu.Unlock()
		d.api(w, r)
	}))
	t.Cleanup(d.Close)
	return d
}

func (d *contaboDouble) client(t *testing.T, waits *[]time.Duration) *ClientWithResponses {
	t.Helper()
	c, err := New(Options{
		Credentials: Credentials{ClientID: "id", ClientSecret: "client-secret", Username: "user@example.com", Password: "api-password"},
		BaseURL:     d.URL,
		TokenURL:    d.URL + "/token",
		Wait: func(_ context.Context, pause time.Duration) error {
			if waits != nil {
				*waits = append(*waits, pause)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const oneTag = `{"data":[{"name":"web","color":"#0A78C3","tenantId":"DE","customerId":"1","tagId":7,"description":""}],"_links":{"self":"/v1/tags/7"}}`

// failThen answers the first `failures` calls with status and the rest with
// oneTag.
func failThen(failures int32, status int, header http.Header) http.HandlerFunc {
	var seen atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		if seen.Add(1) <= failures {
			for k, v := range header {
				w.Header()[k] = v
			}
			w.WriteHeader(status)
			fmt.Fprint(w, `{"statusCode":`+fmt.Sprint(status)+`,"message":"not now"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		fmt.Fprint(w, oneTag)
	}
}

func TestLogsInOnceAndSendsWhatContaboDemands(t *testing.T) {
	d := newDouble(t, failThen(0, 0, nil))
	c := d.client(t, nil)

	for range 3 {
		reply, err := c.RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
		if err != nil {
			t.Fatal(err)
		}
		if reply.JSON200 == nil || reply.JSON200.Data[0].Name != "web" {
			t.Fatalf("tag not decoded: %s", reply.Body)
		}
	}

	if got := d.logins.Load(); got != 1 {
		t.Errorf("logged in %d times for three calls, want once", got)
	}
	ids := map[string]bool{}
	for _, call := range d.calls {
		if call.authorization != "Bearer token-1" {
			t.Errorf("Authorization = %q", call.authorization)
		}
		if len(call.requestID) != 36 {
			t.Errorf("x-request-id = %q, want a UUID", call.requestID)
		}
		ids[call.requestID] = true
		if len(call.traceID) != 36 || call.traceID != d.calls[0].traceID {
			t.Errorf("x-trace-id = %q, want the one UUID of this client, %q", call.traceID, d.calls[0].traceID)
		}
	}
	if len(ids) != 3 {
		t.Errorf("%d distinct request ids for three calls, want one each", len(ids))
	}
}

func TestLogsInAgainWhenTheTokenIsAboutToExpire(t *testing.T) {
	d := newDouble(t, failThen(0, 0, nil))
	d.lifetime = int(tokenMargin.Seconds()) // already inside the margin when it arrives
	c := d.client(t, nil)

	for range 2 {
		if _, err := c.RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := d.logins.Load(); got != 2 {
		t.Errorf("logged in %d times, want once per call", got)
	}
}

func TestLogsInAgainWhenContaboRejectsTheToken(t *testing.T) {
	d := newDouble(t, failThen(1, http.StatusUnauthorized, nil))
	var waits []time.Duration
	c := d.client(t, &waits)

	if _, err := c.RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err != nil {
		t.Fatal(err)
	}
	if d.logins.Load() != 2 || d.calls[1].authorization != "Bearer token-2" {
		t.Errorf("second try used %q after %d logins, want a new token", d.calls[1].authorization, d.logins.Load())
	}
	if len(waits) != 0 {
		t.Errorf("waited %v before the second try, want none", waits)
	}
}

func TestGivesUpWhenTheNewTokenIsRejectedToo(t *testing.T) {
	d := newDouble(t, failThen(99, http.StatusUnauthorized, nil))
	c := d.client(t, nil)

	_, err := c.RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("err = %v, want the 401", err)
	}
	if len(d.calls) != 2 {
		t.Errorf("%d tries, want 2", len(d.calls))
	}
}

func TestRepeatsACreateOnlyWhenContaboDidNotActOnIt(t *testing.T) {
	create := func(c *ClientWithResponses) error {
		_, err := c.CreateTagWithResponse(context.Background(), &CreateTagParams{}, CreateTagRequest{Name: "web", Color: "#0A78C3"})
		return err
	}

	t.Run("429 is repeated after the pause Contabo asks for", func(t *testing.T) {
		d := newDouble(t, failThen(2, http.StatusTooManyRequests, http.Header{"Retry-After": {"3"}}))
		var waits []time.Duration
		if err := create(d.client(t, &waits)); err != nil {
			t.Fatal(err)
		}
		if len(d.calls) != 3 {
			t.Fatalf("%d tries, want 3", len(d.calls))
		}
		if len(waits) != 2 || waits[0] != 3*time.Second {
			t.Errorf("waits = %v, want two of 3s", waits)
		}
		for _, call := range d.calls {
			if !strings.Contains(call.body, `"name":"web"`) {
				t.Errorf("body of a repeated try = %q, want the full request", call.body)
			}
			if call.requestID != d.calls[0].requestID {
				t.Error("request id changed between tries of one call")
			}
		}
	})

	t.Run("502 is not, because the order may have gone through", func(t *testing.T) {
		d := newDouble(t, failThen(1, http.StatusBadGateway, nil))
		err := create(d.client(t, nil))
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadGateway {
			t.Fatalf("err = %v, want the 502", err)
		}
		if len(d.calls) != 1 {
			t.Errorf("%d tries, want 1", len(d.calls))
		}
	})
}

func TestRepeatsAReadOnGatewayErrorsUntilTheLimit(t *testing.T) {
	d := newDouble(t, failThen(99, http.StatusServiceUnavailable, nil))
	var waits []time.Duration
	c := d.client(t, &waits)

	_, err := c.RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
	if err == nil {
		t.Fatal("no error after every try failed")
	}
	if len(d.calls) != defaultAttempts || len(waits) != defaultAttempts-1 {
		t.Errorf("%d tries with %d waits, want %d and %d", len(d.calls), len(waits), defaultAttempts, defaultAttempts-1)
	}
	for i := 1; i < len(waits); i++ {
		if waits[i] <= waits[i-1]/2 {
			t.Errorf("waits = %v, want them to grow", waits)
		}
	}
}

func TestRepeatsOnlyReadsAfterAnInternalError(t *testing.T) {
	ctx := context.Background()
	for method, call := range map[string]func(c *ClientWithResponses) error{
		http.MethodGet: func(c *ClientWithResponses) error {
			_, err := c.RetrieveTagWithResponse(ctx, 7, &RetrieveTagParams{})
			return err
		},
		http.MethodPost: func(c *ClientWithResponses) error {
			_, err := c.CreateTagWithResponse(ctx, &CreateTagParams{}, CreateTagRequest{Name: "web", Color: "#0A78C3"})
			return err
		},
		http.MethodPatch: func(c *ClientWithResponses) error {
			_, err := c.UpdateTagWithResponse(ctx, 7, &UpdateTagParams{}, UpdateTagRequest{})
			return err
		},
		http.MethodPut: func(c *ClientWithResponses) error {
			_, err := c.ReinstallInstanceWithResponse(ctx, 7, &ReinstallInstanceParams{}, ReinstallInstanceRequest{})
			return err
		},
		http.MethodDelete: func(c *ClientWithResponses) error {
			_, err := c.DeleteTagWithResponse(ctx, 7, &DeleteTagParams{})
			return err
		},
	} {
		t.Run(method, func(t *testing.T) {
			d := newDouble(t, failThen(2, http.StatusInternalServerError, nil))
			var waits []time.Duration
			err := call(d.client(t, &waits))
			for _, sent := range d.calls {
				if sent.method != method {
					t.Fatalf("sent %s, want %s", sent.method, method)
				}
			}
			if method == http.MethodGet {
				if err != nil || len(d.calls) != 3 || len(waits) != 2 {
					t.Errorf("%d tries, waits %v, err %v; want the third try to succeed after two waits", len(d.calls), waits, err)
				}
				return
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError || len(d.calls) != 1 {
				t.Errorf("%d tries, err %v; want one try and the 500", len(d.calls), err)
			}
		})
	}
}

// These do more when they run twice, whatever their method promises.
func TestSendsACommandOnlyOnce(t *testing.T) {
	ctx := context.Background()
	for name, command := range map[string]func(c *ClientWithResponses) error{
		"reinstallation": func(c *ClientWithResponses) error {
			_, err := c.ReinstallInstanceWithResponse(ctx, 7, &ReinstallInstanceParams{}, ReinstallInstanceRequest{})
			return err
		},
		"new client secret": func(c *ClientWithResponses) error {
			_, err := c.GenerateClientSecretWithResponse(ctx, &GenerateClientSecretParams{})
			return err
		},
		"revoked transfer": func(c *ClientWithResponses) error {
			_, err := c.RevokeDomainTransferOutWithResponse(ctx, "example.com", &RevokeDomainTransferOutParams{})
			return err
		},
	} {
		t.Run(name+" after a gateway error", func(t *testing.T) {
			for _, status := range []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
				d := newDouble(t, failThen(99, status, nil))
				err := command(d.client(t, nil))
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.StatusCode != status || len(d.calls) != 1 {
					t.Errorf("status %d: %d tries, err %v; want one try and the error", status, len(d.calls), err)
				}
			}
		})

		t.Run(name+" after a connection that broke", func(t *testing.T) {
			d := newDouble(t, func(w http.ResponseWriter, _ *http.Request) {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
			})
			err := command(d.client(t, nil))
			// No answer came back, so nothing but the lock orders this read after
			// the stand-in's write.
			d.mu.Lock()
			tries := len(d.calls)
			d.mu.Unlock()
			if err == nil || tries != 1 {
				t.Errorf("%d tries, err %v; want one try and an error", tries, err)
			}
		})

		t.Run(name+" again when Contabo did not act on it", func(t *testing.T) {
			d := newDouble(t, failThen(99, http.StatusTooManyRequests, nil))
			if err := command(d.client(t, nil)); err == nil || len(d.calls) != defaultAttempts {
				t.Errorf("%d tries, err %v; want %d tries", len(d.calls), err, defaultAttempts)
			}
		})
	}
}

// Every PUT and DELETE of Contabo's description, so that one it adds is looked at
// before it is repeated. A new PUT is not repeated until somebody allows it.
func TestRepeatsAPutOrDeleteOnlyWhenItSetsOrRemovesOneThing(t *testing.T) {
	want := map[string]bool{
		"updatePtrRecord": true, "updateRole": true, "putFirewall": true, "updateHandle": true, "setDnsSecKeys": true,
		"reinstallInstance": false, "generateClientSecret": false,

		"deleteTag": true, "deleteAssignment": true, "deletePtrRecord": true, "deleteDnsZone": true, "deleteDnsZoneRecord": true,
		"bulkDeleteDnsZoneRecords": true, "unassignIp": true, "deleteSecret": true, "deletePrivateNetwork": true,
		"unassignInstancePrivateNetwork": true, "deleteUser": true, "deleteRole": true, "deleteFirewall": true,
		"unassignInstanceFirewall": true, "deleteImage": true, "deleteSnapshot": true, "removeHandle": true, "removeDnsSecKeys": true,
		"revokeDomainTransferOut": false,
	}
	var description struct {
		Paths map[string]map[string]yaml.Node
	}
	if err := yaml.Unmarshal(api.Description, &description); err != nil {
		t.Fatal(err)
	}
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	for path, operations := range description.Paths {
		for method, node := range operations {
			if method != "put" && method != "delete" {
				continue
			}
			var operation struct {
				ID string `yaml:"operationId"`
			}
			if err := node.Decode(&operation); err != nil {
				t.Fatal(err)
			}
			for _, base := range []string{"", "/a/proxy"} {
				req := httptest.NewRequest(strings.ToUpper(method), base+parameter.ReplaceAllString(path, "7"), nil)
				repeated, listed := want[operation.ID]
				if got := repeatable(req); !listed || got != repeated {
					t.Errorf("%s (%s %s): repeated = %v, want %v; in the list of this test: %v", operation.ID, method, req.URL.Path, got, repeated, listed)
				}
			}
		}
	}
	if repeatable(httptest.NewRequest(http.MethodPut, "/v1/something/new", nil)) {
		t.Error("a PUT nobody has looked at is repeated")
	}
}

func TestDoesNotRepeatWhatWillNeverSucceed(t *testing.T) {
	for _, status := range []int{400, 403, 404, 409, 501} {
		d := newDouble(t, failThen(99, status, nil))
		_, err := d.client(t, nil).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
		if err == nil || len(d.calls) != 1 {
			t.Errorf("status %d: %d tries, err %v; want one try and an error", status, len(d.calls), err)
		}
		if got, want := IsNotFound(err), status == 404; got != want {
			t.Errorf("status %d: IsNotFound = %v", status, got)
		}
	}
}

func TestErrorSaysWhatContaboSaid(t *testing.T) {
	for body, want := range map[string]string{
		`{"statusCode":400,"message":"name must be unique"}`:                       "name must be unique",
		`{"statusCode":400,"message":["port must be a number","cidr is invalid"]}`: "port must be a number; cidr is invalid",
		`{"errors":["invalid_order_id"]}`:                                          "invalid_order_id",
		`{"statusCode":409,"message":"refused","code":"REGISTRY_BUSY"}`:            "refused; code REGISTRY_BUSY",
		`<html>Bad Gateway</html>`:                                                 "<html>Bad Gateway</html>",
	} {
		d := newDouble(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, body)
		})
		_, err := d.client(t, nil).CreateTagWithResponse(context.Background(), &CreateTagParams{}, CreateTagRequest{})
		if err == nil {
			t.Fatalf("%s: no error", body)
		}
		text := err.Error()
		for _, part := range []string{"POST /v1/tags", "400 Bad Request", want, "request id " + d.calls[0].requestID} {
			if !strings.Contains(text, part) {
				t.Errorf("error %q lacks %q", text, part)
			}
		}
	}
}

func TestLoginFailureExplainsItselfWithoutTheSecrets(t *testing.T) {
	d := newDouble(t, failThen(0, 0, nil))
	c, err := New(Options{
		Credentials: Credentials{ClientID: "id", ClientSecret: "client-secret", Username: "user@example.com", Password: "panel-password"},
		BaseURL:     d.URL,
		TokenURL:    d.URL + "/token",
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = c.RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
	if err == nil {
		t.Fatal("no error for a wrong password")
	}
	text := err.Error()
	if !strings.Contains(text, "Invalid user credentials") || !strings.Contains(text, "not the panel password") {
		t.Errorf("error does not explain the cause: %s", text)
	}
	for _, secret := range []string{"panel-password", "client-secret"} {
		if strings.Contains(text, secret) {
			t.Errorf("error quotes a secret: %s", text)
		}
	}
	if d.logins.Load() != 1 || len(d.calls) != 0 {
		t.Errorf("%d logins and %d API calls, want one login and no call", d.logins.Load(), len(d.calls))
	}
}

func TestLoginIsRepeatedWhileTheLoginServerIsDown(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			d := newDouble(t, failThen(0, 0, nil))
			d.loginFail = func(w http.ResponseWriter) bool {
				if d.logins.Load() > 2 {
					return false
				}
				w.WriteHeader(status)
				return true
			}
			if _, err := d.client(t, nil).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err != nil {
				t.Fatal(err)
			}
			if n := d.logins.Load(); n != 3 {
				t.Errorf("%d logins, want 3", n)
			}
		})
	}
}

func TestWaitsAsLongAsContaboAsks(t *testing.T) {
	const day = "Thu, 24 Dec 2026 "
	for name, test := range map[string]struct {
		header http.Header
		want   time.Duration
	}{
		"seconds":                    {http.Header{"Retry-After": {"120"}}, 2 * time.Minute},
		"the longest accepted":       {http.Header{"Retry-After": {"300"}}, 5 * time.Minute},
		"a date, by Contabo's clock": {http.Header{"Retry-After": {day + "10:01:30 GMT"}, "Date": {day + "10:00:00 GMT"}}, 90 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDouble(t, failThen(1, http.StatusTooManyRequests, test.header))
			var waits []time.Duration
			if _, err := d.client(t, &waits).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err != nil {
				t.Fatal(err)
			}
			if len(waits) != 1 || waits[0] != test.want {
				t.Errorf("waits = %v, want one of %s", waits, test.want)
			}
		})
	}
}

func TestFallsBackToItsOwnPauseWhenRetryAfterSaysNothingUseful(t *testing.T) {
	for name, header := range map[string]http.Header{
		"not a time":                  {"Retry-After": {"soon"}},
		"negative":                    {"Retry-After": {"-5"}},
		"a long number with a letter": {"Retry-After": {"99999999999999999999999999X"}},
		"a past date":                 {"Retry-After": {"Thu, 24 Dec 2026 09:00:00 GMT"}, "Date": {"Thu, 24 Dec 2026 10:00:00 GMT"}},
		"not there":                   {},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDouble(t, failThen(1, http.StatusTooManyRequests, header))
			var waits []time.Duration
			if _, err := d.client(t, &waits).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err != nil {
				t.Fatal(err)
			}
			if len(waits) != 1 || waits[0] < firstDelay*3/4 || waits[0] > firstDelay {
				t.Errorf("waits = %v, want the first pause of the client's own", waits)
			}
		})
	}
}

func TestGivesUpAtOnceWhenContaboAsksForTooLongAWait(t *testing.T) {
	for name, header := range map[string]http.Header{
		"seconds":                {"Retry-After": {"3600"}},
		"a date":                 {"Retry-After": {"Thu, 24 Dec 2026 11:00:00 GMT"}, "Date": {"Thu, 24 Dec 2026 10:00:00 GMT"}},
		"more than fits a clock": {"Retry-After": {"99999999999999999999"}},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDouble(t, failThen(99, http.StatusTooManyRequests, header))
			var waits []time.Duration
			_, err := d.client(t, &waits).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests {
				t.Fatalf("err = %v, want the 429", err)
			}
			if len(waits) != 0 || len(d.calls) != 1 {
				t.Errorf("%d tries with waits %v, want one try and no wait", len(d.calls), waits)
			}
			if !strings.Contains(err.Error(), "longer than the 5m0s") {
				t.Errorf("error does not say that the wait is too long: %v", err)
			}
		})
	}
}

func TestLoginHonoursRetryAfterToo(t *testing.T) {
	d := newDouble(t, failThen(0, 0, nil))
	wait := "120"
	d.loginFail = func(w http.ResponseWriter) bool {
		if d.logins.Load() > 1 && wait == "120" {
			return false
		}
		w.Header().Set("Retry-After", wait)
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	var waits []time.Duration
	if _, err := d.client(t, &waits).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err != nil {
		t.Fatal(err)
	}
	if len(waits) != 1 || waits[0] != 2*time.Minute {
		t.Errorf("waits = %v, want one of 2m", waits)
	}

	wait, waits = "3600", nil
	_, err := d.client(t, &waits).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
	if err == nil || !strings.Contains(err.Error(), "longer than the 5m0s") || len(waits) != 0 {
		t.Errorf("err = %v after waits %v, want an immediate error about the hour", err, waits)
	}
}

// The status and the headers of an answer count also when its body breaks off.
func TestLoginHonoursRetryAfterOfABrokenAnswer(t *testing.T) {
	for asked, want := range map[string]int32{"120": 2, "3600": 1} {
		t.Run(asked, func(t *testing.T) {
			d := newDouble(t, failThen(0, 0, nil))
			d.loginFail = func(w http.ResponseWriter) bool {
				if d.logins.Load() > 1 {
					return false
				}
				w.Header().Set("Retry-After", asked)
				w.Header().Set("Content-Length", "100")
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"error":`)
				return true
			}
			var waits []time.Duration
			_, err := d.client(t, &waits).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{})
			if n := d.logins.Load(); n != want {
				t.Errorf("%d logins with waits %v, want %d", n, waits, want)
			}
			if want == 2 && (err != nil || len(waits) != 1 || waits[0] != 2*time.Minute) {
				t.Errorf("err = %v, waits = %v, want one of 2m", err, waits)
			}
			if want == 1 && (err == nil || !strings.Contains(err.Error(), "longer than the 5m0s")) {
				t.Errorf("err = %v, want an immediate error about the hour", err)
			}
		})
	}
}

// refuseLogins answers every login but those after the first n with a wait.
func (d *contaboDouble) refuseLogins(n int32, retryAfter string) {
	d.loginFail = func(w http.ResponseWriter) bool {
		if d.logins.Load() > n {
			return false
		}
		w.Header().Set("Retry-After", retryAfter)
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
}

func TestNobodyLogsInWhileContaboWantsToBeLeftAlone(t *testing.T) {
	read := func(ctx context.Context, c *ClientWithResponses) error {
		_, err := c.RetrieveTagWithResponse(ctx, 7, &RetrieveTagParams{})
		return err
	}
	const moment = 50 * time.Millisecond

	t.Run("longer than a call may wait", func(t *testing.T) {
		d := newDouble(t, failThen(0, 0, nil))
		d.refuseLogins(1, "3600")
		c := d.clientThatReallyWaits(t)
		results := make(chan error)
		for range 5 {
			go func() { results <- read(context.Background(), c) }()
		}
		for range 5 {
			if err := <-results; err == nil || !strings.Contains(err.Error(), "longer than the 5m0s") {
				t.Errorf("err = %v, want the error about the hour", err)
			}
		}
		if n := d.logins.Load(); n != 1 {
			t.Errorf("%d logins, want one", n)
		}
	})

	t.Run("after the call that was told so is cancelled", func(t *testing.T) {
		d := newDouble(t, failThen(0, 0, nil))
		d.refuseLogins(1, "120")
		c := d.clientThatReallyWaits(t)
		for range 2 {
			ctx, cancel := context.WithTimeout(context.Background(), moment)
			if err := read(ctx, c); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("err = %v, want the call's own deadline", err)
			}
			cancel()
		}
		if n := d.logins.Load(); n != 1 {
			t.Errorf("%d logins, want one", n)
		}
	})

	t.Run("until the wait is over", func(t *testing.T) {
		d := newDouble(t, failThen(0, 0, nil))
		d.refuseLogins(1, "1")
		c := d.clientThatReallyWaits(t)
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), moment)
		defer cancel()
		if err := read(ctx, c); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the call's own deadline", err)
		}
		if err := read(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(started); waited < 900*time.Millisecond {
			t.Errorf("logged in again after %s, want a second", waited)
		}
	})
}

func TestDoesNotUseATokenThatIsNoLongerValid(t *testing.T) {
	for name, answer := range map[string]func(w http.ResponseWriter){
		"no lifetime": func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"access_token":"expired","expires_in":0}`)
		},
		"over before the answer was": func(w http.ResponseWriter) {
			fmt.Fprint(w, `{"access_token":"expired",`)
			_ = http.NewResponseController(w).Flush()
			time.Sleep(1100 * time.Millisecond)
			fmt.Fprint(w, `"expires_in":1}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDouble(t, failThen(0, 0, nil))
			d.loginFail = func(w http.ResponseWriter) bool {
				if d.logins.Load() > 1 {
					return false
				}
				answer(w)
				return true
			}
			if _, err := d.client(t, nil).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err != nil {
				t.Fatal(err)
			}
			if got := d.calls[0].authorization; got != "Bearer token-2" {
				t.Errorf("the first call was sent with %q, want the token of a second login", got)
			}
		})
	}
}

// clientThatReallyWaits has no Wait of its own, so its pauses take their time.
func (d *contaboDouble) clientThatReallyWaits(t *testing.T) *ClientWithResponses {
	t.Helper()
	c, err := New(Options{
		Credentials: Credentials{ClientID: "id", ClientSecret: "client-secret", Username: "user@example.com", Password: "api-password"},
		BaseURL:     d.URL,
		TokenURL:    d.URL + "/token",
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStopsWaitingWhenTheRunIsCancelled(t *testing.T) {
	d := newDouble(t, failThen(99, http.StatusTooManyRequests, http.Header{"Retry-After": {"300"}}))
	c := d.clientThatReallyWaits(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	started := time.Now()
	_, err := c.RetrieveTagWithResponse(ctx, 7, &RetrieveTagParams{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the deadline", err)
	}
	if time.Since(started) > 5*time.Second {
		t.Error("kept waiting for the 5 minutes Contabo asked for after the run was cancelled")
	}
}

// Calls that run side by side share one login. One of them being told to wait
// must not take away the others' own deadlines.
func TestACallStopsWaitingForTheLoginOfAnother(t *testing.T) {
	d := newDouble(t, failThen(0, 0, nil))
	refused := make(chan struct{}, 1)
	d.loginFail = func(w http.ResponseWriter) bool {
		w.Header().Set("Retry-After", "300")
		w.WriteHeader(http.StatusTooManyRequests)
		select {
		case refused <- struct{}{}:
		default:
		}
		return true
	}
	c := d.clientThatReallyWaits(t)

	patient, stop := context.WithCancel(context.Background())
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = c.RetrieveTagWithResponse(patient, 7, &RetrieveTagParams{})
	}()
	defer func() { stop(); <-first }()
	<-refused

	hurried, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	second := make(chan error, 1)
	go func() {
		_, err := c.RetrieveTagWithResponse(hurried, 7, &RetrieveTagParams{})
		second <- err
	}()
	select {
	case err := <-second:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the deadline", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("a call past its deadline still waits for the login another call is making")
		stop()
		<-second
	}
}

func TestNewNamesTheMissingCredentials(t *testing.T) {
	_, err := New(Options{Credentials: Credentials{ClientID: "id", Username: "user@example.com"}})
	if err == nil || !strings.Contains(err.Error(), "client secret, API password") {
		t.Errorf("err = %v, want both missing values named", err)
	}
}

func TestAllWalksEveryPage(t *testing.T) {
	var asked []int64
	got, err := All(func(page, size *int64) ([]int, PaginationMeta, error) {
		asked = append(asked, *page)
		if *size != PageSize {
			t.Errorf("size = %d", *size)
		}
		return []int{int(*page) * 10, int(*page)*10 + 1}, PaginationMeta{TotalPages: 3}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[10 11 20 21 30 31]" || fmt.Sprint(asked) != "[1 2 3]" {
		t.Errorf("got %v from pages %v", got, asked)
	}

	empty, err := All(func(_, _ *int64) ([]int, PaginationMeta, error) {
		return nil, PaginationMeta{TotalPages: 0}, nil
	})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("empty list = %v, %v; want an empty, non-nil slice", empty, err)
	}

	_, err = All(func(page, _ *int64) ([]int, PaginationMeta, error) {
		if *page == 2 {
			return nil, PaginationMeta{}, errors.New("boom")
		}
		return []int{1}, PaginationMeta{TotalPages: 5}, nil
	})
	if err == nil {
		t.Error("error on the second page was swallowed")
	}
}

func TestReadCntbFile(t *testing.T) {
	dir := t.TempDir()

	missing, err := ReadCntbFile(filepath.Join(dir, "absent.yaml"))
	if err != nil || len(missing.Credentials.Missing()) != 4 {
		t.Errorf("missing file = %+v, %v; want empty and no error", missing, err)
	}

	path := filepath.Join(dir, "cntb.yaml")
	content := "api: https://api.example.com\noauth2-tokenurl: https://auth.example.com/token\n" +
		"oauth2-clientid: DE-1\noauth2-client-secret: s3cret\noauth2-user: user@example.com\noauth2-password: 'p:w'\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCntbFile(path)
	want := CntbFile{
		Credentials: Credentials{ClientID: "DE-1", ClientSecret: "s3cret", Username: "user@example.com", Password: "p:w"},
		TokenURL:    "https://auth.example.com/token",
		BaseURL:     "https://api.example.com",
	}
	if err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}

	if err := os.WriteFile(path, []byte("oauth2-password: [s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = ReadCntbFile(path)
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("err = %v, want an error that does not quote the file", err)
	}
}
