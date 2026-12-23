package fakeapi

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// Domain registrations and contact handles.
type domainState struct {
	handles      map[string]contabo.HandleResponse
	byName       map[string]*registration
	pending      []contabo.DomainPendingActionResponse
	orders       map[string]contabo.DomainCreateRequest
	refused      map[string]string // domain -> why its registration will fail
	commands     []string
	workLooks    int // how often a new order is read as "processing"
	authCodes    int
	unavailable  map[string]bool
	lookups      map[string]contabo.DomainDnsSecLookupResponse
	requirements []contabo.DomainTldContactRequirementsResponse
}

type registration struct {
	contabo.DomainResponse
	// looks is how many more times the domain is read as "processing" before
	// it takes the status in next.
	looks int
	next  contabo.DomainResponseStatus
}

// AddDomainHandle puts a contact in place as if it had been made in the
// customer panel.
func (s *Server) AddDomainHandle(firstName, lastName string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addHandle(contabo.HandleResponse{
		HandleType: contabo.HandleResponseHandleTypePerson, FirstName: firstName, LastName: lastName,
		Email: "contact@example.com", Gender: contabo.HandleResponseGenderNa,
		Address: contabo.HandleAddress{Street: "Main Street", StreetNumber: "1", City: "Munich", Country: "DE", ZipCode: "80331"},
		Phone:   contabo.HandlePhone{Prefix: "+49", Number: "891234567"},
	})
}

// RemoveDomainHandle deletes a contact behind the provider's back.
func (s *Server) RemoveDomainHandle(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.domains.handles, id)
}

// AddDomain puts a registered domain in place.
func (s *Server) AddDomain(name, handleID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addDomain(name, contabo.DomainHandles{Owner: handleID, Admin: handleID, Tech: handleID, Zone: handleID},
		[]string{"ns1.contabo.net", "ns2.contabo.net"})
}

// RemoveDomain makes a domain disappear from the account.
func (s *Server) RemoveDomain(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.domains.byName, name)
}

// ChangeDomain changes a domain behind the provider's back.
func (s *Server) ChangeDomain(name string, change func(*contabo.DomainResponse)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.domains.byName[name].DomainResponse)
}

// Domain returns a domain as Contabo has it, or nil.
func (s *Server) Domain(name string) *contabo.DomainResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.domains.byName[name]
	if !ok {
		return nil
	}
	found := d.DomainResponse
	return &found
}

// DomainOrder returns the order a domain was registered or transferred with.
func (s *Server) DomainOrder(name string) contabo.DomainCreateRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.domains.orders[name]
}

// FailDomainOrder lets an order for the domain be accepted and then fail at
// the registry.
func (s *Server) FailDomainOrder(name, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domains.refused[name] = reason
}

// SlowDomainOrders sets how often a domain ordered from now on is read as
// "processing" before the order is done.
func (s *Server) SlowDomainOrders(looks int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domains.workLooks = looks
}

// MakeDomainUnavailable lets the domain be taken by somebody else.
func (s *Server) MakeDomainUnavailable(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domains.unavailable[name] = true
}

// AddPendingTransferOut lets another registrar ask for the domain.
func (s *Server) AddPendingTransferOut(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domains.pending = append(s.domains.pending, contabo.DomainPendingActionResponse{
		TenantId: tenantID, CustomerId: customerID, Domain: name, DomainId: "domain_" + name,
		EventId: "event_" + name, EventType: "OUTBOUND_TRANSFER", CreatedOn: now,
	})
}

// PublishDNSSECKeys sets what the name servers of a domain answer.
func (s *Server) PublishDNSSECKeys(answer contabo.DomainDnsSecLookupResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answer.TenantId, answer.CustomerId = tenantID, customerID
	s.domains.lookups[answer.Domain] = answer
}

// DomainCommands lists the commands given to domains, oldest first, for
// example "cancel example.com (Too expensive / price)".
func (s *Server) DomainCommands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.domains.commands)
}

func (s *Server) addDomain(name string, handles contabo.DomainHandles, nameservers []string) *registration {
	sld, tld, _ := strings.Cut(name, ".")
	d := &registration{DomainResponse: contabo.DomainResponse{
		TenantId: tenantID, CustomerId: customerID, Domain: name,
		DomainDetails: contabo.DomainDetails{Sld: sld, Tld: tld, DomainPuny: name},
		Status:        contabo.DomainResponseStatusReady, Nameservers: nameservers, Handles: handles,
		RegistrationDate: now, RenewalDate: now.AddDate(1, 0, 0), DnssecKeys: []string{},
		// cancelDate and terminationDate stay at the year 1: the description
		// demands a date there even for a domain nobody has cancelled.
	}}
	s.domains.byName[name] = d
	return d
}

