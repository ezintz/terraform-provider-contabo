package fakeapi

import (
	"fmt"
	"net/http"
	"strings"
)

// auditState holds the audit logs by the path they are read from, for example
// "/v1/tags/audits". All of Contabo's audit logs have the same shape apart
// from the fields that name the object an entry is about.
type auditState struct {
	byPath map[string][]map[string]any
}

// auditPaths are the 17 audit logs of the API.
var auditPaths = []string{
	"/v1/compute/images/audits",
	"/v1/compute/instances/actions/audits",
	"/v1/compute/instances/audits",
	"/v1/compute/snapshots/audits",
	"/v1/dns/records/audits",
	"/v1/dns/zones/audits",
	"/v1/domains/audits",
	"/v1/domains/handles/audits",
	"/v1/firewalls/audits",
	"/v1/object-storages/audits",
	"/v1/private-networks/audits",
	"/v1/roles/audits",
	"/v1/secrets/audits",
	"/v1/tags/assignments/audits",
	"/v1/tags/audits",
	"/v1/users/audits",
	"/v1/vips/audits",
}

// AddAudit appends an entry to the audit log read from path. about holds the
// fields that name the object, under the names Contabo uses, for example
// {"tagId": 7}. action is CREATED, UPDATED or DELETED.
func (s *Server) AddAudit(path, action string, about map[string]any, changes map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addAudit(path, action, about, changes)
}

func (s *Server) addAudit(path, action string, about map[string]any, changes map[string]any) {
	if _, known := s.audits.byPath[path]; !known {
		s.t.Fatalf("fake Contabo: %s is not an audit log", path)
	}
	id := s.newID()
	entry := map[string]any{
		"id":         id,
		"action":     action,
		"timestamp":  now.Format("2006-01-02T15:04:05.000Z"),
		"tenantId":   tenantID,
		"customerId": customerID,
		"changedBy":  "c8a43f6e-0c7b-4b9a-9e0a-4f1f6f0b7d11",
		"username":   APIUser,
		"requestId":  fmt.Sprintf("00000000-0000-4000-8000-%012d", id),
		"traceId":    fmt.Sprintf("trace-%d", id),
	}
	if changes != nil {
		entry["changes"] = changes
	}
	// about can also replace a field above, such as the time.
	for field, value := range about {
		entry[field] = value
	}
	s.audits.byPath[path] = append(s.audits.byPath[path], entry)
}

func (s *Server) auditRoutes() {
	s.audits.byPath = map[string][]map[string]any{}
	for _, path := range auditPaths {
		s.audits.byPath[path] = nil
		s.mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			found := []map[string]any{}
		entries:
			for _, entry := range s.audits.byPath[path] {
				for name, values := range r.URL.Query() {
					switch name {
					case "page", "size", "orderBy":
					case "startDate":
						if day(entry) < values[0] {
							continue entries
						}
					case "endDate":
						if day(entry) > values[0] {
							continue entries
						}
					default:
						// Every other parameter names a field of the entry.
						if fmt.Sprint(entry[name]) != values[0] {
							continue entries
						}
					}
				}
				found = append(found, entry)
			}
			writeJSON(w, http.StatusOK, paged(s, r, found))
		})
	}
}

func day(entry map[string]any) string {
	timestamp, _ := entry["timestamp"].(string)
	date, _, _ := strings.Cut(timestamp, "T")
	return date
}
