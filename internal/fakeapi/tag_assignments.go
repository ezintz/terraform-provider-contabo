package fakeapi

import (
	"net/http"
	"slices"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type assignment struct {
	tagID                    int64
	resourceType, resourceID string
}

// AssignTag puts a tag on an object as if it had been done in the customer
// panel.
func (s *Server) AssignTag(tagID int64, resourceType, resourceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tags.assignments = append(s.tags.assignments, assignment{tagID, resourceType, resourceID})
}

// UnassignTag takes a tag off an object behind the provider's back.
func (s *Server) UnassignTag(tagID int64, resourceType, resourceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unassign(assignment{tagID, resourceType, resourceID})
}

func (s *Server) unassign(gone assignment) {
	s.tags.assignments = slices.DeleteFunc(s.tags.assignments, func(a assignment) bool { return a == gone })
}

func (s *Server) assignmentAnswer(a assignment) contabo.AssignmentResponse {
	return contabo.AssignmentResponse{
		TenantId: tenantID, CustomerId: customerID,
		TagId: a.tagID, TagName: s.tags.byID[a.tagID].Name,
		ResourceType: a.resourceType, ResourceId: a.resourceID, ResourceName: "name of " + a.resourceID,
	}
}

func (s *Server) tagAssignmentRoutes() {
	const one = "/v1/tags/{tagId}/assignments/{resourceType}/{resourceId}"
	asked := func(r *http.Request) assignment {
		return assignment{pathInt(r, "tagId"), r.PathValue("resourceType"), r.PathValue("resourceId")}
	}
	// exists also covers a tag that was deleted: what it was put on is
	// forgotten with it.
	exists := func(a assignment) bool {
		_, ok := s.tags.byID[a.tagID]
		return ok && slices.Contains(s.tags.assignments, a)
	}
	links := func(r *http.Request, a assignment) map[string]string {
		return map[string]string{
			"self": r.URL.Path, "tag": "/v1/tags/" + r.PathValue("tagId"),
			"_resource": "/v1/" + a.resourceType + "/" + a.resourceID,
		}
	}

	s.mux.HandleFunc("GET /v1/tags/{tagId}/assignments", func(w http.ResponseWriter, r *http.Request) {
		id := pathInt(r, "tagId")
		if _, ok := s.tags.byID[id]; !ok {
			notFound(w, "Tag", id)
			return
		}
		var found []contabo.AssignmentResponse
		for _, a := range s.tags.assignments {
			if a.tagID == id && strings.Contains(a.resourceType, r.URL.Query().Get("resourceType")) {
				found = append(found, s.assignmentAnswer(a))
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("GET "+one, func(w http.ResponseWriter, r *http.Request) {
		a := asked(r)
		if !exists(a) {
			notFound(w, "Assignment", a.resourceID)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"data": []any{s.assignmentAnswer(a)}, "_links": links(r, a),
		})
	})

	s.mux.HandleFunc("POST "+one, func(w http.ResponseWriter, r *http.Request) {
		a := asked(r)
		if _, ok := s.tags.byID[a.tagID]; !ok {
			notFound(w, "Tag", a.tagID)
			return
		}
		if exists(a) {
			writeError(w, http.StatusConflict, "Assignment already exists")
			return
		}
		s.tags.assignments = append(s.tags.assignments, a)
		writeJSON(w, http.StatusCreated, map[string]any{"_links": links(r, a)})
	})

	s.mux.HandleFunc("DELETE "+one, func(w http.ResponseWriter, r *http.Request) {
		a := asked(r)
		if !exists(a) {
			notFound(w, "Assignment", a.resourceID)
			return
		}
		s.unassign(a)
		w.WriteHeader(http.StatusNoContent)
	})
}
