package fakeapi

import (
	"net/http"
	"slices"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type secret = contabo.SecretResponse

type secretState struct {
	byID map[int64]secret
}

// AddSecret puts a secret in place as if it had been made in the customer
// panel. kind is "password" or "ssh".
func (s *Server) AddSecret(name, kind, value string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID()
	s.secrets.byID[id] = secret{
		SecretId: float64(id), Name: name, Type: contabo.SecretResponseType(kind), Value: value,
		CreatedAt: now, UpdatedAt: now, TenantId: tenantID, CustomerId: customerID,
	}
	return id
}

// RemoveSecret deletes a secret behind the provider's back.
func (s *Server) RemoveSecret(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.secrets.byID, id)
}

// SecretValue is what Contabo holds for a secret, which a test cannot learn
// from the state when the value was given as write-only.
func (s *Server) SecretValue(id int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secrets.byID[id].Value
}

func (s *Server) secretRoutes() {
	s.secrets.byID = map[int64]secret{}

	s.mux.HandleFunc("GET /v1/secrets", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var found []secret
		for _, one := range s.secrets.byID {
			if !strings.Contains(one.Name, query.Get("name")) {
				continue
			}
			if kind := query.Get("type"); kind != "" && string(one.Type) != kind {
				continue
			}
			// Contabo's list leaves the values out; only reading one
			// secret returns its value.
			one.Value = ""
			found = append(found, one)
		}
		slices.SortFunc(found, func(a, b secret) int { return int(a.SecretId - b.SecretId) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/secrets", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateSecretRequest](r)
		created := secret{
			SecretId: float64(s.newID()), Name: body.Name, Type: contabo.SecretResponseType(body.Type), Value: body.Value,
			CreatedAt: now, UpdatedAt: now, TenantId: tenantID, CustomerId: customerID,
		}
		s.secrets.byID[int64(created.SecretId)] = created
		writeJSON(w, http.StatusCreated, wrapped(r, created))
	})

	s.mux.HandleFunc("GET /v1/secrets/{secretId}", func(w http.ResponseWriter, r *http.Request) {
		one, ok := s.secrets.byID[pathInt(r, "secretId")]
		if !ok {
			notFound(w, "Secret", r.PathValue("secretId"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, one))
	})

	s.mux.HandleFunc("PATCH /v1/secrets/{secretId}", func(w http.ResponseWriter, r *http.Request) {
		id := pathInt(r, "secretId")
		one, ok := s.secrets.byID[id]
		if !ok {
			notFound(w, "Secret", id)
			return
		}
		body := decode[contabo.UpdateSecretRequest](r)
		if body.Name != nil {
			one.Name = *body.Name
		}
		if body.Value != nil {
			one.Value = *body.Value
		}
		one.UpdatedAt = one.UpdatedAt.Add(1e9)
		s.secrets.byID[id] = one
		writeJSON(w, http.StatusOK, wrapped(r))
	})

	s.mux.HandleFunc("DELETE /v1/secrets/{secretId}", func(w http.ResponseWriter, r *http.Request) {
		id := pathInt(r, "secretId")
		if _, ok := s.secrets.byID[id]; !ok {
			notFound(w, "Secret", id)
			return
		}
		delete(s.secrets.byID, id)
		w.WriteHeader(http.StatusNoContent)
	})
}
