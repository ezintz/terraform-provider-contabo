package provider

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// lostAnswers says what a gateway before the stand-in does to some calls.
type lostAnswers struct {
	method string
	path   *regexp.Regexp
	// status is what the caller gets whatever came back; 0 breaks the
	// connection instead.
	status int
	// undelivered keeps the call from reaching the stand-in.
	undelivered bool
	// times is how many calls this happens to; 0 means all.
	times int32
	// late holds the answer back for this long.
	late time.Duration
	// when limits this to calls for which it is true, unless nil.
	when func() bool
}

// lastLostRequestID is the x-request-id of the last call whose answer was lost.
var lastLostRequestID atomic.Pointer[string]

func (l lostAnswers) before(t *testing.T, fake *fakeapi.Server) {
	t.Helper()
	target, err := url.Parse(fake.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	var seen atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != l.method || !l.path.MatchString(r.URL.Path) || (l.when != nil && !l.when()) || (seen.Add(1) > l.times && l.times > 0) {
			proxy.ServeHTTP(w, r)
			return
		}
		id := r.Header.Get("x-request-id")
		lastLostRequestID.Store(&id)
		if !l.undelivered {
			proxy.ServeHTTP(httptest.NewRecorder(), r)
		}
		time.Sleep(l.late)
		if l.status == 0 {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(l.status)
	}))
	t.Cleanup(gateway.Close)
	fake.URL = gateway.URL
}

func TestAClientSecretWhoseAnswerIsLostIsReplacedOnce(t *testing.T) {
	fake := fakeapi.New(t)
	lostAnswers{method: http.MethodPut, path: regexp.MustCompile(`^/v1/users/client/secret$`), status: http.StatusBadGateway}.before(t, fake)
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
