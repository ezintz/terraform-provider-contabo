package contabo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"go.yaml.in/yaml/v3"

	"github.com/ezintz/terraform-provider-contabo/api"
)

// redirecting answers every call to an address of the API with status and a
// Location, and every other call with then.
func redirecting(status int, location string, then http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			then(w, r)
			return
		}
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(status)
	}
}

func answering(status int, contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

func (d *contaboDouble) sent() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var calls []string
	for _, call := range d.calls {
		calls = append(calls, call.method+" "+call.path)
	}
	return strings.Join(calls, ", ")
}

func TestFollowsRedirectsAndJudgesTheLastAnswer(t *testing.T) {
	ctx := context.Background()
	read := func(c *ClientWithResponses) error {
		reply, err := c.RetrieveTagWithResponse(ctx, 7, &RetrieveTagParams{})
		if err == nil && reply.JSON200 == nil {
			err = errors.New("success without a tag")
		}
		return err
	}
	create := func(c *ClientWithResponses) error {
		_, err := c.CreateTagWithResponse(ctx, &CreateTagParams{}, CreateTagRequest{Name: "web", Color: "#0A78C3"})
		return err
	}
	change := func(c *ClientWithResponses) error {
		_, err := c.UpdateTagWithResponse(ctx, 7, &UpdateTagParams{}, UpdateTagRequest{})
		return err
	}
	remove := func(c *ClientWithResponses) error {
		_, err := c.DeleteTagWithResponse(ctx, 7, &DeleteTagParams{})
		return err
	}
	const json, html = "application/json", "text/html"
	good, page := answering(200, json, oneTag), answering(200, html, "<html>Log in</html>")

	for name, c := range map[string]struct {
		call     func(*ClientWithResponses) error
		status   int
		location string
		then     http.HandlerFunc
		sent     string
		wrong    string // part of the error; "" for success
	}{
		"read 301": {read, 301, "/new", good, "GET /v1/tags/7, GET /new", ""},
		"read 302": {read, 302, "/new", good, "GET /v1/tags/7, GET /new", ""},
		"read 303": {read, 303, "/new", good, "GET /v1/tags/7, GET /new", ""},
		"read 307": {read, 307, "/new", good, "GET /v1/tags/7, GET /new", ""},
		"read 308": {read, 308, "/new", good, "GET /v1/tags/7, GET /new", ""},
		"read 304": {read, 304, "", nil, "GET /v1/tags/7", "304 Not Modified"},

		"change without a location": {change, 302, "", nil, "PATCH /v1/tags/7", "302 Found"},
		"change 301":                {change, 301, "/new", good, "PATCH /v1/tags/7", "301 Moved Permanently"},
		"change 302":                {change, 302, "/new?token=x", good, "PATCH /v1/tags/7", "/new, which"},
		"order 302":                 {create, 302, "/new", answering(201, json, oneTag), "POST /v1/tags", "302 Found"},
		"removal 302":               {remove, 302, "/new", answering(204, json, ""), "DELETE /v1/tags/7", "302 Found"},

		"change 307":              {change, 307, "/new", good, "PATCH /v1/tags/7, PATCH /new", ""},
		"change 308":              {change, 308, "/new", good, "PATCH /v1/tags/7, PATCH /new", ""},
		"order 307":               {create, 307, "/new", answering(201, json, oneTag), "POST /v1/tags, POST /new", ""},
		"removal 307":             {remove, 307, "/new", answering(204, json, ""), "DELETE /v1/tags/7, DELETE /new", ""},
		"change 307 then refused": {change, 307, "/new", answering(409, json, "{}"), "PATCH /v1/tags/7, PATCH /new", "409 Conflict"},

		"change 303":            {change, 303, "/new", good, "PATCH /v1/tags/7, GET /new", ""},
		"change 303 to a page":  {change, 303, "/new", page, "PATCH /v1/tags/7, GET /new", "303"},
		"change 303 to nothing": {change, 303, "/new", answering(404, json, "{}"), "PATCH /v1/tags/7, GET /new", "404 Not Found"},
		"order 303 to a 200":    {create, 303, "/new", good, "POST /v1/tags, GET /new", ""},
		"order 303 to a page":   {create, 303, "/new", page, "POST /v1/tags, GET /new", "303"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDouble(t, redirecting(c.status, c.location, c.then))
			err := c.call(d.client(t, nil))
			if got := d.sent(); got != c.sent {
				t.Errorf("sent %s, want %s", got, c.sent)
			}
			if c.wrong == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || !strings.Contains(err.Error(), c.wrong) || strings.Contains(err.Error(), "token=x") {
				t.Errorf("err = %v, want an APIError with %q", err, c.wrong)
			}
			if IsNotFound(err) {
				t.Error("what another address answers is taken for the object being gone")
			}
		})
	}
}

