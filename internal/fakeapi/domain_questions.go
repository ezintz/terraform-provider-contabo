package fakeapi

import (
	"net/http"
	"strconv"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

func domainRequirementsFR() contabo.DomainTldContactRequirementsResponse {
	return contabo.DomainTldContactRequirementsResponse{
		TenantId: tenantID, CustomerId: customerID, Tld: "fr",
		Roles: []contabo.DomainTldContactRoleResponse{{Role: "registrant", Min: 1, Max: 1}, {Role: "tech", Min: 1, Max: 3}},
		Attributes: []contabo.DomainTldContactAttributeResponse{{
			Key: "AFNIC_PM_LEGAL_STATUS", Type: "enum", Required: true, Values: []string{"company", "association", "other"},
			Roles:      []string{"registrant"},
			Conditions: []contabo.DomainTldAttributeConditionResponse{{Field: "AFNIC_CONTACT_TYPE", Operator: "equals", Values: []string{"PM"}}},
		}},
		LocalPresence: &contabo.DomainTldLocalPresenceResponse{
			Required: true, Roles: []string{"registrant"}, Requirements: []string{"physical_address"},
			EligibleCountries: []string{"DE", "FR"}, Exemptions: []contabo.DomainTldAttributeConditionResponse{},
		},
	}
}

func domainRequirementsIT() contabo.DomainTldContactRequirementsResponse {
	r := domainRequirementsFR()
	r.Tld, r.Attributes = "it", []contabo.DomainTldContactAttributeResponse{}
	return r
}

func (s *Server) domainQuestionRoutes() {
	// data is written out by hand and not by wrapped, which leaves the list
	// out when it is empty.
	list := func(w http.ResponseWriter, r *http.Request, data any) {
		writeJSON(w, http.StatusOK, map[string]any{"data": data, "_links": map[string]string{"self": r.URL.Path}})
	}

	s.mux.HandleFunc("GET /v1/domains/pending-actions", func(w http.ResponseWriter, r *http.Request) {
		list(w, r, append([]contabo.DomainPendingActionResponse{}, s.domains.pending...))
	})

	s.mux.HandleFunc("GET /v1/domains/suggestions", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		tlds := query["tlds"]
		if len(tlds) == 0 {
			tlds = []string{"com", "net", "org", "info", "de", "at", "ch", "me", "ai"}
		}
		limit, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			limit = 100
		}
		found := []contabo.DomainSuggestion{}
		for _, tld := range tlds[:min(limit, len(tlds))] {
			found = append(found, contabo.DomainSuggestion{
				TenantId: tenantID, CustomerId: customerID, Domain: query.Get("query") + "." + tld,
				Available: true, Premium: query.Get("premium") == "true",
			})
		}
		list(w, r, found)
	})

	s.mux.HandleFunc("GET /v1/domains/tlds/contact-requirements", func(w http.ResponseWriter, r *http.Request) {
		list(w, r, s.domains.requirements)
	})

	s.mux.HandleFunc("GET /v1/domains/tlds/{tld}/contact-requirements", func(w http.ResponseWriter, r *http.Request) {
		tld := r.PathValue("tld")
		for _, known := range s.domains.requirements {
			if known.Tld == tld {
				writeJSON(w, http.StatusOK, wrapped(r, known))
				return
			}
		}
		if tld != "com" {
			notFound(w, "TLD", tld)
			return
		}
		// A top-level domain that is sold but asks for nothing special.
		writeJSON(w, http.StatusOK, wrapped(r, contabo.DomainTldContactRequirementsResponse{
			TenantId: tenantID, CustomerId: customerID, Tld: tld,
			Roles:      []contabo.DomainTldContactRoleResponse{{Role: "registrant", Min: 1, Max: 1}},
			Attributes: []contabo.DomainTldContactAttributeResponse{},
		}))
	})

	s.mux.HandleFunc("POST /v1/registries-domains/{domain}/check-availability", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("domain")
		if _, taken := s.domains.byName[name]; taken || s.domains.unavailable[name] {
			notFound(w, "Free domain", name)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
