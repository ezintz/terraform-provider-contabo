// Package contabo is the client for Contabo's HTTP API. api.gen.go holds one
// method per operation, generated from api/contabo-v1.yaml; the rest of the
// package is what the description cannot express: how to log in, when a failed
// call may be repeated, and how to walk a paged list.
package contabo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultBaseURL  = "https://api.contabo.com"
	DefaultTokenURL = "https://auth.contabo.com/auth/realms/contabo/protocol/openid-connect/token"

	// A token is replaced this long before Contabo says it expires, so that a
	// call started with it does not arrive after the deadline.
	tokenMargin = 30 * time.Second

	defaultAttempts = 5
	firstDelay      = time.Second
	longestDelay    = 30 * time.Second

	// longestRetryAfter is how long Contabo may ask the client to wait before
	// a try. OpenTofu shows nothing while a call waits, and a call can be told
	// to wait before each of its four repeats: five minutes make that twenty
	// at worst, while an hour would look like a run that hangs. Coming back
	// earlier than asked is no alternative, because it would be refused again.
	longestRetryAfter = 5 * time.Minute
)

// Credentials are the four values from the API details page of Contabo's
// customer panel. Password is the API password set on that page, which is not
// the password of the panel itself.
type Credentials struct {
	ClientID     string
	ClientSecret string
	Username     string
	Password     string
}

// Missing names the values that are empty, in the words of the panel.
func (c Credentials) Missing() []string {
	var missing []string
	for _, field := range []struct{ name, value string }{
		{"client id", c.ClientID},
		{"client secret", c.ClientSecret},
		{"API user", c.Username},
		{"API password", c.Password},
	} {
		if field.value == "" {
			missing = append(missing, field.name)
		}
	}
	return missing
}

type Options struct {
	Credentials Credentials
	BaseURL     string       // DefaultBaseURL when empty
	TokenURL    string       // DefaultTokenURL when empty
	UserAgent   string       // sent with every call
	HTTPClient  *http.Client // http.DefaultClient when nil
	MaxAttempts int          // tries per call, the first included; 5 when zero

	// Wait replaces the pause between tries. Tests set it to avoid sleeping.
	Wait func(ctx context.Context, d time.Duration) error
}

// New returns the generated client on top of a transport that logs in, adds
// the request id Contabo demands, repeats calls that are safe to repeat and
// turns every last answer that the description does not document as the success of
// the call into an *APIError.
func New(o Options) (*ClientWithResponses, error) {
	if missing := o.Credentials.Missing(); len(missing) > 0 {
		return nil, fmt.Errorf("contabo: no %s given", strings.Join(missing, ", "))
	}
	t := &transport{
		creds:       o.Credentials,
		loggingIn:   make(chan struct{}, 1),
		tokenURL:    o.TokenURL,
		userAgent:   o.UserAgent,
		http:        o.HTTPClient,
		maxAttempts: o.MaxAttempts,
		wait:        o.Wait,
		traceID:     uuid.NewString(),
	}
	if t.tokenURL == "" {
		t.tokenURL = DefaultTokenURL
	}
	if t.http == nil {
		t.http = http.DefaultClient
	}
	if t.maxAttempts <= 0 {
		t.maxAttempts = defaultAttempts
	}
	if t.wait == nil {
		t.wait = sleep
	}
	base := o.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	if parsed, err := url.Parse(base); err == nil { // NewClientWithResponses reports the error
		t.basePath = parsed.EscapedPath()
	}
	if t.http.CheckRedirect == nil {
		following := *t.http
		following.CheckRedirect = followRedirect
		t.http = &following
	}
	return NewClientWithResponses(base, WithHTTPClient(t))
}

type transport struct {
	creds       Credentials
	tokenURL    string
	basePath    string // of the API's address
	userAgent   string
	http        *http.Client
	maxAttempts int
	wait        func(context.Context, time.Duration) error
	// traceID groups all calls of this client. Contabo's description calls
	// the header optional, but the troubleshooting calls are refused without
	// it ("Request has no traceId header").
	traceID string

	// loggingIn holds an element during a login, so that calls running side by
	// side wait for one login instead of each starting their own. It is a
	// channel because a login can be told to wait for minutes, and a call must
	// be able to give up on it when its own deadline passes; a mutex cannot be
	// given up on.
	loggingIn chan struct{}
	// noLoginBefore is when the login server's last Retry-After ends. It outlives
	// the call that was told so, and belongs to whoever holds loggingIn.
	noLoginBefore time.Time

	mu      sync.Mutex // guards the two below
	token   string
	expires time.Time
}

