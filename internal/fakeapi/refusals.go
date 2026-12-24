package fakeapi

import (
	"maps"
	"net/http"
	"slices"
)

// refusals are the operations a test makes Contabo refuse, by operationId.
type refusals struct {
	now map[string]bool
	// after holds the operations that are refused as soon as the one they are
	// filed under has been accepted.
	after map[string][]string
	// astray holds the operations that get an answer the description does not
	// have, and that status.
	astray map[string]int
	// carriedOut marks those of astray that are done all the same.
	carriedOut map[string]bool
	count      int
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

// Misanswer makes an operation answer with a status that its description does not
// have, without a body, and do nothing: what a proxy in between could send. What
// RefuseAfter filed under the operation starts as if it had been accepted.
func (s *Server) Misanswer(operation string, status int) {
	s.mustKnow(operation)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusals.astray[operation] = status
}

// Misreport does what Misanswer does, except that the operation is carried out.
func (s *Server) Misreport(operation string, status int) {
	s.Misanswer(operation, status)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusals.carriedOut[operation] = true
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
	s.refusals = refusals{now: map[string]bool{}, after: map[string][]string{}, astray: map[string]int{}, carriedOut: map[string]bool{}}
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
