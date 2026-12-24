package contabo

import (
	"errors"
	"mime"
	"net/http"
	"strings"
)

// documented reports whether status is the one the description gives for the
// success of the operation req calls. base is the path the API is under.
func documented(req *http.Request, base string, status int) bool {
	call := strings.Split(req.Method+" "+strings.TrimPrefix(req.URL.EscapedPath(), strings.TrimSuffix(base, "/")), "/")
	want, best := 0, -1
	for operation, success := range successOf {
		if literal := literalParts(strings.Split(operation, "/"), call); literal > best {
			want, best = success, literal
		}
	}
	if best < 0 {
		return status >= 200 && status < 300
	}
	return status == want
}

// literalParts counts the parts of a path that match an operation's word for word,
// or returns -1 when the path is not one of the operation's. Of several operations
// the one with the most is meant: /v1/tags/audits is not the tag "audits".
func literalParts(operation, call []string) int {
	if len(operation) != len(call) {
		return -1
	}
	literal := 0
	for i, part := range operation {
		switch {
		case part == call[i]:
			literal++
		case !strings.HasPrefix(part, "{"):
			return -1
		}
	}
	return literal
}

// succeeded judges the last answer to a call. resp.Request is the request it
// answers, which after a redirect is not req.
func succeeded(req *http.Request, base string, resp *http.Response) bool {
	if !documented(req, base, resp.StatusCode) {
		return false
	}
	if !fetchedElsewhere(req, resp) || resp.StatusCode == http.StatusNoContent {
		return true
	}
	// Any page can answer a GET with 200, a login page for one. Only the kind of
	// answer the description promises is taken for the result of the change.
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return kind == "application/json"
}

// fetchedElsewhere reports whether resp answers the GET that a 303 turned the
// write into. The write itself may have been carried out before.
func fetchedElsewhere(req *http.Request, resp *http.Response) bool {
	return resp.Request != nil && resp.Request.Method != req.Method
}

// followRedirect is the CheckRedirect of the client. By itself net/http follows
// 301, 302, 303, 307 and 308, and turns every write into a GET without a body
// after 301, 302 and 303, which then succeeds although nothing was written.
//
// For 303 that GET is the standard's way to fetch the result of the write. For 301
// and 302 it allows a client to send the write itself to the other address, or, for
// POST only and out of custom, a GET. Servers mean either "not here" or "done, look
// there" by them. Sending the write again could order something twice, and the GET
// proves nothing, so the 301 or 302 is returned as the last answer.
func followRedirect(next *http.Request, via []*http.Request) error {
	if len(via) >= 10 { // the limit of net/http, which this function replaces
		return errors.New("stopped after 10 redirects")
	}
	turnedIntoGet := next.Method != via[len(via)-1].Method
	if turnedIntoGet && next.Response.StatusCode != http.StatusSeeOther {
		return http.ErrUseLastResponse
	}
	return nil
}