// Do implements the generated client's HttpRequestDoer.
func (t *transport) Do(req *http.Request) (*http.Response, error) {
	ctx := req.Context()

	// One id for all tries of a call: it is what Contabo's support and the
	// audit logs find the call by.
	requestID := req.Header.Get("x-request-id")
	if requestID == "" {
		requestID = uuid.NewString()
	}

	loggedInAgain := false
	for attempt := 1; ; attempt++ {
		token, err := t.bearer(ctx)
		if err != nil {
			return nil, err
		}
		try, err := again(req)
		if err != nil {
			return nil, err
		}
		try.Header.Set("x-request-id", requestID)
		if try.Header.Get("x-trace-id") == "" {
			try.Header.Set("x-trace-id", t.traceID)
		}
		try.Header.Set("Authorization", "Bearer "+token)
		if t.userAgent != "" {
			try.Header.Set("User-Agent", t.userAgent)
		}

		resp, err := t.http.Do(try)
		var delay time.Duration
		switch {
		case err != nil:
			// The call may or may not have reached Contabo, so only one that
			// changes nothing when it runs twice is sent again.
			if ctx.Err() != nil || !repeatable(req) || attempt >= t.maxAttempts {
				return nil, err
			}
			delay = backoff(attempt)

		case succeeded(req, t.basePath, resp):
			return resp, nil

		case resp.StatusCode == http.StatusUnauthorized && !loggedInAgain && (!fetchedElsewhere(req, resp) || repeatable(req)):
			// Contabo can end a session before the token's own deadline.
			discard(resp)
			t.forget(token)
			loggedInAgain = true
			attempt--
			continue

		default:
			apiErr := readError(resp, req, requestID)
			if !t.worthRepeating(req, resp) || attempt >= t.maxAttempts {
				return nil, apiErr
			}
			delay, err = retryAfter(resp.Header, backoff(attempt))
			if err != nil {
				return nil, fmt.Errorf("%w; %w", apiErr, err)
			}
		}
		if err := t.wait(ctx, delay); err != nil {
			return nil, err
		}
	}
}

// worthRepeating decides whether a refused call is sent again. 429 means
// Contabo did not act on it, so any call may be repeated. 502, 503 and 504
// leave open whether it acted, so only calls that are safe to run twice are:
// repeating a POST could order a second server. A 500 comes from Contabo itself
// and may follow a change made halfway, so after it only a GET is repeated.
// A 429 to the GET that a 303 asked for says nothing about the write before it.
func (t *transport) worthRepeating(req *http.Request, resp *http.Response) bool {
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return !fetchedElsewhere(req, resp) || repeatable(req)
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return repeatable(req)
	case http.StatusInternalServerError:
		return req.Method == http.MethodGet
	}
	return false
}

// repeatable reports whether a call that may already have reached Contabo can
// be sent again without doing more than it would have done once.
func repeatable(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead:
		return true
	case http.MethodPut:
		return settingPut.MatchString(req.URL.Path)
	case http.MethodDelete:
		return !transferOut.MatchString(req.URL.Path)
	}
	return false
}

var (
	// settingPut are the paths of the PUTs that set an object to what the request
	// says: a PTR record, a role, the rules of a firewall, a domain contact, the
	// DNSSEC keys of a domain. The method does not promise that at Contabo. A PUT
	// also installs a server again, which would wipe what the first try has begun
	// to write, and replaces the client secret, which would invalidate the secret
	// the first try made. So a PUT that is not listed here is sent once.
	settingPut = regexp.MustCompile(`/v1/(?:(?:dns/ptrs|roles|firewalls|domains/handles)/[^/]+|domains/[^/]+/dns-sec)$`)

	// transferOut refuses the transfer of a domain. It names the domain but not
	// the request, so a second try could refuse another one made in between.
	transferOut = regexp.MustCompile(`/v1/domains/[^/]+/transfer-out$`)
)

