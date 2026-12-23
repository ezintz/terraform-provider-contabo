package fakeapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

func (s *Server) addHandle(h contabo.HandleResponse) string {
	h.HandleId = fmt.Sprintf("CA%dO1", s.newID())
	h.TenantId, h.CustomerId = tenantID, customerID
	s.domains.handles[h.HandleId] = h
	return h.HandleId
}

func (s *Server) domainHandleRoutes() {
	known := func(handler func(http.ResponseWriter, *http.Request, contabo.HandleResponse)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			h, ok := s.domains.handles[r.PathValue("handleId")]
			if !ok {
				notFound(w, "Handle", r.PathValue("handleId"))
				return
			}
			handler(w, r, h)
		}
	}
	legalStatus := func(kind contabo.HandleResponseHandleType, given *string) *contabo.HandleResponseLegalStatus {
		if kind != contabo.HandleResponseHandleTypeOrganization {
			return nil
		}
		status := contabo.HandleResponseLegalStatus("company")
		if given != nil {
			status = contabo.HandleResponseLegalStatus(*given)
		}
		return &status
	}

	s.mux.HandleFunc("GET /v1/domains/handles", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		found := []contabo.HandleResponse{}
		for _, h := range s.domains.handles {
			name := h.FirstName + " " + h.LastName
			if strings.Contains(name, query.Get("name")) &&
				strings.Contains(h.HandleId+" "+name, query.Get("search")) &&
				strings.Contains(h.FirstName, query.Get("firstName")) && strings.Contains(h.LastName, query.Get("lastName")) &&
				(query.Get("handleType") == "" || query.Get("handleType") == string(h.HandleType)) &&
				(query.Get("countries") == "" || slices.Contains(strings.Split(query.Get("countries"), ","), h.Address.Country)) &&
				(query.Get("showDefaults") != "false" || !h.IsDefault) {
				found = append(found, h)
			}
		}
		slices.SortFunc(found, func(a, b contabo.HandleResponse) int { return strings.Compare(a.HandleId, b.HandleId) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/domains/handles", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.HandleCreateRequest](r)
		h := contabo.HandleResponse{
			HandleType: contabo.HandleResponseHandleType(body.HandleType), Alias: body.Alias,
			FirstName: body.FirstName, LastName: body.LastName, Organization: body.Organization,
			Email: body.Email, Gender: contabo.HandleResponseGender(body.Gender), BirthInfo: body.BirthInfo,
			Address: body.Address, Phone: body.Phone, Fax: body.Fax, NicItEntityType: body.NicItEntityType, Pin: body.Pin,
			SidnLegalForm: body.SidnLegalForm, SidnLegalFormRegNo: body.SidnLegalFormRegNo,
		}
		h.LegalStatus = legalStatus(h.HandleType, (*string)(body.LegalStatus))
		id := s.addHandle(h)
		writeJSON(w, http.StatusCreated, wrapped(r, s.domains.handles[id]))
	})

	s.mux.HandleFunc("GET /v1/domains/handles/{handleId}", known(func(w http.ResponseWriter, r *http.Request, h contabo.HandleResponse) {
		writeJSON(w, http.StatusOK, wrapped(r, h))
	}))

	// A PUT: whatever the request leaves out is cleared.
	s.mux.HandleFunc("PUT /v1/domains/handles/{handleId}", known(func(w http.ResponseWriter, r *http.Request, h contabo.HandleResponse) {
		body := decode[contabo.HandlePatchRequest](r)
		h.Alias, h.Email, h.Gender, h.BirthInfo = body.Alias, body.Email, contabo.HandleResponseGender(body.Gender), body.BirthInfo
		h.Address, h.Phone, h.Fax = body.Address, body.Phone, body.Fax
		h.NicItEntityType, h.Pin, h.SidnLegalForm, h.SidnLegalFormRegNo = body.NicItEntityType, body.Pin, body.SidnLegalForm, body.SidnLegalFormRegNo
		h.LegalStatus = legalStatus(h.HandleType, (*string)(body.LegalStatus))
		s.domains.handles[h.HandleId] = h
		writeJSON(w, http.StatusOK, wrapped(r, h))
	}))

	s.mux.HandleFunc("DELETE /v1/domains/handles/{handleId}", known(func(w http.ResponseWriter, _ *http.Request, h contabo.HandleResponse) {
		delete(s.domains.handles, h.HandleId)
		w.WriteHeader(http.StatusNoContent)
	}))

	s.mux.HandleFunc("PATCH /v1/domains/handles/{handleId}/default", known(func(w http.ResponseWriter, r *http.Request, h contabo.HandleResponse) {
		for id, other := range s.domains.handles {
			other.IsDefault = id == h.HandleId
			s.domains.handles[id] = other
		}
		writeJSON(w, http.StatusOK, wrapped(r, s.domains.handles[h.HandleId]))
	}))
}