func TestARedirectedWriteKeepsItsBody(t *testing.T) {
	d := newDouble(t, redirecting(307, "/new", answering(201, "application/json", oneTag)))
	if _, err := d.client(t, nil).CreateTagWithResponse(context.Background(), &CreateTagParams{}, CreateTagRequest{Name: "web", Color: "#0A78C3"}); err != nil {
		t.Fatal(err)
	}
	if first, second := d.calls[0], d.calls[1]; first.body != second.body || first.body == "" || first.requestID != second.requestID {
		t.Errorf("sent %+v, then %+v; want the same twice", first, second)
	}
}

// After a 303 the first server may have acted. That the second one refused, even
// in a way that normally allows another try, does not change that.
func TestAWriteSentElsewhereForItsResultIsNotRepeated(t *testing.T) {
	ctx := context.Background()
	for _, status := range []int{401, 429, 500, 502, 503} {
		d := newDouble(t, redirecting(303, "/new", answering(status, "application/json", "{}")))
		_, err := d.client(t, nil).ReinstallInstanceWithResponse(ctx, 7, &ReinstallInstanceParams{}, ReinstallInstanceRequest{})
		var apiErr *APIError
		if want := "PUT /v1/compute/instances/7, GET /new"; d.sent() != want || !errors.As(err, &apiErr) || !apiErr.LeavesOpen() {
			t.Errorf("%d: sent %s, want %s; err %v", status, d.sent(), want, err)
		}
	}
}

// A redirect changes nothing about whether a call may be repeated.
func TestARedirectedCallIsRepeatedLikeAnyOther(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		status, tries int
		call          func(*ClientWithResponses) error
	}{
		"read after 502": {502, defaultAttempts, func(c *ClientWithResponses) error {
			_, err := c.RetrieveTagWithResponse(ctx, 7, &RetrieveTagParams{})
			return err
		}},
		"removal after 502": {502, defaultAttempts, func(c *ClientWithResponses) error {
			_, err := c.DeleteTagWithResponse(ctx, 7, &DeleteTagParams{})
			return err
		}},
		"order after 502": {502, 1, func(c *ClientWithResponses) error {
			_, err := c.CreateTagWithResponse(ctx, &CreateTagParams{}, CreateTagRequest{})
			return err
		}},
		"order after 429": {429, defaultAttempts, func(c *ClientWithResponses) error {
			_, err := c.CreateTagWithResponse(ctx, &CreateTagParams{}, CreateTagRequest{})
			return err
		}},
		"installation after 503": {503, 1, func(c *ClientWithResponses) error {
			_, err := c.ReinstallInstanceWithResponse(ctx, 7, &ReinstallInstanceParams{}, ReinstallInstanceRequest{})
			return err
		}},
		"order whose token is old": {401, 2, func(c *ClientWithResponses) error {
			_, err := c.CreateTagWithResponse(ctx, &CreateTagParams{}, CreateTagRequest{})
			return err
		}},
	} {
		d := newDouble(t, redirecting(307, "/new", answering(c.status, "application/json", "{}")))
		if err := c.call(d.client(t, nil)); err == nil || len(d.calls) != 2*c.tries {
			t.Errorf("%s: sent %s, err %v; want %d tries of two calls", name, d.sent(), err, c.tries)
		}
	}
}

func TestATokenIsNotSentToAnotherHost(t *testing.T) {
	var got []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(other.Close)
	// Both listen on 127.0.0.1, and a port does not make another host.
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	d := newDouble(t, redirecting(307, elsewhere, nil))
	if _, err := d.client(t, nil).RetrieveTagWithResponse(context.Background(), 7, &RetrieveTagParams{}); err == nil {
		t.Error("no error")
	}
	if len(got) != 2 || got[0] != "" || got[1] != "" {
		t.Errorf("the other host was sent %q, want two calls without a token", got)
	}
}