func domainHostnames(nameservers []contabo.Nameserver) []string {
	names := []string{}
	for _, ns := range nameservers {
		names = append(names, ns.Hostname...)
	}
	return names
}

func (s *Server) domainRoutes() {
	s.domains = domainState{
		handles: map[string]contabo.HandleResponse{}, byName: map[string]*registration{},
		workLooks: 2, orders: map[string]contabo.DomainCreateRequest{}, refused: map[string]string{},
		unavailable: map[string]bool{}, lookups: map[string]contabo.DomainDnsSecLookupResponse{},
		requirements: []contabo.DomainTldContactRequirementsResponse{
			domainRequirementsFR(), domainRequirementsIT(),
		},
	}
	s.domainHandleRoutes()
	s.domainQuestionRoutes()

	// known looks the domain up and answers 404 when there is none.
	known := func(handler func(http.ResponseWriter, *http.Request, *registration)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			d, ok := s.domains.byName[r.PathValue("domain")]
			if !ok {
				notFound(w, "Domain", r.PathValue("domain"))
				return
			}
			handler(w, r, d)
		}
	}

	s.mux.HandleFunc("GET /v1/domains", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		found := []contabo.DomainResponse{}
		for _, d := range s.domains.byName {
			handle := query.Get("handleId")
			if strings.Contains(d.DomainDetails.Sld, query.Get("sld")) && strings.Contains(d.DomainDetails.Tld, query.Get("tld")) &&
				(query.Get("status") == "" || query.Get("status") == string(d.Status)) &&
				(handle == "" || slices.Contains([]string{d.Handles.Owner, d.Handles.Admin, d.Handles.Tech, d.Handles.Zone}, handle)) {
				found = append(found, d.DomainResponse)
			}
		}
		slices.SortFunc(found, func(a, b contabo.DomainResponse) int { return strings.Compare(a.Domain, b.Domain) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/domains", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.DomainCreateRequest](r)
		if _, taken := s.domains.byName[body.Domain]; taken || s.domains.unavailable[body.Domain] {
			writeError(w, http.StatusConflict, "Domain "+body.Domain+" is not available")
			return
		}
		s.domains.orders[body.Domain] = body
		// While the order is worked on the name servers are not reported yet.
		d := s.addDomain(body.Domain, body.Handles, []string{})
		d.Status, d.looks, d.next = contabo.DomainResponseStatusProcessing, s.domains.workLooks, contabo.DomainResponseStatusReady
		if body.AuthCode != nil {
			d.next = contabo.DomainResponseStatusTransferringIn
		}
		if s.domains.refused[body.Domain] != "" {
			d.next = contabo.DomainResponseStatusError
		}
		writeJSON(w, http.StatusCreated, wrapped(r, d.DomainResponse))
	})

	s.mux.HandleFunc("GET /v1/domains/{domain}", known(func(w http.ResponseWriter, r *http.Request, d *registration) {
		if d.looks > 0 {
			if d.looks--; d.looks == 0 {
				d.Status = d.next
				if len(d.Nameservers) == 0 {
					d.Nameservers = domainHostnames(s.domains.orders[d.Domain].Nameservers)
				}
				if reason := s.domains.refused[d.Domain]; reason != "" {
					code := "PROVIDER_ERROR"
					d.StatusError = &struct {
						Code    *string `json:"code,omitempty"`
						Message *string `json:"message,omitempty"`
					}{&code, &reason}
				}
			}
		}
		writeJSON(w, http.StatusOK, wrapped(r, d.DomainResponse))
	}))

	s.mux.HandleFunc("PATCH /v1/domains/{domain}", known(func(w http.ResponseWriter, r *http.Request, d *registration) {
		if d.Locked {
			writeError(w, http.StatusConflict, "Domain is locked")
			return
		}
		body := decode[contabo.DomainPatchRequest](r)
		if body.Nameservers != nil {
			d.Nameservers = domainHostnames(*body.Nameservers)
		}
		if body.Handles != nil {
			d.Handles = *body.Handles
		}
		d.Status, d.looks, d.next = contabo.DomainResponseStatusProcessing, 1, contabo.DomainResponseStatusReady
		writeJSON(w, http.StatusOK, wrapped(r, d.DomainResponse))
	}))

	s.mux.HandleFunc("POST /v1/domains/{domain}/cancel", known(func(w http.ResponseWriter, r *http.Request, d *registration) {
		if !d.CancelDate.IsZero() {
			writeError(w, http.StatusConflict, "Domain is already cancelled")
			return
		}
		body := decode[contabo.CancelDomainRequest](r)
		d.CancelDate = d.RenewalDate
		if body.CancelDate != nil {
			d.CancelDate = *body.CancelDate
		}
		d.TerminationDate = d.CancelDate
		command := "cancel " + d.Domain
		if body.Reason != nil {
			command += " (" + string(*body.Reason)
			if body.ReasonText != nil {
				command += ": " + *body.ReasonText
			}
			command += ")"
		}
		s.domains.commands = append(s.domains.commands, command)
		writeJSON(w, http.StatusOK, wrapped(r, contabo.DomainCancel{
			TenantId: tenantID, CustomerId: customerID, Domain: d.Domain,
			Sld: d.DomainDetails.Sld, Tld: d.DomainDetails.Tld, CancelDate: d.CancelDate,
		}))
	}))

	s.mux.HandleFunc("POST /v1/domains/{domain}/revoke-cancellation", known(func(w http.ResponseWriter, _ *http.Request, d *registration) {
		if d.CancelDate.IsZero() {
			writeError(w, http.StatusConflict, "Domain is not cancelled")
			return
		}
		d.CancelDate, d.TerminationDate = time.Time{}, time.Time{}
		s.domains.commands = append(s.domains.commands, "revoke cancellation "+d.Domain)
		w.WriteHeader(http.StatusNoContent)
	}))

	transferOut := func(command string, confirmed bool) http.HandlerFunc {
		return known(func(w http.ResponseWriter, _ *http.Request, d *registration) {
			d.TransferOutConfirmation = confirmed
			s.domains.pending = slices.DeleteFunc(s.domains.pending, func(p contabo.DomainPendingActionResponse) bool { return p.Domain == d.Domain })
			s.domains.commands = append(s.domains.commands, command+" "+d.Domain)
			w.WriteHeader(http.StatusNoContent)
		})
	}

	// Go's router refuses "PUT /v1/domains/{domain}/dns-sec" next to "PUT
	// /v1/domains/handles/{handleId}", because /v1/domains/handles/dns-sec fits
	// both. The wider patterns below are allowed; paths that are not in the
	// description never get this far.
	s.mux.HandleFunc("PUT /v1/domains/{domain}/{part}", known(func(w http.ResponseWriter, r *http.Request, d *registration) {
		if d.Locked {
			writeJSON(w, http.StatusConflict, map[string]any{"statusCode": 409, "message": "Domain is locked", "code": "DOMAIN_LOCKED"})
			return
		}
		d.DnssecKeys = decode[contabo.DomainDnsSecKeysRequest](r).DnsSecKeys
		writeJSON(w, http.StatusOK, wrapped(r, d.DomainResponse))
	}))

	revokeTransferOut := transferOut("revoke transfer out", false)
	s.mux.HandleFunc("DELETE /v1/domains/{domain}/{part}", known(func(w http.ResponseWriter, r *http.Request, d *registration) {
		if r.PathValue("part") == "transfer-out" {
			revokeTransferOut(w, r)
			return
		}
		d.DnssecKeys = []string{}
		w.WriteHeader(http.StatusNoContent)
	}))

	s.mux.HandleFunc("GET /v1/domains/{domain}/dns-sec/lookup", known(func(w http.ResponseWriter, r *http.Request, d *registration) {
		answer, ok := s.domains.lookups[d.Domain]
		if !ok {
			answer = contabo.DomainDnsSecLookupResponse{
				TenantId: tenantID, CustomerId: customerID, Domain: d.Domain, Status: contabo.DomainDnsSecLookupResponseStatusNOKEYS,
				Keys: []contabo.DomainDnsSecLookupKeyResponse{}, Nameservers: []contabo.DomainDnsSecLookupNameserverResponse{},
			}
		}
		writeJSON(w, http.StatusOK, wrapped(r, answer))
	}))

	s.mux.HandleFunc("POST /v1/domains/{domain}/generate-auth-code", known(func(w http.ResponseWriter, r *http.Request, d *registration) {
		s.domains.authCodes++
		s.domains.commands = append(s.domains.commands, "auth code "+d.Domain)
		changed, date := true, now
		writeJSON(w, http.StatusOK, wrapped(r, contabo.DomainAuthCodeResponse{
			TenantId: tenantID, CustomerId: customerID, Domain: d.Domain, DomainDetails: d.DomainDetails,
			Status: contabo.DomainAuthCodeResponseStatus(d.Status), Nameservers: d.Nameservers, Handles: d.Handles,
			RegistrationDate: d.RegistrationDate, RenewalDate: d.RenewalDate, DnssecKeys: d.DnssecKeys,
			AuthCode:        "CODE-" + string(rune('0'+s.domains.authCodes)),
			AuthCodeChanged: contabo.ChangedAuthCode{Changed: &changed, Date: &date},
		}))
	}))

	s.mux.HandleFunc("POST /v1/domains/{domain}/transfer-out", transferOut("confirm transfer out", true))
}
