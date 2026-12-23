// Command livecheck reads from a real Contabo account and reports where
// Contabo's answers differ from its API description. The provider and its
// tests are built on that description, so every difference is a place where
// the provider may fail on the real API although its tests pass.
//
//	go run ./internal/tools/livecheck             # against the description as corrected in api/corrections.go
//	go run ./internal/tools/livecheck -unchanged  # against the description as Contabo publishes it
//
// A difference the first form reports is new: add it to api/corrections.go,
// regenerate the client and see what the provider makes of it.
//
// It only reads. Every request other than a GET to the API and the login is
// refused before it leaves this computer, so nothing can be ordered, changed
// or cancelled. It takes the credentials from the CONTABO_* environment
// variables or from ~/.cntb.yaml, as the provider does.
//
// It calls each GET operation once: the lists as they are, and what needs an
// id with the id of the first object the list above it returned. Operations
// that need a query parameter are named as skipped. What it prints holds no
// values from the account except those of status and cancel date fields, and
// short values that broke a rule of the description.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/ezintz/terraform-provider-contabo/api"
	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// readOnly is the last thing a request passes before the network.
type readOnly struct {
	api, token *url.URL
}

func (r readOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	login := req.Method == http.MethodPost && req.URL.Host == r.token.Host && req.URL.Path == r.token.Path
	read := req.Method == http.MethodGet && req.URL.Host == r.api.Host
	if !login && !read {
		return nil, fmt.Errorf("livecheck only reads: refused %s %s://%s%s", req.Method, req.URL.Scheme, req.URL.Host, req.URL.Path)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func options() (contabo.Options, error) {
	o := contabo.Options{
		Credentials: contabo.Credentials{
			ClientID:     os.Getenv("CONTABO_CLIENT_ID"),
			ClientSecret: os.Getenv("CONTABO_CLIENT_SECRET"),
			Username:     os.Getenv("CONTABO_API_USER"),
			Password:     os.Getenv("CONTABO_API_PASSWORD"),
		},
		BaseURL:   os.Getenv("CONTABO_API_URL"),
		TokenURL:  os.Getenv("CONTABO_TOKEN_URL"),
		UserAgent: "terraform-provider-contabo-livecheck",
	}
	if len(o.Credentials.Missing()) > 0 {
		home, err := os.UserHomeDir()
		if err != nil {
			return o, err
		}
		file, err := contabo.ReadCntbFile(filepath.Join(home, ".cntb.yaml"))
		if err != nil {
			return o, err
		}
		fill := func(into *string, from string) {
			if *into == "" {
				*into = from
			}
		}
		fill(&o.Credentials.ClientID, file.Credentials.ClientID)
		fill(&o.Credentials.ClientSecret, file.Credentials.ClientSecret)
		fill(&o.Credentials.Username, file.Credentials.Username)
		fill(&o.Credentials.Password, file.Credentials.Password)
		fill(&o.BaseURL, file.BaseURL)
		fill(&o.TokenURL, file.TokenURL)
	}
	if o.BaseURL == "" {
		o.BaseURL = contabo.DefaultBaseURL
	}
	if o.TokenURL == "" {
		o.TokenURL = contabo.DefaultTokenURL
	}
	apiURL, err := url.Parse(o.BaseURL)
	if err != nil {
		return o, err
	}
	tokenURL, err := url.Parse(o.TokenURL)
	if err != nil {
		return o, err
	}
	o.HTTPClient = &http.Client{Transport: readOnly{api: apiURL, token: tokenURL}}
	return o, nil
}

type operation struct {
	template string
	spec     *openapi3.Operation
}

func run() (err error) {
	unchanged := len(os.Args) > 1 && os.Args[1] == "-unchanged"
	description := api.Description
	if !unchanged {
		if description, err = api.Corrected(); err != nil {
			return err
		}
	}
	doc, err := openapi3.NewLoader().LoadFromData(description)
	if err != nil {
		return err
	}
	// The router would refuse a path that is not under the one server the
	// description names.
	doc.Servers = nil
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return err
	}
	o, err := options()
	if err != nil {
		return err
	}
	client, err := contabo.New(o)
	if err != nil {
		return err
	}
	doer := client.ClientInterface.(*contabo.Client).Client

	var reads []operation
	for template, item := range doc.Paths.Map() {
		if item.Get != nil {
			reads = append(reads, operation{template, item.Get})
		}
	}
	// A list comes before what is read with an id from it.
	sort.Slice(reads, func(i, j int) bool {
		a, b := strings.Count(reads[i].template, "/"), strings.Count(reads[j].template, "/")
		if a != b {
			return a < b
		}
		return reads[i].template < reads[j].template
	})

	c := checker{base: o.BaseURL, doer: doer, router: router, listed: map[string][]map[string]any{}, seen: map[string]map[string]bool{}}
	for _, read := range reads {
		c.check(read)
	}
	c.summary()
	return nil
}

type checker struct {
	base   string
	doer   contabo.HttpRequestDoer
	router routers.Router
	// listed holds the objects each path answered with, to take ids from.
	listed map[string][]map[string]any
	// seen holds the values found in fields that say what state an object is in.
	seen                              map[string]map[string]bool
	matching, differing, skipped, bad int
}

// Where the description names an id in the path differently from the field
// that holds it.
var otherName = map[string]string{"ipAddress": "ip"}

var placeholder = regexp.MustCompile(`^\{(.+)\}$`)

// resolve fills the ids of a path from the objects the path before each id
// listed. It returns "" and the reason when one cannot be filled.
func (c *checker) resolve(template string) (path, why string) {
	var done []string
	for _, segment := range strings.Split(strings.TrimPrefix(template, "/"), "/") {
		name := placeholder.FindStringSubmatch(segment)
		if name == nil {
			done = append(done, segment)
			continue
		}
		above := "/" + strings.Join(done, "/")
		objects, fetched := c.listed[above]
		if !fetched {
			return "", "nothing lists " + above
		}
		if len(objects) == 0 {
			return "", "the account has nothing under " + above
		}
		id, ok := objects[0][name[1]]
		if other, known := otherName[name[1]]; !ok && known {
			id, ok = objects[0][other]
		}
		if !ok {
			return "", fmt.Sprintf("the objects under %s have no field %s", above, name[1])
		}
		done = append(done, url.PathEscape(plain(id)))
	}
	return "/" + strings.Join(done, "/"), ""
}

func plain(v any) string {
	if number, ok := v.(json.Number); ok {
		return number.String()
	}
	return fmt.Sprint(v)
}

func (c *checker) check(read operation) {
	name := fmt.Sprintf("%s (GET %s)", read.spec.OperationID, read.template)
	for _, parameter := range read.spec.Parameters {
		if p := parameter.Value; p.In == "query" && p.Required {
			c.skipped++
			fmt.Printf("SKIPPED  %s: needs the query parameter %s\n", name, p.Name)
			return
		}
	}
	path, why := c.resolve(read.template)
	if path == "" {
		c.skipped++
		fmt.Printf("SKIPPED  %s: %s\n", name, why)
		return
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, c.base+path, nil)
	if err != nil {
		panic(err)
	}
	resp, err := c.doer.Do(req)
	if err != nil {
		c.bad++
		var failure *contabo.APIError
		if errors.As(err, &failure) {
			fmt.Printf("REFUSED  %s: HTTP %d: %.200s\n", name, failure.StatusCode, failure.Message)
		} else {
			fmt.Printf("FAILED   %s: %v\n", name, err)
		}
		return
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	var answer struct {
		Data []map[string]any `json:"data"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	_ = decoder.Decode(&answer)
	c.listed[path] = answer.Data
	var whole any
	decoder = json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&whole) == nil {
		c.states(read.spec.OperationID, "", whole)
	}

	found := map[string]int{}
	local, _ := http.NewRequest(http.MethodGet, path, nil)
	route, pathParams, err := c.router.FindRoute(local)
	if err != nil {
		found["the path is not in the description: "+err.Error()]++
	} else {
		err = openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: local, PathParams: pathParams, Route: route},
			Status:                 resp.StatusCode,
			Header:                 resp.Header,
			Body:                   io.NopCloser(bytes.NewReader(body)),
			// Without MultiError only the first difference of an answer
			// would be reported.
			Options: &openapi3filter.Options{MultiError: true, IncludeResponseStatus: true},
		})
		differences(err, found)
	}
	if len(found) == 0 {
		c.matching++
		fmt.Printf("MATCHES  %s: %d objects\n", name, len(answer.Data))
		return
	}
	c.differing++
	fmt.Printf("DIFFERS  %s: %d objects\n", name, len(answer.Data))
	lines := make([]string, 0, len(found))
	for line, times := range found {
		lines = append(lines, fmt.Sprintf("           %s  (%d times)", line, times))
	}
	sort.Strings(lines)
	fmt.Println(strings.Join(lines, "\n"))
}

var position = regexp.MustCompile(`^\d+$`)

// Fields whose value could be a secret are never printed, whatever rule the
// value broke.
var secretField = regexp.MustCompile(`(?i)value|password|secret|key|token|code|mail|name|address|ip|phone|street|city|zip`)

func differences(err error, found map[string]int) { differencesUnder(nil, err, found) }

// differencesUnder takes the errors apart by their own type. errors.As would
// not do: a list of errors answers it with its first entry, and the rest would
// be lost.
func differencesUnder(above []string, err error, found map[string]int) {
	switch e := err.(type) { //nolint:errorlint // errors.As would lose all but the first entry, see above
	case nil:
	case openapi3.MultiError:
		for _, one := range e {
			differencesUnder(above, one, found)
		}
	case *openapi3filter.ResponseError:
		if e.Err != nil {
			differencesUnder(above, e.Err, found)
		} else {
			found[e.Reason]++
		}
	case *openapi3.SchemaError:
		where := append([]string{}, above...)
		for _, part := range e.JSONPointer() {
			if position.MatchString(part) {
				part = "*"
			}
			where = append(where, part)
		}
		// "Does not match all of / any of these schemas" says nothing; the
		// reason is in the error it was made from.
		if e.Origin != nil {
			differencesUnder(nil, e.Origin, found)
			return
		}
		field := ""
		if len(where) > 0 {
			field = where[len(where)-1]
		}
		line := "/" + strings.Join(where, "/") + ": " + e.Reason
		switch value := e.Value.(type) {
		case nil:
			line += " — sent null"
		case string:
			if len(value) <= 40 && !secretField.MatchString(field) {
				line += fmt.Sprintf(" — sent %q", value)
			} else {
				line += " — sent a text"
			}
		case bool, float64, json.Number:
			if !secretField.MatchString(field) {
				line += fmt.Sprintf(" — sent %v", value)
			}
		}
		found[line]++
	default:
		if inner := errors.Unwrap(err); inner != nil {
			differencesUnder(above, inner, found)
			return
		}
		found[fmt.Sprintf("%T", err)]++
	}
}

// states collects the values of the fields the provider decides by: whether an
// object is ready, and whether it is cancelled.
func (c *checker) states(operation, field string, v any) {
	switch value := v.(type) {
	case map[string]any:
		for key, inner := range value {
			c.states(operation, key, inner)
		}
	case []any:
		for _, inner := range value {
			c.states(operation, field, inner)
		}
	default:
		lower := strings.ToLower(field)
		if !strings.HasSuffix(lower, "status") && lower != "canceldate" && lower != "terminationdate" {
			return
		}
		key := operation + " " + field
		if c.seen[key] == nil {
			c.seen[key] = map[string]bool{}
		}
		shown := "null"
		if value != nil {
			shown = fmt.Sprintf("%#v", value)
		}
		c.seen[key][shown] = true
	}
}

func (c *checker) summary() {
	fmt.Printf("\n%d match the description, %d differ, %d were refused or failed, %d skipped.\n", c.matching, c.differing, c.bad, c.skipped)
	fmt.Println("\nValues of status and cancel date fields:")
	keys := make([]string, 0, len(c.seen))
	for key := range c.seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		values := make([]string, 0, len(c.seen[key]))
		for value := range c.seen[key] {
			values = append(values, value)
		}
		sort.Strings(values)
		if len(values) > 8 {
			values = append(values[:8], "…")
		}
		fmt.Printf("  %s: %s\n", key, strings.Join(values, ", "))
	}
}