func TestGivesUpAfterTenRedirects(t *testing.T) {
	d := newDouble(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Path, http.StatusTemporaryRedirect)
	})
	_, err := d.client(t, nil).CreateTagWithResponse(context.Background(), &CreateTagParams{}, CreateTagRequest{})
	if err == nil || !strings.Contains(err.Error(), "10 redirects") || len(d.calls) != 10 {
		t.Errorf("%d calls, err %v", len(d.calls), err)
	}
}

func TestAnotherSuccessThanTheDocumentedOneCounts(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		answer  http.HandlerFunc
		decoded bool
	}{
		"200":                      {answering(200, "application/json", oneTag), true},
		"202":                      {answering(202, "application/json; charset=utf-8", oneTag), true},
		"JSON called text":         {answering(201, "text/plain", oneTag), true},
		"a page":                   {answering(200, "text/html", "<html>Done</html>"), false},
		"a page called JSON":       {answering(201, "application/json", "<html>Done</html>"), false},
		"nothing":                  {answering(201, "application/json", ""), false},
		"a body that breaks off":   {breakingOff(201, oneTag), false},
		"JSON that is no object":   {answering(201, "application/json", `"ok"`), false},
		"204 where a body belongs": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDouble(t, c.answer)
			client := d.client(t, nil)
			created, err := client.CreateTagWithResponse(ctx, &CreateTagParams{}, CreateTagRequest{Name: "web", Color: "#0A78C3"})
			if err != nil {
				t.Fatal(err)
			}
			if (created.JSON201 != nil) != c.decoded || c.decoded && created.JSON201.Data[0].TagId != 7 {
				t.Errorf("decoded %+v, want an object: %v", created.JSON201, c.decoded)
			}
			if _, err := client.DeleteTagWithResponse(ctx, 7, &DeleteTagParams{}); err != nil {
				t.Errorf("removal: %v", err)
			}
			if len(d.calls) != 2 {
				t.Errorf("sent %s, want each call once", d.sent())
			}
		})
	}
}

func breakingOff(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.WriteHeader(status)
		fmt.Fprint(w, body[:len(body)/2])
	}
}

// The log is where a wrong description shows, since the call itself succeeds.
func TestAnotherSuccessThanTheDocumentedOneIsLogged(t *testing.T) {
	for status, want := range map[int]int{200: 1, 201: 0} {
		var log bytes.Buffer
		ctx := tflogtest.RootLogger(context.Background(), &log)
		d := newDouble(t, answering(status, "application/json", oneTag))
		if _, err := d.client(t, nil).CreateTagWithResponse(ctx, &CreateTagParams{}, CreateTagRequest{Name: "web", Color: "#0A78C3"}); err != nil {
			t.Fatal(err)
		}
		entries, err := tflogtest.MultilineJSONDecode(&log)
		if err != nil || len(entries) != want {
			t.Fatalf("%d: logged %v, %v; want %d entries", status, entries, err, want)
		}
		for _, entry := range entries {
			if entry["@level"] != "warn" || entry["operation"] != "createTag" || entry["documented_status"] != 201.0 || entry["received_status"] != 200.0 {
				t.Errorf("logged %v", entry)
			}
		}
	}
}

func TestEveryOperationOfTheDescriptionIsFound(t *testing.T) {
	var description struct {
		Paths map[string]map[string]yaml.Node
	}
	if err := yaml.Unmarshal(api.Description, &description); err != nil {
		t.Fatal(err)
	}
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	seen := 0
	for path, methods := range description.Paths {
		for method, node := range methods {
			var described struct {
				ID        string `yaml:"operationId"`
				Responses map[string]yaml.Node
			}
			if err := node.Decode(&described); err != nil {
				t.Fatal(err)
			}
			seen++
			for _, base := range []string{"", "/v1/a/proxy"} {
				req := httptest.NewRequest(strings.ToUpper(method), base+parameter.ReplaceAllString(path, "a%2Fb"), nil)
				got, ok := operationOf(req, base)
				if _, documented := described.Responses[fmt.Sprint(got.success)]; !ok || got.id != described.ID || !documented {
					t.Errorf("%s (%s %s) is taken for %+v", described.ID, method, req.URL.Path, got)
				}
			}
		}
	}
	if seen != len(operations) {
		t.Errorf("%d operations in the description, %d in answers.gen.go; run `just generate`", seen, len(operations))
	}
}