// again copies the request with an unread body, because the first try has
// consumed the original's.
func again(req *http.Request) (*http.Request, error) {
	try := req.Clone(req.Context())
	if req.Body == nil || req.Body == http.NoBody {
		return try, nil
	}
	if req.GetBody == nil {
		return nil, errors.New("contabo: request body cannot be read a second time")
	}
	body, err := req.GetBody()
	if err != nil {
		return nil, err
	}
	try.Body = body
	return try, nil
}

func backoff(attempt int) time.Duration {
	d := firstDelay << (attempt - 1)
	if d > longestDelay || d <= 0 {
		d = longestDelay
	}
	// Up to a quarter less, so that calls refused together do not all come
	// back at the same moment.
	return d - time.Duration(rand.Int64N(int64(d)/4+1))
}

// retryAfter is the pause Contabo asks for, or fallback when it asks for none.
// It fails when Contabo asks for more than longestRetryAfter.
func retryAfter(h http.Header, fallback time.Duration) (time.Duration, error) {
	pause, asked := askedPause(h)
	if !asked {
		return fallback, nil
	}
	if pause > longestRetryAfter {
		return 0, tooLongAWait(pause)
	}
	return pause, nil
}

// askedPause reads Retry-After, and reports false when it says nothing useful.
func askedPause(h http.Header) (time.Duration, bool) {
	value := strings.TrimSpace(h.Get("Retry-After"))
	if value != "" && strings.Trim(value, "0123456789") == "" {
		// The only possible error is a number too large for 64 bits, for which
		// ParseInt returns the largest. A duration holds less than that.
		seconds, _ := strconv.ParseInt(value, 10, 64)
		return time.Duration(min(seconds, int64(math.MaxInt64/time.Second))) * time.Second, true
	}
	at, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	// Counted from the time in the same answer, so that a clock that is wrong on
	// this machine does not change the pause.
	now, err := http.ParseTime(h.Get("Date"))
	if err != nil {
		now = time.Now()
	}
	pause := at.Sub(now)
	return pause, pause > 0
}

func tooLongAWait(asked time.Duration) error {
	return fmt.Errorf("the server asks to wait %s before the next try, longer than the %s this provider waits. Try again later",
		asked.Round(time.Second), longestRetryAfter)
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func discard(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
}

func (t *transport) bearer(ctx context.Context) (string, error) {
	select {
	case t.loggingIn <- struct{}{}:
		defer func() { <-t.loggingIn }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if token := t.current(); token != "" {
		return token, nil
	}
	if err := t.leaveLoginAlone(ctx); err != nil {
		return "", err
	}
	token, expires, err := t.login(ctx)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.token = token
	t.expires = expires.Add(-tokenMargin)
	return token, nil
}

// leaveLoginAlone waits out what the login server asked of an earlier call.
func (t *transport) leaveLoginAlone(ctx context.Context) error {
	pause := time.Until(t.noLoginBefore)
	if pause <= 0 {
		return nil
	}
	if pause > longestRetryAfter {
		return fmt.Errorf("contabo: login: %w", tooLongAWait(pause))
	}
	return t.wait(ctx, pause)
}

// current is the token in use, or "" when there is none or it is about to
// expire.
func (t *transport) current() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Now().Before(t.expires) {
		return t.token
	}
	return ""
}

// forget drops the token unless another call has already replaced it.
func (t *transport) forget(token string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.token == token {
		t.token = ""
	}
}

// login trades the credentials for a token. Contabo's login server accepts the
// OAuth2 password grant only; it issues no long-lived API key. The time returned
// is when the token expires.
func (t *transport) login(ctx context.Context) (string, time.Time, error) {
	form := url.Values{
		"grant_type":    {"password"},
		"client_id":     {t.creds.ClientID},
		"client_secret": {t.creds.ClientSecret},
		"username":      {t.creds.Username},
		"password":      {t.creds.Password},
	}.Encode()

	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.tokenURL, strings.NewReader(form))
		if err != nil {
			return "", time.Time{}, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if t.userAgent != "" {
			req.Header.Set("User-Agent", t.userAgent)
		}

		// The token's lifetime counts from here, because Contabo issues it at
		// some unknown moment before the answer has arrived.
		started := time.Now()
		resp, err := t.http.Do(req)
		var failure error
		delay := backoff(attempt)
		if err != nil {
			if ctx.Err() != nil {
				return "", time.Time{}, err
			}
			// *url.Error repeats the address but never the form, so the
			// credentials cannot leak through it.
			failure = fmt.Errorf("contabo: login: %w", err)
		} else {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			var answer struct {
				AccessToken      string `json:"access_token"`
				ExpiresIn        *int64 `json:"expires_in"`
				Error            string `json:"error"`
				ErrorDescription string `json:"error_description"`
			}
			_ = json.Unmarshal(body, &answer)
			// What the status and the headers say counts even when the body broke
			// off, so the body is looked at last.
			switch {
			case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
				failure = fmt.Errorf("contabo: login: the login server answered %s", resp.Status)
				if pause, asked := askedPause(resp.Header); asked {
					t.noLoginBefore = time.Now().Add(pause)
				}
				delay, err = retryAfter(resp.Header, delay)
				if err != nil {
					return "", time.Time{}, fmt.Errorf("%w; %w", failure, err)
				}
			case resp.StatusCode == http.StatusOK && readErr != nil:
				failure = fmt.Errorf("contabo: login: %w", readErr)
			case resp.StatusCode == http.StatusOK && answer.AccessToken != "":
				if answer.ExpiresIn == nil {
					// OAuth2 lets a server leave the lifetime out. Such a token
					// is good for the call at hand and not kept.
					return answer.AccessToken, started, nil
				}
				// Capped because a very large number would overflow a duration.
				expires := started.Add(time.Duration(min(*answer.ExpiresIn, 24*60*60)) * time.Second)
				if time.Now().Before(expires) {
					return answer.AccessToken, expires, nil
				}
				failure = errors.New("contabo: login: the token had already expired when it arrived")
			default:
				return "", time.Time{}, loginRefused(resp.Status, answer.Error, answer.ErrorDescription)
			}
		}
		if attempt >= t.maxAttempts {
			return "", time.Time{}, failure
		}
		if err := t.wait(ctx, delay); err != nil {
			return "", time.Time{}, err
		}
	}
}

