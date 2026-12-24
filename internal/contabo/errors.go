package contabo

import (
	"errors"
	"fmt"
	"net/http"
)

// APIError is any last answer, after redirects, that the API description does not
// document as the success of the call. Every method of the client returns it as its
// error, so a caller never has to look at the status of a response it was handed.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	RequestID  string // what Contabo's support asks for
	Message    string
	Location   string // where a redirect that was not followed points to
	// FetchedElsewhere says that the call was answered with 303 and StatusCode is
	// what the address named there answered.
	FetchedElsewhere bool
}

func (e *APIError) Error() string {
	status := fmt.Sprintf("%d %s", e.StatusCode, http.StatusText(e.StatusCode))
	text := fmt.Sprintf("Contabo refused %s %s with %s", e.Method, e.Path, status)
	switch {
	case e.FetchedElsewhere:
		text = fmt.Sprintf("the answer to %s %s was 303 See Other, and the address it named for the result answered %s. "+
			"That does not show whether the call was carried out", e.Method, e.Path, status)
	case e.StatusCode < 400:
		text = fmt.Sprintf("the answer to %s %s was %s", e.Method, e.Path, status)
		if e.Location != "" {
			text += " to " + e.Location
		}
		text += ", which Contabo's API description does not document as a success of this call"
		if e.Method != http.MethodGet {
			text += ". It may or may not have been carried out"
		}
	}
	if e.Message != "" {
		text += ": " + e.Message
	}
	return text + " (request id " + e.RequestID + ")"
}

// Undocumented reports whether the answer is no refusal but not the success the
// description documents either.
func (e *APIError) Undocumented() bool {
	return e.StatusCode < 400 || e.FetchedElsewhere
}

// LeavesOpen reports whether the answer says neither that the call was carried out
// nor that it was refused.
func (e *APIError) LeavesOpen() bool {
	return e.Undocumented() || e.StatusCode >= 500
}

// IsNotFound reports whether Contabo answered that the object does not exist,
// which is how a provider learns that something was deleted behind its back.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound && !apiErr.FetchedElsewhere
}
