package fakeapi

import "net/http"

// refusals are the operations a test makes Contabo refuse, by operationId.
type refusals struct {
	now map[string]bool
	// after holds the operations that are refused as soon as the one they are
	// filed under has been accepted.
	after map[string][]string
	count int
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

// Accept ends every refusal and reports how many calls were refused since the
// last Accept.
func (s *Server) Accept() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	refused := s.refusals.count
	s.refusals = refusals{now: map[string]bool{}, after: map[string][]string{}}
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
