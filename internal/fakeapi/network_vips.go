package fakeapi

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type vip struct{ contabo.VipResponse }

// AddVIP books an address that is on no server.
func (s *Server) AddVIP(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kind := contabo.VipResponseTypeAdditional
	network := netip.PrefixFrom(netip.MustParseAddr(ip), 24).Masked()
	start := strings.TrimSuffix(network.Addr().String(), "0")
	v := &vip{contabo.VipResponse{
		VipId: fmt.Sprintf("a846c6cc-731c-45dc-b653-%012d", s.newID()), Type: &kind, IpVersion: contabo.VipResponseIpVersionV4,
		DataCenter: "European Union 2", Region: "EU", TenantId: tenantID, CustomerId: customerID,
		V4: &contabo.IpV4{Ip: ip, NetmaskCidr: 24, Net: network.String(), Gateway: start + "1", Broadcast: start + "255"},
	}}
	v.putOn(contabo.VipResponseResourceTypeNull, 0)
	s.network.vips[ip] = v
}

// RemoveVIP gives an address back, as a cancellation would.
func (s *Server) RemoveVIP(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.network.vips, ip)
}

// AssignVIP puts an address on a server behind the provider's back; number 0
// takes it off.
func (s *Server) AssignVIP(ip string, instanceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kind := contabo.VipResponseResourceTypeInstances
	if instanceID == 0 {
		kind = contabo.VipResponseResourceTypeNull
	}
	s.network.vips[ip].putOn(kind, instanceID)
}

// VIPServer returns the number of the server an address is on, empty for none.
func (s *Server) VIPServer(ip string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.network.vips[ip].ResourceId
}

func (v *vip) putOn(kind contabo.VipResponseResourceType, id int64) {
	v.ResourceType = &kind
	if kind == contabo.VipResponseResourceTypeNull {
		v.ResourceId, v.ResourceName, v.ResourceDisplayName = "", "", ""
		return
	}
	v.ResourceId = strconv.FormatInt(id, 10)
	v.ResourceName = "vmi" + v.ResourceId
	v.ResourceDisplayName = "Server " + v.ResourceId
}

func (s *Server) vipRoutes() {
	withVIP := func(handle func(w http.ResponseWriter, r *http.Request, v *vip)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			v, ok := s.network.vips[r.PathValue("ip")]
			if !ok {
				notFound(w, "VIP", r.PathValue("ip"))
				return
			}
			handle(w, r, v)
		}
	}

	s.mux.HandleFunc("GET /v1/vips", func(w http.ResponseWriter, r *http.Request) {
		var found []contabo.VipResponse
		for _, v := range sortedValues(s.network.vips) {
			ips := r.URL.Query().Get("ips")
			if (ips == "" || slices.Contains(strings.Split(ips, ","), v.V4.Ip)) &&
				fits(r, "type", string(*v.Type)) && fits(r, "resourceId", v.ResourceId) && fits(r, "resourceType", string(*v.ResourceType)) &&
				fits(r, "resourceName", v.ResourceName) && fits(r, "resourceDisplayName", v.ResourceDisplayName) &&
				fits(r, "dataCenter", v.DataCenter) && fits(r, "region", v.Region) {
				found = append(found, v.VipResponse)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("GET /v1/vips/{ip}", withVIP(func(w http.ResponseWriter, r *http.Request, v *vip) {
		writeJSON(w, http.StatusOK, wrapped(r, v.VipResponse))
	}))

	s.mux.HandleFunc("POST /v1/vips/{ip}/{resourceType}/{resourceId}", withVIP(func(w http.ResponseWriter, r *http.Request, v *vip) {
		v.putOn(contabo.VipResponseResourceType(r.PathValue("resourceType")), pathInt(r, "resourceId"))
		writeJSON(w, http.StatusOK, wrapped(r, v.VipResponse))
	}))

	s.mux.HandleFunc("DELETE /v1/vips/{ip}/{resourceType}/{resourceId}", withVIP(func(w http.ResponseWriter, r *http.Request, v *vip) {
		if v.ResourceId != r.PathValue("resourceId") {
			notFound(w, "Assignment", r.PathValue("resourceId"))
			return
		}
		v.putOn(contabo.VipResponseResourceTypeNull, 0)
		w.WriteHeader(http.StatusNoContent)
	}))
}
