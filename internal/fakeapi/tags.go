package fakeapi

import (
	"net/http"
	"slices"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type tag = contabo.TagResponse

type tagState struct {
	byID        map[int64]tag
	assignments []assignment // in the order they were made
}

// AddTag puts a tag in place as if it had been made in the customer panel.
func (s *Server) AddTag(name, color string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID()
	s.tags.byID[id] = tag{TagId: id, Name: name, Color: color, TenantId: tenantID, CustomerId: customerID}
	return id
}

// RemoveTag deletes a tag behind the provider's back.
func (s *Server) RemoveTag(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tags.byID, id)
}

func (s *Server) tagRoutes() {
	s.tags.byID = map[int64]tag{}

	s.mux.HandleFunc("GET /v1/tags", func(w http.ResponseWriter, r *http.Request) {
		var found []tag
		for _, t := range s.tags.byID {
			if strings.Contains(t.Name, r.URL.Query().Get("name")) {
				found = append(found, t)
			}
		}
		slices.SortFunc(found, func(a, b tag) int { return int(a.TagId - b.TagId) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/tags", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateTagRequest](r)
		for _, t := range s.tags.byID {
			if t.Name == body.Name {
				writeError(w, http.StatusConflict, "Tag with name "+body.Name+" already exists")
				return
			}
		}
		created := tag{TagId: s.newID(), Name: body.Name, Color: body.Color, TenantId: tenantID, CustomerId: customerID}
		if body.Description != nil {
			created.Description = *body.Description
		}
		s.tags.byID[created.TagId] = created
		writeJSON(w, http.StatusCreated, wrapped(r, contabo.CreateTagResponseData{
			TagId: created.TagId, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	s.mux.HandleFunc("GET /v1/tags/{tagId}", func(w http.ResponseWriter, r *http.Request) {
		t, ok := s.tags.byID[pathInt(r, "tagId")]
		if !ok {
			notFound(w, "Tag", r.PathValue("tagId"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, t))
	})

	s.mux.HandleFunc("PATCH /v1/tags/{tagId}", func(w http.ResponseWriter, r *http.Request) {
		id := pathInt(r, "tagId")
		t, ok := s.tags.byID[id]
		if !ok {
			notFound(w, "Tag", id)
			return
		}
		body := decode[contabo.UpdateTagRequest](r)
		if body.Name != nil {
			t.Name = *body.Name
		}
		if body.Color != nil {
			t.Color = *body.Color
		}
		if body.Description != nil {
			t.Description = *body.Description
		}
		s.tags.byID[id] = t
		writeJSON(w, http.StatusOK, wrapped(r))
	})

	s.mux.HandleFunc("DELETE /v1/tags/{tagId}", func(w http.ResponseWriter, r *http.Request) {
		id := pathInt(r, "tagId")
		if _, ok := s.tags.byID[id]; !ok {
			notFound(w, "Tag", id)
			return
		}
		delete(s.tags.byID, id)
		w.WriteHeader(http.StatusNoContent)
	})

	s.tagAssignmentRoutes()
}
