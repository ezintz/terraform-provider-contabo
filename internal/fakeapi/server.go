// Package fakeapi is a stand-in for Contabo that keeps its objects in memory,
// so that the provider can be tested without an account and without ordering
// anything. Every request it receives and every answer it gives is checked
// against Contabo's own API description; a mismatch fails the test, which
// keeps both the provider and this stand-in from drifting away from the
// description.
package fakeapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/ezintz/terraform-provider-contabo/api"
)

// The credentials the stand-in accepts. Anything else is refused the way
// Contabo's login server refuses it.
const (
	ClientID     = "DE-fake"
	ClientSecret = "fake-client-secret"
	APIUser      = "fake@example.com"
	APIPassword  = "fake-api-password"

	tenantID   = "DE"
	customerID = "54321"
)

// token has the form of the ones Contabo issues, a JSON web token. This provider
// does not look into it, but Contabo's own does.
var token = func() string {
	part := func(json string) string { return base64.RawURLEncoding.EncodeToString([]byte(json)) }
	return part(`{"alg":"HS256","typ":"JWT"}`) + "." + part(`{"sub":"`+OwnUserID+`"}`) + "." + part("signature")
}()

// now is the moment every object of the stand-in was created and changed at.
// A fixed time keeps what the tests compare stable.
var now = time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)

type Server struct {
	URL      string // address of the API
	TokenURL string // address of the login

	// MaxPageSize caps the page size a list call may ask for, to make lists
	// span several pages in a test. Zero means no cap.
	MaxPageSize int

	t      testing.TB
	router routers.Router
	mux    *http.ServeMux

	// mu guards everything below: OpenTofu calls the provider for several
	// resources at once.
	mu      sync.Mutex
	lastID  int64
	calls   map[string]int
	changes int
	// userAgent is what the last call named itself.
	userAgent      string
	restateChanges bool
	refusals       refusals
	refused        map[string]bool

	// One field per area of the API, each declared in the file of that area
	// together with its routes.
	tags            tagState
	secrets         secretState
	audits          auditState
	instances       instanceState
	images          imageState
	network         networkState
	dns             dnsState
	storage         storageState
	accounts        accountState
	domains         domainState
	troubleshooting troubleshootingState
}

var (
	description     *openapi3.T
	descriptionErr  error
	descriptionOnce sync.Once
)

// loadDescription parses the 800 kB description once for all tests of a
// package.
func loadDescription() (*openapi3.T, error) {
	descriptionOnce.Do(func() {
		corrected, err := api.Corrected()
		if err != nil {
			descriptionErr = err
			return
		}
		doc, err := openapi3.NewLoader().LoadFromData(corrected)
		if err != nil {
			descriptionErr = err
			return
		}
		// The description names https://api.contabo.com as the only server,
		// and the router would refuse requests sent to a test address.
		doc.Servers = nil
		description = doc
	})
	return description, descriptionErr
}

// New starts a stand-in that is shut down when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	doc, err := loadDescription()
	if err != nil {
		t.Fatalf("Contabo's API description cannot be read: %v", err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("Contabo's API description cannot be routed: %v", err)
	}
	s := &Server{
		t:       t,
		router:  router,
		mux:     http.NewServeMux(),
		lastID:  1000,
		calls:   map[string]int{},
		refused: map[string]bool{},
	}
	s.Accept()
	s.tagRoutes()
	s.secretRoutes()
	s.auditRoutes()
	s.instanceRoutes()
	s.imageRoutes()
	s.networkRoutes()
	s.dnsRoutes()
	s.storageRoutes()
	s.accountRoutes()
	s.domainRoutes()
	s.troubleshootingRoutes()

	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	s.URL = srv.URL
	s.TokenURL = srv.URL + "/auth/token"
	return s
}

// Calls reports how often each operation of the description was called, by
// its operationId.
func (s *Server) Calls() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := make(map[string]int, len(s.calls))
	for id, n := range s.calls {
		calls[id] = n
	}
	return calls
}

// Changes reports how many calls other than reads there were.
func (s *Server) Changes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changes
}

