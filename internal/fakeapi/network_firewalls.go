package fakeapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// workLooks is how many looks at an object it takes until Contabo has finished
// what it does on a server in the background.
const workLooks = 2

type firewall struct {
	contabo.FirewallResponse
	sent    []contabo.FirewallRuleRequest
	servers []*firewallServer
}

type firewallServer struct {
	id      int64
	status  contabo.InstanceStatusRepresentationStatus
	looks   int
	leaving bool
}

type presetRules struct {
	name  string
	macro map[string]any
}

// AddFirewall puts an active firewall in place as if it had been made in the
// customer panel.
func (s *Server) AddFirewall(name string, rules ...contabo.FirewallRuleRequest) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addFirewall(name, "", contabo.FirewallResponseStatusActive, rules).FirewallId
}

// RemoveFirewall deletes a firewall and takes its servers off it, behind the
// provider's back.
func (s *Server) RemoveFirewall(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.network.firewalls, id)
}

// AssignFirewall puts a server on a firewall behind the provider's back.
func (s *Server) AssignFirewall(id string, instanceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.network.firewalls[id]
	f.servers = append(f.servers, &firewallServer{id: instanceID, status: contabo.InstanceStatusRepresentationStatusOk})
}

// UnassignFirewall takes a server off a firewall behind the provider's back.
func (s *Server) UnassignFirewall(id string, instanceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.network.firewalls[id]
	f.servers = slices.DeleteFunc(f.servers, func(server *firewallServer) bool { return server.id == instanceID })
}

// SetFirewallRules changes the rules behind the provider's back.
func (s *Server) SetFirewallRules(id string, rules ...contabo.FirewallRuleRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.network.firewalls[id].setRules(rules)
}

// FirewallRules returns the rules a firewall holds, word for word as they were
// sent.
func (s *Server) FirewallRules(id string) []contabo.FirewallRuleRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.network.firewalls[id].sent)
}

// FirewallServers returns the servers on a firewall.
func (s *Server) FirewallServers(id string) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []int64
	for _, server := range s.network.firewalls[id].servers {
		ids = append(ids, server.id)
	}
	return ids
}

// AddPresetRules adds a set of ready-made rules that opens one TCP port.
func (s *Server) AddPresetRules(name, port string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.network.presets = append(s.network.presets, presetRules{name: name, macro: map[string]any{
		"inbound": []map[string]any{{
			"protocol": "tcp", "destPorts": []string{port}, "action": "accept", "status": "active",
			"srcCidr": map[string]any{"ipv4": []string{}, "ipv6": []string{}},
		}},
	}})
}

func (s *Server) addFirewall(name, description string, status contabo.FirewallResponseStatus, rules []contabo.FirewallRuleRequest) *firewall {
	f := &firewall{FirewallResponse: contabo.FirewallResponse{
		FirewallId: fmt.Sprintf("b943b25a-c8b5-4570-9135-%012d", s.newID()),
		Name:       name, Description: description, Status: status,
		CreatedDate: now, UpdatedDate: now, TenantId: tenantID, CustomerId: customerID,
	}}
	f.setRules(rules)
	s.network.firewalls[f.FirewallId] = f
	return f
}

// setRules stores the rules in the forms that are hardest on the provider and
// still fit the description: "AnyIPv4" is translated to the range it stands
// for, and an empty list of sources is left out.
func (f *firewall) setRules(rules []contabo.FirewallRuleRequest) {
	f.sent = rules
	f.Rules.Inbound = make([]contabo.FirewallRuleResponse, 0, len(rules))
	for _, rule := range rules {
		stored := contabo.FirewallRuleResponse{
			Protocol:  contabo.FirewallRuleResponseProtocol(rule.Protocol),
			DestPorts: rule.DestPorts,
			SrcCidr:   contabo.SrcCidr{Ipv4: translated(rule.SrcCidr.Ipv4), Ipv6: translated(rule.SrcCidr.Ipv6)},
			Action:    contabo.FirewallRuleResponseAction(rule.Action),
			Status:    contabo.FirewallRuleResponseStatus(rule.Status),
		}
		if rule.DisplayName != nil {
			stored.DisplayName = *rule.DisplayName
		}
		f.Rules.Inbound = append(f.Rules.Inbound, stored)
	}
	// Contabo ends every firewall with this rule of its own, in this form
	// (seen on a real account).
	f.Rules.Inbound = append(f.Rules.Inbound, contabo.FirewallRuleResponse{
		DisplayName: "Block all traffic", Action: contabo.FirewallRuleResponseActionDrop,
		Status: contabo.FirewallRuleResponseStatusActive, DestPorts: []string{},
		SrcCidr: contabo.SrcCidr{Ipv4: &[]string{}, Ipv6: &[]string{}},
	})
}

