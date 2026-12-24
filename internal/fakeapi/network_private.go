package fakeapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type privateNetwork struct {
	contabo.PrivateNetworkResponse
	// installing counts down the looks until a server that joined is ready for
	// what its owner has to do next.
	installing map[int64]int
}

// AddPrivateNetwork puts a network in place as if it had been made in the
// customer panel.
func (s *Server) AddPrivateNetwork(name, region string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addPrivateNetwork(name, "", region).PrivateNetworkId
}

// RemovePrivateNetwork deletes a network behind the provider's back.
func (s *Server) RemovePrivateNetwork(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.network.networks, id)
}

// AssignPrivateNetwork adds a server that is ready to use, behind the
// provider's back.
func (s *Server) AssignPrivateNetwork(id, instanceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.network.networks[id].add(instanceID, contabo.InstancesStatusOk)
}

// UnassignPrivateNetwork takes a server out behind the provider's back.
func (s *Server) UnassignPrivateNetwork(id, instanceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.network.networks[id].drop(instanceID)
}

func (s *Server) addPrivateNetwork(name, description, region string) *privateNetwork {
	regionName := region
	if region == "EU" {
		regionName = "European Union"
	}
	n := &privateNetwork{installing: map[int64]int{}, PrivateNetworkResponse: contabo.PrivateNetworkResponse{
		PrivateNetworkId: s.newID(), Name: name, Description: description,
		Region: region, RegionName: regionName, DataCenter: regionName + " 1",
		Cidr: "10.0.0.0/22", AvailableIps: 1022, Instances: []contabo.Instances{},
		CreatedDate: now, TenantId: tenantID, CustomerId: customerID,
	}}
	s.network.networks[n.PrivateNetworkId] = n
	return n
}

func (n *privateNetwork) at(instanceID int64) int {
	return slices.IndexFunc(n.Instances, func(i contabo.Instances) bool { return i.InstanceId == instanceID })
}

func (n *privateNetwork) add(instanceID int64, status contabo.InstancesStatus) {
	number := strconv.FormatInt(instanceID, 10)
	n.Instances = append(n.Instances, contabo.Instances{
		InstanceId: instanceID, DisplayName: "Server " + number, Name: "vmi" + number, ProductId: "V1", Status: status,
		PrivateIpConfig: contabo.PrivateIpConfig{V4: []contabo.IpV41{{
			Ip: fmt.Sprintf("10.0.0.%d", len(n.Instances)+2), NetmaskCidr: 22, Gateway: "10.0.0.1",
		}}},
		IpConfig: contabo.IpConfig{
			V4: contabo.IpV41{Ip: "203.0.113.7", NetmaskCidr: 24, Gateway: "203.0.113.1"},
			V6: contabo.IpV6{Ip: "2001:db8::7", NetmaskCidr: 64, Gateway: "fe80::1"},
		},
	})
	n.AvailableIps--
}

func (n *privateNetwork) drop(instanceID int64) {
	n.Instances = slices.DeleteFunc(n.Instances, func(i contabo.Instances) bool { return i.InstanceId == instanceID })
	delete(n.installing, instanceID)
	n.AvailableIps++
}

// lookAtPrivateNetwork moves installations on by one step. The first private network of a
// server asks for a reinstallation, every further one for a restart.
func (s *Server) lookAtPrivateNetwork(n *privateNetwork) {
	for id := range n.installing {
		if n.installing[id]--; n.installing[id] > 0 {
			continue
		}
		delete(n.installing, id)
		server := &n.Instances[n.at(id)]
		server.Status = contabo.InstancesStatusReinstall
		for _, other := range s.network.networks {
			if other != n && other.at(id) >= 0 {
				server.Status = contabo.InstancesStatusRestart
			}
		}
		if s.network.brokenServers[id] {
			message := "The host does not answer"
			server.Status, server.ErrorMessage = contabo.InstancesStatusReinstallationFailed, &message
		}
	}
}

func (s *Server) privateNetworkRoutes() {
	withNetwork := func(handle func(w http.ResponseWriter, r *http.Request, n *privateNetwork)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			n, ok := s.network.networks[pathInt(r, "privateNetworkId")]
			if !ok {
				notFound(w, "PrivateNetwork", r.PathValue("privateNetworkId"))
				return
			}
			handle(w, r, n)
		}
	}
	assignmentLinks := func(r *http.Request) map[string]any {
		return map[string]any{"_links": map[string]string{
			"self":                r.URL.Path,
			"virtualPrivateCloud": "/v1/private-networks/" + r.PathValue("privateNetworkId"),
			"instance":            "/v1/compute/instances/" + r.PathValue("instanceId"),
		}}
	}

	s.mux.HandleFunc("GET /v1/private-networks", func(w http.ResponseWriter, r *http.Request) {
		var found []contabo.PrivateNetworkResponse
		for _, n := range sortedValues(s.network.networks) {
			if fits(r, "name", n.Name) && fits(r, "region", n.Region) && fits(r, "dataCenter", n.DataCenter) &&
				anyServerWanted(r, func(id int64) bool { return n.at(id) >= 0 }) {
				found = append(found, n.PrivateNetworkResponse)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/private-networks", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreatePrivateNetworkRequest](r)
		description, region := "", "EU"
		if body.Description != nil {
			description = *body.Description
		}
		if body.Region != nil {
			region = *body.Region
		}
		writeJSON(w, http.StatusCreated, wrapped(r, s.addPrivateNetwork(body.Name, description, region).PrivateNetworkResponse))
	})

	s.mux.HandleFunc("GET /v1/private-networks/{privateNetworkId}", withNetwork(func(w http.ResponseWriter, r *http.Request, n *privateNetwork) {
		s.lookAtPrivateNetwork(n)
		writeJSON(w, http.StatusOK, wrapped(r, n.PrivateNetworkResponse))
	}))

	s.mux.HandleFunc("PATCH /v1/private-networks/{privateNetworkId}", withNetwork(func(w http.ResponseWriter, r *http.Request, n *privateNetwork) {
		body := decode[contabo.PatchPrivateNetworkRequest](r)
		if body.Name != nil {
			n.Name = *body.Name
		}
		if body.Description != nil {
			n.Description = *body.Description
		}
		writeJSON(w, http.StatusOK, wrapped(r, n.PrivateNetworkResponse))
	}))

	s.mux.HandleFunc("DELETE /v1/private-networks/{privateNetworkId}", withNetwork(func(w http.ResponseWriter, _ *http.Request, n *privateNetwork) {
		delete(s.network.networks, n.PrivateNetworkId)
		w.WriteHeader(http.StatusNoContent)
	}))

	s.mux.HandleFunc("POST /v1/private-networks/{privateNetworkId}/instances/{instanceId}", withNetwork(func(w http.ResponseWriter, r *http.Request, n *privateNetwork) {
		id := pathInt(r, "instanceId")
		if n.at(id) >= 0 {
			writeError(w, http.StatusConflict, "Instance is already assigned to the private network")
			return
		}
		n.add(id, contabo.InstancesStatusInstalling)
		n.installing[id] = workLooks
		writeJSON(w, http.StatusCreated, assignmentLinks(r))
	}))

	s.mux.HandleFunc("DELETE /v1/private-networks/{privateNetworkId}/instances/{instanceId}", withNetwork(func(w http.ResponseWriter, r *http.Request, n *privateNetwork) {
		id := pathInt(r, "instanceId")
		if n.at(id) < 0 {
			notFound(w, "Instance", id)
			return
		}
		n.drop(id)
		writeJSON(w, http.StatusCreated, assignmentLinks(r))
	}))
}