// UserAgent is what the last call named itself, which tells the versions of the
// provider apart.
func (s *Server) UserAgent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.userAgent
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/auth/token" {
		s.login(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+token {
		writeError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	route, pathParams, err := s.router.FindRoute(r)
	if err != nil {
		s.t.Errorf("fake Contabo: %s %s is not in the API description: %v", r.Method, r.URL.Path, err)
		writeError(w, http.StatusNotFound, "no such endpoint")
		return
	}
	// The description calls this header optional. Contabo refuses the
	// troubleshooting calls without it, in these words.
	if strings.HasPrefix(r.URL.Path, "/v1/troubleshooting/") && r.Header.Get("x-trace-id") == "" {
		writeError(w, http.StatusBadRequest, "Request has no traceId header, please provide it")
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	input := &openapi3filter.RequestValidationInput{
		Request:    r,
		PathParams: pathParams,
		Route:      route,
		Options: &openapi3filter.Options{
			AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
			// Without this, an answer with a status the description lacks passes.
			IncludeResponseStatus: true,
		},
	}
	if err := openapi3filter.ValidateRequest(context.Background(), input); err != nil {
		s.t.Errorf("fake Contabo: request %s %s does not match the API description: %v\nbody: %s", r.Method, r.URL.Path, err, body)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	answer := httptest.NewRecorder()
	s.mu.Lock()
	s.calls[route.Operation.OperationID]++
	s.userAgent = r.UserAgent()
	if r.Method != http.MethodGet {
		s.changes++
	}
	astray, isAstray := s.refusals.astray[route.Operation.OperationID]
	if isAstray {
		own := httptest.NewRecorder()
		if astray.carriedOut {
			s.mux.ServeHTTP(own, r)
		}
		astray.send(answer, own)
		s.accepted(route.Operation.OperationID)
	} else if !s.refuse(answer, route.Operation.OperationID) {
		s.mux.ServeHTTP(answer, r)
		if answer.Code < 400 {
			s.accepted(route.Operation.OperationID)
		}
		if s.restateChanges && r.Method != http.MethodGet && answer.Code < 300 {
			own := answer
			answer, isAstray = httptest.NewRecorder(), true
			strayAnswer{status: otherSuccess(own.Code), ownBody: true}.send(answer, own)
		}
	}
	s.mu.Unlock()

	// Error answers are not checked: the description declares them for a
	// handful of operations only.
	if answer.Code < 400 && !isAstray {
		err := openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: input,
			Status:                 answer.Code,
			Header:                 answer.Header(),
			Body:                   io.NopCloser(bytes.NewReader(answer.Body.Bytes())),
		})
		if err != nil {
			s.t.Errorf("fake Contabo: its own answer to %s %s does not match the API description: %v\nbody: %s", r.Method, r.URL.Path, err, answer.Body)
		}
	}
	for name, values := range answer.Header() {
		w.Header()[name] = values
	}
	w.WriteHeader(answer.Code)
	_, _ = w.Write(answer.Body.Bytes())
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	form := r.PostForm
	if form.Get("grant_type") != "password" || form.Get("client_id") != ClientID || form.Get("client_secret") != ClientSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized_client", "error_description": "Invalid client or Invalid client credentials"})
		return
	}
	if form.Get("username") != APIUser || form.Get("password") != APIPassword {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_grant", "error_description": "Invalid user credentials"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": token, "refresh_token": token, "expires_in": 300, "token_type": "Bearer"})
}

func (s *Server) newID() int64 {
	s.lastID++
	return s.lastID
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"statusCode": status, "message": message})
}

func notFound(w http.ResponseWriter, what string, id any) {
	writeError(w, http.StatusNotFound, fmt.Sprintf("%s %v not found", what, id))
}

// decode reads a request body that the description has already accepted.
func decode[T any](r *http.Request) T {
	var v T
	_ = json.NewDecoder(r.Body).Decode(&v)
	return v
}

func pathInt(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return n
}

// wrapped is the envelope Contabo puts around one object or the result of a
// change.
func wrapped(r *http.Request, items ...any) map[string]any {
	answer := map[string]any{"_links": map[string]string{"self": r.URL.Path}}
	if len(items) > 0 {
		answer["data"] = items
	}
	return answer
}

// paged cuts the page a list call asks for out of items and adds the
// pagination block.
func paged[T any](s *Server, r *http.Request, items []T) map[string]any {
	query := r.URL.Query()
	size, _ := strconv.Atoi(query.Get("size"))
	if size <= 0 {
		size = 10
	}
	if s.MaxPageSize > 0 && size > s.MaxPageSize {
		size = s.MaxPageSize
	}
	page, _ := strconv.Atoi(query.Get("page"))
	if page <= 0 {
		page = 1
	}
	totalPages := int(math.Ceil(float64(len(items)) / float64(size)))
	from := min((page-1)*size, len(items))
	to := min(from+size, len(items))
	link := func(n int) string { return fmt.Sprintf("%s?page=%d&size=%d", r.URL.Path, n, size) }
	return map[string]any{
		"data": append([]T{}, items[from:to]...),
		"_pagination": map[string]int{
			"size": size, "totalElements": len(items), "totalPages": totalPages, "page": page,
		},
		"_links": map[string]string{"self": link(page), "first": link(1), "last": link(max(totalPages, 1))},
	}
}