func translated(sources *[]string) *[]string {
	if sources == nil || len(*sources) == 0 {
		return nil
	}
	stored := slices.Clone(*sources)
	for i, source := range stored {
		switch source {
		case "AnyIPv4":
			stored[i] = "0.0.0.0/0"
		case "AnyIPv6":
			stored[i] = "::/0"
		}
	}
	return &stored
}

func (f *firewall) on(instanceID int64) bool {
	return slices.ContainsFunc(f.servers, func(server *firewallServer) bool { return server.id == instanceID })
}

// reapply is what every change of the rules or the status sets off.
func (f *firewall) reapply() {
	for _, server := range f.servers {
		if !server.leaving {
			server.status, server.looks = contabo.InstanceStatusRepresentationStatusProcessing, workLooks
		}
	}
}

// look moves the work in the background on by one step.
func (f *firewall) look(broken map[int64]bool) {
	f.servers = slices.DeleteFunc(f.servers, func(server *firewallServer) bool {
		if server.looks == 0 {
			return false
		}
		if server.looks--; server.looks > 0 {
			return false
		}
		switch {
		case server.leaving && broken[server.id]:
			server.status = contabo.InstanceStatusRepresentationStatusErrorDeleting
		case server.leaving:
			return true
		case broken[server.id]:
			server.status = contabo.InstanceStatusRepresentationStatusErrorProcessing
		default:
			server.status = contabo.InstanceStatusRepresentationStatusOk
		}
		return false
	})
}

func (f *firewall) answer() contabo.FirewallResponse {
	answer := f.FirewallResponse
	answer.InstanceStatus = []contabo.InstanceStatusRepresentation{}
	answer.Instances = []contabo.InstanceDetails{}
	for _, server := range f.servers {
		status := contabo.InstanceStatusRepresentation{InstanceId: server.id, Status: server.status}
		if server.status == contabo.InstanceStatusRepresentationStatusErrorProcessing || server.status == contabo.InstanceStatusRepresentationStatusErrorDeleting {
			message := "The host does not answer"
			status.ErrorMessage = &message
		}
		answer.InstanceStatus = append(answer.InstanceStatus, status)
		answer.Instances = append(answer.Instances, contabo.InstanceDetails{
			InstanceId: server.id, DisplayName: "Server " + strconv.FormatInt(server.id, 10), Name: "vmi" + strconv.FormatInt(server.id, 10),
			ProductId: "V1", RegionSlug: "EU", RegionName: "European Union", DataCenterSlug: "EU2", DataCenterName: "European Union 2",
			IpConfig: contabo.IpConfig1{
				V4: contabo.IpV42{Ip: "203.0.113.7", NetmaskCidr: 24, Gateway: "203.0.113.1"},
				V6: contabo.IpV6{Ip: "2001:db8::7", NetmaskCidr: 64, Gateway: "fe80::1"},
			},
		})
	}
	return answer
}

