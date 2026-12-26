package fakeapi

import (
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// dnsRecord does not use the generated type, so that an id the generated
// client holds in a type too small is not rounded here in the same way, which
// would hide the fault from the tests.
type dnsRecord struct {
	TenantID   string  `json:"tenantId"`
	CustomerID string  `json:"customerId"`
	RecordID   int64   `json:"recordId"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	TTL        float64 `json:"ttl"`
	Prio       float64 `json:"prio"`
	Data       string  `json:"data"`
	Port       float64 `json:"port"`
	Weight     float64 `json:"weight"`
	Flag       float64 `json:"flag"`
	Tag        string  `json:"tag"`
}

type ptrRecord = contabo.PtrRecordResponse

type dnsState struct {
	zones map[string]map[int64]dnsRecord
	ptrs  map[netip.Addr]ptrRecord

	respell bool
	stuck   map[int64]bool
}

// RespellDNS makes the stand-in return names without their zone, host names
// with a dot at the end and texts in quotes. Contabo does not say which
// spelling it returns, so the provider has to cope with either.
func (s *Server) RespellDNS() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dns.respell = true
}

// AddDNSZone puts an empty zone in place.
func (s *Server) AddDNSZone(zone string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dns.zones[zone] = map[int64]dnsRecord{}
}

// RemoveDNSZone deletes a zone and its records behind the provider's back.
func (s *Server) RemoveDNSZone(zone string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.dns.zones, zone)
}

// AddDNSRecord puts a record in place, in a zone that exists. name is the
// full name.
func (s *Server) AddDNSRecord(zone, name, recordType, data string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newDNSRecordID()
	s.dns.zones[zone][id] = dnsRecord{
		TenantID: tenantID, CustomerID: customerID, RecordID: id,
		Name: name, Type: recordType, TTL: 86400, Data: data,
	}
	return id
}

// RemoveDNSRecord deletes a record behind the provider's back.
func (s *Server) RemoveDNSRecord(zone string, id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.dns.zones[zone], id)
}

// KeepDNSRecord makes deleting several records at once report this one as
// failed, until it is called again with keep false.
func (s *Server) KeepDNSRecord(id int64, keep bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dns.stuck[id] = keep
}

// DNSRecords returns the full names and values of a zone's records, sorted.
func (s *Server) DNSRecords(zone string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	records := []string{}
	for _, record := range s.dns.zones[zone] {
		records = append(records, record.Name+" "+record.Type+" "+record.Data)
	}
	slices.Sort(records)
	return records
}

// AddPTR gives an address a reverse name. Every IPv4 address needs this
// before the provider can change its name, as Contabo gives each one a name.
func (s *Server) AddPTR(ip, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dns.ptrs[netip.MustParseAddr(ip)] = ptrRecord{Ip: ip, Ptr: name, Ttl: 3600, TenantId: tenantID, CustomerId: customerID}
}

// RemovePTR deletes a reverse name behind the provider's back.
func (s *Server) RemovePTR(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.dns.ptrs, netip.MustParseAddr(ip))
}

// PTR returns the reverse name of an address, or nothing if it has none.
func (s *Server) PTR(ip string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dns.ptrs[netip.MustParseAddr(ip)].Ptr
}

// newDNSRecordID returns odd ids above 2^24. A provider that holds ids in a
// type too small, such as a 32-bit float, rounds them to a neighbour and fails
// its tests.
func (s *Server) newDNSRecordID() int64 { return 1<<24 + 2*s.newID() + 1 }

func (s *Server) spelledDNSRecord(zone string, record dnsRecord) dnsRecord {
	if !s.dns.respell {
		return record
	}
	record.Name = strings.TrimSuffix(record.Name, "."+zone)
	switch record.Type {
	case "CNAME", "MX", "SRV":
		record.Data = strings.TrimSuffix(record.Data, ".") + "."
	case "TXT":
		record.Data = strconv.Quote(record.Data)
	}
	return record
}

func number(n *float64) float64 {
	if n == nil {
		return 0
	}
	return *n
}

func (s *Server) dnsRoutes() {
	s.dns = dnsState{
		zones: map[string]map[int64]dnsRecord{},
		ptrs:  map[netip.Addr]ptrRecord{},
		stuck: map[int64]bool{},
	}
	s.dnsZoneRoutes()
	s.dnsRecordRoutes()
	s.ptrRoutes()
}

func (s *Server) dnsZoneRoutes() {
	answer := func(name string) contabo.DnsZoneResponse {
		return contabo.DnsZoneResponse{ZoneName: name, TenantId: tenantID, CustomerId: customerID}
	}

	s.mux.HandleFunc("GET /v1/dns/zones", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		found := []contabo.DnsZoneResponse{}
		for name := range s.dns.zones {
			if strings.Contains(name, query.Get("zoneName")) && ownedBy(r) {
				found = append(found, answer(name))
			}
		}
		slices.SortFunc(found, func(a, b contabo.DnsZoneResponse) int { return strings.Compare(a.ZoneName, b.ZoneName) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/dns/zones", func(w http.ResponseWriter, r *http.Request) {
		name := decode[contabo.CreateDnsZoneRequest](r).ZoneName
		if _, exists := s.dns.zones[name]; exists {
			writeError(w, http.StatusConflict, "Zone "+name+" already exists")
			return
		}
		s.dns.zones[name] = map[int64]dnsRecord{}
		writeJSON(w, http.StatusCreated, wrapped(r, answer(name)))
	})

	// The description declares no schema for this answer, only the words
	// "contains standard DNS Zone attributes", which it also uses for the
	// answer to creating a zone. The same envelope is assumed.
	s.mux.HandleFunc("GET /v1/dns/zones/{zoneName}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("zoneName")
		if _, exists := s.dns.zones[name]; !exists {
			notFound(w, "Zone", name)
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, answer(name)))
	})

	// The description has no word on zones that still hold records. Contabo was
	// seen to refuse them with 422; the text of the message is made up here.
	// Whether records Contabo made itself count as well is not known.
	s.mux.HandleFunc("DELETE /v1/dns/zones/{zoneName}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("zoneName")
		records, exists := s.dns.zones[name]
		if !exists {
			notFound(w, "Zone", name)
			return
		}
		if len(records) > 0 {
			writeError(w, http.StatusUnprocessableEntity, "Zone "+name+" still has records")
			return
		}
		delete(s.dns.zones, name)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) dnsRecordRoutes() {
	inZone := func(handle func(w http.ResponseWriter, r *http.Request, zone string, records map[int64]dnsRecord)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			zone := r.PathValue("zoneName")
			records, exists := s.dns.zones[zone]
			if !exists {
				notFound(w, "Zone", zone)
				return
			}
			handle(w, r, zone, records)
		}
	}

	s.mux.HandleFunc("GET /v1/dns/zones/{zoneName}/records", inZone(func(w http.ResponseWriter, r *http.Request, zone string, records map[int64]dnsRecord) {
		search := r.URL.Query().Get("search")
		found := []dnsRecord{}
		for _, record := range records {
			if strings.Contains(record.Name, search) || strings.Contains(record.Type, search) || strings.Contains(record.Data, search) {
				found = append(found, s.spelledDNSRecord(zone, record))
			}
		}
		slices.SortFunc(found, func(a, b dnsRecord) int { return int(a.RecordID - b.RecordID) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	}))

	s.mux.HandleFunc("POST /v1/dns/zones/{zoneName}/records", inZone(func(w http.ResponseWriter, r *http.Request, zone string, records map[int64]dnsRecord) {
		body := decode[contabo.CreateDnsZoneRecordRequest](r)
		name := zone
		if body.Name != nil && *body.Name != zone {
			name = strings.TrimSuffix(*body.Name, "."+zone) + "." + zone
		}
		for _, other := range records {
			if other.Name == name && (other.Type == "CNAME" || body.Type == "CNAME") {
				writeError(w, http.StatusConflict, "A CNAME cannot stand beside another record of the same name")
				return
			}
		}
		record := dnsRecord{
			TenantID: tenantID, CustomerID: customerID, RecordID: s.newDNSRecordID(),
			Name: name, Type: string(body.Type), TTL: body.Ttl, Prio: body.Prio, Data: body.Data,
			Port: number(body.Port), Weight: number(body.Weight), Flag: number(body.Flag),
		}
		if body.Tag != nil {
			record.Tag = *body.Tag
		}
		records[record.RecordID] = record
		writeJSON(w, http.StatusCreated, wrapped(r, s.spelledDNSRecord(zone, record)))
	}))

	s.mux.HandleFunc("PATCH /v1/dns/zones/{zoneName}/records/{recordId}", inZone(func(w http.ResponseWriter, r *http.Request, zone string, records map[int64]dnsRecord) {
		id := pathInt(r, "recordId")
		record, exists := records[id]
		if !exists {
			notFound(w, "Record", id)
			return
		}
		body := decode[contabo.UpdateDnsZoneRecordRequest](r)
		record.Type, record.TTL, record.Prio, record.Data = string(body.Type), body.Ttl, body.Prio, body.Data
		// As in any PATCH, what is left out stays as it was.
		if body.Port != nil {
			record.Port = *body.Port
		}
		if body.Weight != nil {
			record.Weight = *body.Weight
		}
		if body.Flag != nil {
			record.Flag = *body.Flag
		}
		if body.Tag != nil {
			record.Tag = *body.Tag
		}
		records[id] = record
		writeJSON(w, http.StatusOK, wrapped(r, s.spelledDNSRecord(zone, record)))
	}))

	s.mux.HandleFunc("DELETE /v1/dns/zones/{zoneName}/records/{recordId}", inZone(func(w http.ResponseWriter, r *http.Request, _ string, records map[int64]dnsRecord) {
		id := pathInt(r, "recordId")
		if _, exists := records[id]; !exists {
			notFound(w, "Record", id)
			return
		}
		delete(records, id)
		w.WriteHeader(http.StatusNoContent)
	}))

	s.mux.HandleFunc("DELETE /v1/dns/zones/{zoneName}/records/bulk", inZone(func(w http.ResponseWriter, r *http.Request, _ string, records map[int64]dnsRecord) {
		failed := []int64{}
		for _, id := range decode[contabo.BulkDeleteDnsZoneRecordsRequest](r).RecordIds {
			if _, exists := records[id]; !exists || s.dns.stuck[id] {
				failed = append(failed, id)
				continue
			}
			delete(records, id)
		}
		writeJSON(w, http.StatusOK, wrapped(r, contabo.BulkDeleteResultResponse{TenantId: tenantID, CustomerId: customerID, FailedIds: failed}))
	}))
}

// ownedBy reports whether the account of the stand-in passes the customer and
// tenant filters of a list call.
func ownedBy(r *http.Request) bool {
	customer, tenant := r.URL.Query().Get("customerId"), r.URL.Query().Get("tenantId")
	return (customer == "" || customer == customerID) && (tenant == "" || tenant == tenantID)
}

func (s *Server) ptrRoutes() {
	s.mux.HandleFunc("GET /v1/dns/ptrs", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		ips := query["ips"]
		// The description calls customerId or ips required; Contabo lists
		// every address of the account without either.
		found := []ptrRecord{}
		for ip, record := range s.dns.ptrs {
			asked := len(ips) == 0 || slices.ContainsFunc(ips, func(text string) bool {
				wanted, err := netip.ParseAddr(text)
				return err == nil && wanted == ip
			})
			search := query.Get("search")
			if asked && ownedBy(r) && (strings.Contains(record.Ip, search) || strings.Contains(record.Ptr, search)) {
				found = append(found, record)
			}
		}
		slices.SortFunc(found, func(a, b ptrRecord) int { return strings.Compare(a.Ip, b.Ip) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/dns/ptrs", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreatePtrRecordRequest](r)
		ip, err := netip.ParseAddr(body.Ip)
		if err != nil || !ip.Is6() {
			writeError(w, http.StatusBadRequest, "Only IPv6 can be created")
			return
		}
		if _, exists := s.dns.ptrs[ip]; exists {
			writeError(w, http.StatusConflict, "PTR record for "+body.Ip+" already exists")
			return
		}
		// Written out in full, as in the example of the description, so that
		// the tests cover an address that comes back in another spelling.
		record := ptrRecord{Ip: ip.StringExpanded(), Ptr: body.Ptr, Ttl: body.Ttl, TenantId: tenantID, CustomerId: customerID}
		s.dns.ptrs[ip] = record
		writeJSON(w, http.StatusCreated, wrapped(r, record))
	})

	onPTR := func(handle func(w http.ResponseWriter, r *http.Request, ip netip.Addr, record ptrRecord)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ip, _ := netip.ParseAddr(r.PathValue("ipAddress"))
			record, exists := s.dns.ptrs[ip]
			if !exists {
				notFound(w, "PTR record", r.PathValue("ipAddress"))
				return
			}
			handle(w, r, ip, record)
		}
	}

	s.mux.HandleFunc("GET /v1/dns/ptrs/{ipAddress}", onPTR(func(w http.ResponseWriter, r *http.Request, _ netip.Addr, record ptrRecord) {
		writeJSON(w, http.StatusOK, wrapped(r, record))
	}))

	s.mux.HandleFunc("PUT /v1/dns/ptrs/{ipAddress}", onPTR(func(w http.ResponseWriter, r *http.Request, ip netip.Addr, record ptrRecord) {
		record.Ptr = decode[contabo.UpdatePtrRecordRequest](r).Ptr
		s.dns.ptrs[ip] = record
		w.WriteHeader(http.StatusNoContent)
	}))

	s.mux.HandleFunc("DELETE /v1/dns/ptrs/{ipAddress}", onPTR(func(w http.ResponseWriter, _ *http.Request, ip netip.Addr, _ ptrRecord) {
		if !ip.Is6() {
			writeError(w, http.StatusBadRequest, "Only IPv6 can be deleted")
			return
		}
		delete(s.dns.ptrs, ip)
		w.WriteHeader(http.StatusNoContent)
	}))
}
