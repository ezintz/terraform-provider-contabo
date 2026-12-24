package contabo

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// operation is what the API description says about one call.
type operation struct {
	id      string
	success int // the only status of a success it documents
}

// operationOf finds the operation req calls. base is the path the API is under.
func operationOf(req *http.Request, base string) (operation, bool) {
	call := strings.Split(req.Method+" "+strings.TrimPrefix(req.URL.EscapedPath(), strings.TrimSuffix(base, "/")), "/")
	var found operation
	best := -1
	for pattern, candidate := range operations {
		if literal := literalParts(strings.Split(pattern, "/"), call); literal > best {
			found, best = candidate, literal
		}
	}
	return found, best >= 0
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
//
// Every 2xx counts. The description names one status per operation, but nobody has
// compared them with the real API, and an order that Contabo accepted must not be
// lost over 200 where it says 201.
func succeeded(req *http.Request, resp *http.Response) bool {
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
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

// prepare makes a success readable for the generated code, which decodes a body
// only under the documented status and a JSON content type, and gives up on the
// whole answer when the body is broken. What a change was answered with must not
// decide whether the change counts, so for a change a body that is no JSON object
// is handed on undecoded, and one that is, is decoded whatever its type says.
// resp.Status keeps the status that was received.
func (t *transport) prepare(req *http.Request, resp *http.Response) {
	called, known := operationOf(req, t.basePath)
	if known && resp.StatusCode != called.success {
		tflog.Warn(req.Context(), "Contabo answered with another success than its API description documents", map[string]any{
			"operation": called.id, "documented_status": called.success, "received_status": resp.StatusCode,
		})
		resp.StatusCode = called.success
	}
	if req.Method == http.MethodGet {
		return
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if err == nil && bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) && json.Valid(body) {
		resp.Header.Set("Content-Type", "application/json")
	} else {
		resp.Header.Del("Content-Type")
	}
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