func (s *Server) firewallRoutes() {
	// withFirewall answers 404 for an unknown firewall before the handler runs.
	withFirewall := func(handle func(w http.ResponseWriter, r *http.Request, f *firewall)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f, ok := s.network.firewalls[r.PathValue("firewallId")]
			if !ok {
				notFound(w, "Firewall", r.PathValue("firewallId"))
				return
			}
			handle(w, r, f)
		}
	}
	assignmentLinks := func(r *http.Request) map[string]any {
		return map[string]any{"_links": map[string]string{
			"self":     r.URL.Path,
			"firewall": "/v1/firewalls/" + r.PathValue("firewallId"),
			"instance": "/v1/compute/instances/" + r.PathValue("instanceId"),
		}}
	}

	s.mux.HandleFunc("GET /v1/firewalls", func(w http.ResponseWriter, r *http.Request) {
		var found []contabo.FirewallResponse
		for _, f := range sortedValues(s.network.firewalls) {
			if fits(r, "name", f.Name) && anyServerWanted(r, f.on) {
				found = append(found, f.answer())
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/firewalls", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateFirewallRequest](r)
		var description string
		if body.Description != nil {
			description = *body.Description
		}
		var rules []contabo.FirewallRuleRequest
		if body.Rules != nil {
			rules = body.Rules.Inbound
		}
		f := s.addFirewall(body.Name, description, contabo.FirewallResponseStatus(body.Status), rules)
		writeJSON(w, http.StatusCreated, wrapped(r, f.answer()))
	})

	s.mux.HandleFunc("GET /v1/firewalls/preset-rules", func(w http.ResponseWriter, r *http.Request) {
		found := []map[string]any{}
		for _, preset := range s.network.presets {
			if fits(r, "name", preset.name) {
				found = append(found, map[string]any{"name": preset.name, "macro": preset.macro})
			}
		}
		// The description lets a caller ask for a page but has no pagination
		// block in the answer, unlike every other list.
		answer := paged(s, r, found)
		delete(answer, "_pagination")
		answer["_links"] = map[string]string{"self": r.URL.Path}
		writeJSON(w, http.StatusOK, answer)
	})

	s.mux.HandleFunc("GET /v1/firewalls/{firewallId}", withFirewall(func(w http.ResponseWriter, r *http.Request, f *firewall) {
		f.look(s.network.brokenServers)
		writeJSON(w, http.StatusOK, wrapped(r, f.answer()))
	}))

	s.mux.HandleFunc("PATCH /v1/firewalls/{firewallId}", withFirewall(func(w http.ResponseWriter, r *http.Request, f *firewall) {
		body := decode[contabo.PatchFirewallRequest](r)
		if body.Name != nil {
			f.Name = *body.Name
		}
		if body.Description != nil {
			f.Description = *body.Description
		}
		if body.Status != nil && string(*body.Status) != string(f.Status) {
			f.Status = contabo.FirewallResponseStatus(*body.Status)
			f.reapply()
		}
		writeJSON(w, http.StatusOK, wrapped(r, f.answer()))
	}))

	s.mux.HandleFunc("PUT /v1/firewalls/{firewallId}", withFirewall(func(w http.ResponseWriter, r *http.Request, f *firewall) {
		var rules []contabo.FirewallRuleRequest
		if body := decode[contabo.PutFirewallRequest](r); body.Rules != nil {
			rules = body.Rules.Inbound
		}
		f.setRules(rules)
		f.reapply()
		writeJSON(w, http.StatusOK, wrapped(r, f.answer()))
	}))

	s.mux.HandleFunc("DELETE /v1/firewalls/{firewallId}", withFirewall(func(w http.ResponseWriter, _ *http.Request, f *firewall) {
		if len(f.servers) > 0 {
			writeError(w, http.StatusConflict, "Firewall has instances attached")
			return
		}
		delete(s.network.firewalls, f.FirewallId)
		w.WriteHeader(http.StatusNoContent)
	}))

	s.mux.HandleFunc("POST /v1/firewalls/{firewallId}/instances/{instanceId}", withFirewall(func(w http.ResponseWriter, r *http.Request, f *firewall) {
		id := pathInt(r, "instanceId")
		if f.on(id) {
			writeError(w, http.StatusConflict, "Instance is already assigned to the firewall")
			return
		}
		f.servers = append(f.servers, &firewallServer{id: id, status: contabo.InstanceStatusRepresentationStatusProcessing, looks: workLooks})
		writeJSON(w, http.StatusCreated, assignmentLinks(r))
	}))

	s.mux.HandleFunc("DELETE /v1/firewalls/{firewallId}/instances/{instanceId}", withFirewall(func(w http.ResponseWriter, r *http.Request, f *firewall) {
		id := pathInt(r, "instanceId")
		at := slices.IndexFunc(f.servers, func(server *firewallServer) bool { return server.id == id })
		if at < 0 {
			notFound(w, "Instance", id)
			return
		}
		server := f.servers[at]
		server.status, server.looks, server.leaving = contabo.InstanceStatusRepresentationStatusDeleting, workLooks, true
		writeJSON(w, http.StatusOK, assignmentLinks(r))
	}))
}
