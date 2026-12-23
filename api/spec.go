// Package api holds Contabo's own description of its HTTP API, downloaded
// unchanged from https://api.contabo.com/api-v1.yaml, and the list of places
// where the real API was seen to answer differently. The client in
// internal/contabo is generated from the corrected description, and the tests
// check requests and answers against it. Only tests and tools import this
// package, so the description is not part of the released plugin.
package api

import _ "embed"

//go:embed contabo-v1.yaml
var Description []byte
