package contabo

import (
	"errors"
	"fmt"
	"net/http"
)

// APIError is any answer from Contabo with a status of 400 or above. Every
// method of the client returns it as its error, so a caller never has to look
// at the status of a response it was handed.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	RequestID  string // what Contabo's support asks for
	Message    string
}

func (e *APIError) Error() string {
	text := fmt.Sprintf("Contabo refused %s %s with %d %s", e.Method, e.Path, e.StatusCode, http.StatusText(e.StatusCode))
	if e.Message != "" {
		text += ": " + e.Message
	}
	return text + " (request id " + e.RequestID + ")"
}

// IsNotFound reports whether Contabo answered that the object does not exist,
// which is how a provider learns that something was deleted behind its back.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}