func loginRefused(status, code, description string) error {
	reason := description
	if reason == "" {
		reason = code
	}
	if reason == "" {
		reason = status
	}
	hint := ""
	switch code {
	case "invalid_grant":
		hint = ": the API user or API password is wrong (the API password is set on the API details page of the customer panel and is not the panel password)"
	case "invalid_client", "unauthorized_client":
		hint = ": the client id or client secret is wrong"
	}
	return fmt.Errorf("contabo: login refused: %s%s", reason, hint)
}

// readError consumes the response. What an unexpected success or a redirect
// carries is left out: it is no error message and can hold a secret.
func readError(resp *http.Response, req *http.Request, requestID string) *APIError {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	failure := &APIError{
		StatusCode:       resp.StatusCode,
		Method:           req.Method,
		Path:             req.URL.Path,
		RequestID:        requestID,
		FetchedElsewhere: fetchedElsewhere(req, resp),
	}
	if resp.StatusCode >= 400 {
		failure.Message = errorMessage(body)
	}
	if location, err := resp.Location(); err == nil && resp.StatusCode < 400 {
		// Without the query, which can hold a token.
		failure.Location = location.Scheme + "://" + location.Host + location.EscapedPath()
	}
	return failure
}

// errorMessage finds the text in an error body. Contabo has no single shape
// for it: "message" is a string or a list of strings, and the domain calls
// answer with a list of codes under "errors" instead.
func errorMessage(body []byte) string {
	var parsed struct {
		Message json.RawMessage `json:"message"`
		Errors  []string        `json:"errors"`
		Code    string          `json:"code"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return strings.TrimSpace(string(bytes.ToValidUTF8(body[:min(len(body), 500)], nil)))
	}
	var parts []string
	var one string
	var many []string
	switch {
	case json.Unmarshal(parsed.Message, &one) == nil && one != "":
		parts = append(parts, one)
	case json.Unmarshal(parsed.Message, &many) == nil:
		parts = append(parts, many...)
	}
	parts = append(parts, parsed.Errors...)
	if parsed.Code != "" {
		parts = append(parts, "code "+parsed.Code)
	}
	return strings.Join(parts, "; ")
}
