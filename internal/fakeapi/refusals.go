package fakeapi

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
)

// refusals are the operations a test makes Contabo refuse, by operationId.
type refusals struct {
	now map[string]bool
	// after holds the operations that are refused as soon as the one they are
	// filed under has been accepted.
	after map[string][]string
	// astray holds the operations that get an answer the description does not
	// have.
	astray map[string]strayAnswer
	count  int
}

// RefusalMessage is what the stand-in gives as the reason of every refusal a
// test asked for.
const RefusalMessage = "this account may not do that"

// Refuse makes Contabo answer an operation, named by its operationId, with 403
// and do nothing, until Accept is called.
func (s *Server) Refuse(operation string) {
	s.mustKnow(operation)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusals.now[operation] = true
}

// RefuseAfter does what Refuse does, but starts only once another operation has
// been accepted. With it a test can let a change through and refuse the read
// that follows.
func (s *Server) RefuseAfter(accepted, operation string) {
	s.mustKnow(accepted)
	s.mustKnow(operation)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusals.after[accepted] = append(s.refusals.after[accepted], operation)
}

// strayAnswer is an answer the description does not have.
type strayAnswer struct {
	status     int
	carriedOut bool   // the operation is done all the same
	ownBody    bool   // Contabo's own answer, only with another status
	page       string // sent as HTML unless empty
}

// Misanswer makes an operation answer with a status that its description does not
// have, without a body, and do nothing: what a proxy in between could send. What
// RefuseAfter filed under the operation starts as if it had been accepted.
func (s *Server) Misanswer(operation string, status int) {
	s.stray(operation, strayAnswer{status: status})
}

// Misreport does what Misanswer does, except that the operation is carried out.
func (s *Server) Misreport(operation string, status int) {
	s.stray(operation, strayAnswer{status: status, carriedOut: true})
}

// Restate carries an operation out and gives its usual answer under another status.
func (s *Server) Restate(operation string, status int) {
	s.stray(operation, strayAnswer{status: status, carriedOut: true, ownBody: true})
}

// AnswerPage carries an operation out and answers with a page instead of JSON.
func (s *Server) AnswerPage(operation string, status int) {
	s.stray(operation, strayAnswer{status: status, carriedOut: true, page: "<html>Done</html>"})
}

func (s *Server) stray(operation string, answer strayAnswer) {
	s.mustKnow(operation)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusals.astray[operation] = answer
}

// RestateChanges makes every operation but the reads answer with another status of
// success than the documented one.
func (s *Server) RestateChanges() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restateChanges = true
}

// otherSuccess is a status of success other than status.
func otherSuccess(status int) int {
	if status == http.StatusOK {
		return http.StatusCreated
	}
	return http.StatusOK
}

// send writes a stray answer in place of own, the usual one.
func (a strayAnswer) send(w http.ResponseWriter, own *httptest.ResponseRecorder) {
	if a.page != "" {
		w.Header().Set("Content-Type", "text/html")
	}
	if a.ownBody {
		w.Header().Set("Content-Type", own.Header().Get("Content-Type"))
	}
	w.WriteHeader(a.status)
	_, _ = io.WriteString(w, a.page)
	if a.ownBody {
		_, _ = w.Write(own.Body.Bytes())
	}
}

// Refused returns the operations refused so far, also before the last Accept.
func (s *Server) Refused() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Keys(s.refused))
}

// Accept ends every refusal and reports how many calls were refused since the
// last Accept.
func (s *Server) Accept() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	refused := s.refusals.count
	s.refusals = refusals{now: map[string]bool{}, after: map[string][]string{}, astray: map[string]strayAnswer{}}
	return refused
}

// mustKnow keeps a misspelt operation from passing for one that is never
// refused.
func (s *Server) mustKnow(operation string) {
	for _, item := range description.Paths.Map() {
		for _, known := range item.Operations() {
			if known.OperationID == operation {
				return
			}
		}
	}
	s.t.Fatalf("fake Contabo: the API description has no operation %q", operation)
}

// refuse answers a call if a test wants it refused. The caller holds s.mu.
func (s *Server) refuse(w http.ResponseWriter, operation string) bool {
	if !s.refusals.now[operation] {
		return false
	}
	s.refusals.count++
	s.refused[operation] = true
	writeError(w, http.StatusForbidden, RefusalMessage)
	return true
}

// accepted starts the refusals that wait for this operation. The caller holds
// s.mu.
func (s *Server) accepted(operation string) {
	for _, next := range s.refusals.after[operation] {
		s.refusals.now[next] = true
	}
}
