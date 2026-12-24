package fakeapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// instance is a server with the statuses it is still going to pass through:
// each read of the server moves it one status on, and it stays at the last.
type instance struct {
	contabo.InstanceResponse
	next     []contabo.InstanceStatus
	hangs    bool
	busy     time.Time         // "installing" until then
	requests map[string]string // last request body by operation id
	ids      map[string]string // its x-request-id
	logged   string            // status the audit log is at during a new installation
}

// Servers.
type instanceState struct {
	unlogged bool // orders leave no trace in the audit log
	byID     map[int64]*instance
	// nextOrder replaces the statuses the next server ordered passes through.
	nextOrder []contabo.InstanceStatus
	traceless bool
	// installsFor is how long a new installation shows, by the clock and not by
	// the number of looks.
	installsFor time.Duration
}

// endOfTerm is the day every cancelled server of the stand-in ends at.
var endOfTerm = contabo.Day{Time: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)}

func (s *Server) newInstance(displayName string) *instance {
	id := s.newID()
	image, user := "afecbb85-e2fc-46f0-9684-b46b1faf00bb", contabo.InstanceResponseDefaultUserAdmin
	i := &instance{
		requests: map[string]string{},
		ids:      map[string]string{},
		InstanceResponse: contabo.InstanceResponse{
			InstanceId: id, Name: fmt.Sprintf("vmd%d", id), DisplayName: displayName,
			TenantId: tenantID, CustomerId: customerID,
			AddOns: []contabo.AddOnResponse{}, AdditionalIps: []contabo.AdditionalIp{}, SshKeys: []int64{},
			DataCenter: "European Union 1", Region: "EU", RegionName: "European Union",
			ProductId: "V153", ProductName: "Cloud VPS 4", ProductType: contabo.InstanceResponseProductTypeSsd,
			ImageId: &image, DefaultUser: &user, OsType: "Linux",
			RamMb: 8192, CpuCores: 4, DiskMb: 102400, MacAddress: "00:50:56:00:00:01",
			CreatedDate: now, Status: contabo.InstanceStatusRunning,
			VHostId: 73395, VHostNumber: 1001, VHostName: "m1001",
			IpConfig: contabo.IpConfig2{
				V4: contabo.IpV43{Ip: "192.0.2.10", NetmaskCidr: 24, Gateway: "192.0.2.1"},
				V6: contabo.IpV6{Ip: "2001:db8::10", NetmaskCidr: 64, Gateway: "fe80::1"},
			},
		},
	}
	s.instances.byID[id] = i
	return i
}

// AddInstance puts a running server in place as if it had been ordered in the
// customer panel.
func (s *Server) AddInstance(displayName string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newInstance(displayName).InstanceId
}

// RemoveInstance takes a server away as Contabo does at the end of its term.
func (s *Server) RemoveInstance(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.instances.byID, id)
}

// ChangeInstance alters a server behind the provider's back.
func (s *Server) ChangeInstance(id int64, change func(*contabo.InstanceResponse)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.instances.byID[id].InstanceResponse)
}

// Instance is what Contabo holds about a server, also after OpenTofu has
// forgotten it.
func (s *Server) Instance(id int64) contabo.InstanceResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.instances.byID[id].InstanceResponse
}

// IgnoreShutdown makes the operating system of a server deaf to the power
// button, so that only a hard stop turns it off.
func (s *Server) IgnoreShutdown(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instances.byID[id].hangs = true
}

// HideOrders keeps orders of servers and add-ons out of the audit log. Contabo does
// not promise an entry for each.
func (s *Server) HideOrders(hidden bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instances.unlogged = hidden
}

// logOrder writes the entry that Contabo has for a new server. That one for an
// add-on looks the same apart from the action has not been seen.
func (s *Server) logOrder(i *instance, action, requestID string, changes map[string]any) {
	if !s.instances.unlogged {
		s.addAudit("/v1/compute/instances/audits", action, map[string]any{"instanceId": i.InstanceId, "requestId": requestID},
			map[string]any{"prev": map[string]any{}, "new": changes})
	}
}

// NextInstancePasses sets the statuses the next server ordered passes through.
func (s *Server) NextInstancePasses(statuses ...contabo.InstanceStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instances.nextOrder = statuses
}

// InstanceRequest is the body the last call of an operation (by operation id)
// carried for a server, or "" when there was none.
func (s *Server) InstanceRequest(id int64, operation string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.instances.byID[id].requests[operation]
}

// InstanceRequestID is the x-request-id of that call.
func (s *Server) InstanceRequestID(id int64, operation string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.instances.byID[id].ids[operation]
}

// HideReinstallations makes every new installation of a server finish before
// anybody looks and keeps it out of the audit log. Contabo was seen to log each one
// at once, but does not promise it.
func (s *Server) HideReinstallations() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instances.traceless = true
}

// ShowReinstallationsFor is HideReinstallations, except that a server reports the
// status "installing" for this long after the call.
func (s *Server) ShowReinstallationsFor(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instances.traceless, s.instances.installsFor = true, d
}

// logInstallation writes what Contabo was seen to write for a new installation: four
// entries under the request id of the call, one for each status. The first two come
// at once.
func (s *Server) logInstallation(i *instance, status string) {
	before := any(i.logged)
	if i.logged == "" {
		before = nil
	}
	s.addAudit("/v1/compute/instances/audits", "UPDATED", map[string]any{
		"instanceId": i.InstanceId, "requestId": i.ids["reinstallInstance"], "timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}, map[string]any{"prev": map[string]any{"status": before}, "new": map[string]any{"status": status}})
	i.logged = status
}

func (s *Server) instanceRoutes() {
	s.instances.byID = map[int64]*instance{}

	// handle registers an operation on one server and keeps its request body.
	handle := func(pattern, operation string, do func(w http.ResponseWriter, r *http.Request, i *instance, body []byte)) {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			i, ok := s.instances.byID[pathInt(r, "instanceId")]
			if !ok {
				notFound(w, "Instance", r.PathValue("instanceId"))
				return
			}
			body, _ := io.ReadAll(r.Body)
			i.requests[operation], i.ids[operation] = string(body), r.Header.Get("x-request-id")
			do(w, r, i, body)
		})
	}

	s.mux.HandleFunc("GET /v1/compute/instances", s.listInstances)
	s.mux.HandleFunc("POST /v1/compute/instances", s.orderInstance)

	handle("GET /v1/compute/instances/{instanceId}", "retrieveInstance", func(w http.ResponseWriter, r *http.Request, i *instance, _ []byte) {
		if len(i.next) > 0 {
			i.Status, i.next = i.next[0], i.next[1:]
			if installing := string(contabo.InstanceStatusInstalling); i.Status == contabo.InstanceStatusInstalling && i.logged == "transferring" {
				s.logInstallation(i, installing)
			} else if i.Status == contabo.InstanceStatusRunning && i.logged == installing {
				s.logInstallation(i, string(i.Status))
			}
		}
		shown := i.InstanceResponse
		if time.Now().Before(i.busy) {
			shown.Status = contabo.InstanceStatusInstalling
		}
		writeJSON(w, http.StatusOK, wrapped(r, shown))
	})

	changed := func(r *http.Request, i *instance) map[string]any {
		return wrapped(r, contabo.PatchInstanceResponseData{
			InstanceId: i.InstanceId, CreatedDate: i.CreatedDate, TenantId: tenantID, CustomerId: customerID,
		})
	}

	handle("PATCH /v1/compute/instances/{instanceId}", "patchInstance", func(w http.ResponseWriter, r *http.Request, i *instance, raw []byte) {
		var body contabo.PatchInstanceRequest
		_ = json.Unmarshal(raw, &body)
		if body.DisplayName != nil {
			i.DisplayName = *body.DisplayName
		}
		writeJSON(w, http.StatusOK, changed(r, i))
	})

	handle("PUT /v1/compute/instances/{instanceId}", "reinstallInstance", func(w http.ResponseWriter, r *http.Request, i *instance, raw []byte) {
		var body contabo.ReinstallInstanceRequest
		_ = json.Unmarshal(raw, &body)
		i.install(&body.ImageId, body.SshKeys, (*string)(body.DefaultUser), body.ApplicationId)
		// The old status is still reported at first, which a provider that
		// takes the first "running" for the end of the installation falls for.
		i.next = []contabo.InstanceStatus{i.Status, contabo.InstanceStatusInstalling, contabo.InstanceStatusInstalling, contabo.InstanceStatusRunning}
		if s.instances.traceless {
			i.Status, i.next, i.busy = contabo.InstanceStatusRunning, nil, time.Now().Add(s.instances.installsFor)
		} else {
			i.logged = ""
			s.logInstallation(i, "reinstalling")
			s.logInstallation(i, "transferring")
		}
		writeJSON(w, http.StatusOK, changed(r, i))
	})

	handle("POST /v1/compute/instances/{instanceId}/cancel", "cancelInstance", func(w http.ResponseWriter, r *http.Request, i *instance, _ []byte) {
		if !i.CancelDate.IsZero() {
			writeError(w, http.StatusBadRequest, "Instance is already cancelled")
			return
		}
		i.CancelDate = endOfTerm
		writeJSON(w, http.StatusCreated, wrapped(r, contabo.CancelInstanceResponseData{
			InstanceId: i.InstanceId, CancelDate: i.CancelDate, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	handle("POST /v1/compute/instances/{instanceId}/upgrade", "upgradeInstance", func(w http.ResponseWriter, r *http.Request, i *instance, _ []byte) {
		i.AddOns = append(i.AddOns, contabo.AddOnResponse{Id: 1477, Quantity: 1})
		s.logOrder(i, "UPDATED", r.Header.Get("x-request-id"), map[string]any{"addOns": []int{1477}})
		writeJSON(w, http.StatusOK, changed(r, i))
	})

	handle("GET /v1/compute/instances/{instanceId}/products/available", "retrieveAvailableInstanceProducts", func(w http.ResponseWriter, r *http.Request, i *instance, _ []byte) {
		offer, yes := int64(848), true
		difference := float64(4.02)
		confirmations := []string{"ip_change"}
		writeJSON(w, http.StatusOK, wrapped(r, contabo.InstanceProduct{
			InstanceId: strconv.FormatInt(i.InstanceId, 10), ProductId: "V154", Name: "Cloud VPS 6", Category: "ssd",
			TenantId: tenantID, CustomerId: customerID, RamSizeGb: 12, DiskSizeGb: 200, CpuCores: 6, NetSpeed: 300,
			Snapshots: 2, VsPrice: 4.99, OfferId: &offer, LiveMigrationAvailable: &yes,
			PriceDifferenceWithoutStorageExtension: &difference, RequiredConfirmations: &confirmations,
		}))
	})

	// The region decides whether a server may move: one in "JPN" may not.
	immovable := func(w http.ResponseWriter, i *instance) bool {
		if i.Region != "JPN" {
			return false
		}
		writeJSON(w, http.StatusBadRequest, contabo.CmsErrorsResponse{Errors: []string{"invalid_order_id", "region_locked"}})
		return true
	}
	handle("GET /v1/compute/instances/{instanceId}/regionChange/check", "checkSetNewHost", func(w http.ResponseWriter, _ *http.Request, i *instance, _ []byte) {
		if !immovable(w, i) {
			w.WriteHeader(http.StatusNoContent)
		}
	})
	handle("POST /v1/compute/instances/{instanceId}/regionChange", "requestRegionChange", func(w http.ResponseWriter, r *http.Request, i *instance, _ []byte) {
		if !immovable(w, i) {
			writeJSON(w, http.StatusOK, wrapped(r, contabo.RegionChangeResponseData{TicketNumber: 123456, TenantId: tenantID, CustomerId: customerID}))
		}
	})

	for action, passes := range map[string][]contabo.InstanceStatus{
		"start":         {contabo.InstanceStatusStopped, contabo.InstanceStatusRunning},
		"stop":          {contabo.InstanceStatusRunning, contabo.InstanceStatusStopped},
		"shutdown":      {contabo.InstanceStatusRunning, contabo.InstanceStatusRunning, contabo.InstanceStatusStopped},
		"restart":       {contabo.InstanceStatusRunning},
		"rescue":        {contabo.InstanceStatusRescue},
		"resetPassword": {contabo.InstanceStatusResetPassword, contabo.InstanceStatusRunning},
	} {
		handle("POST /v1/compute/instances/{instanceId}/actions/"+action, action, func(w http.ResponseWriter, r *http.Request, i *instance, _ []byte) {
			if action != "shutdown" || !i.hangs {
				i.next = passes
			}
			writeJSON(w, http.StatusCreated, wrapped(r, contabo.InstanceStartActionResponseData{
				InstanceId: i.InstanceId, Action: action, TenantId: tenantID, CustomerId: customerID,
			}))
		})
	}
}

func (i *instance) install(image *string, keys *[]int64, user, application *string) {
	i.SshKeys, i.ApplicationId = []int64{}, ""
	if image != nil {
		i.ImageId = image
	}
	if keys != nil {
		i.SshKeys = *keys
	}
	if user != nil {
		i.DefaultUser = (*contabo.InstanceResponseDefaultUser)(user)
	}
	if application != nil {
		i.ApplicationId = *application
	}
}

func (s *Server) orderInstance(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body contabo.CreateInstanceRequest
	_ = json.Unmarshal(raw, &body)

	i := s.newInstance("")
	i.requests["createInstance"], i.ids["createInstance"] = string(raw), r.Header.Get("x-request-id")
	s.logOrder(i, "CREATED", r.Header.Get("x-request-id"), map[string]any{"instanceId": i.InstanceId})
	i.install(body.ImageId, body.SshKeys, (*string)(body.DefaultUser), body.ApplicationId)
	if body.DisplayName != nil {
		i.DisplayName = *body.DisplayName
	}
	if body.ProductId != nil {
		i.ProductId = *body.ProductId
	}
	if body.Region != nil {
		i.Region = string(*body.Region)
	}
	i.Status = contabo.InstanceStatusProvisioning
	i.next = []contabo.InstanceStatus{contabo.InstanceStatusProvisioning, contabo.InstanceStatusInstalling, contabo.InstanceStatusInstalling, contabo.InstanceStatusRunning}
	if s.instances.nextOrder != nil {
		i.next, s.instances.nextOrder = s.instances.nextOrder, nil
	}
	writeJSON(w, http.StatusCreated, wrapped(r, contabo.CreateInstanceResponseData{
		InstanceId: i.InstanceId, CreatedDate: i.CreatedDate, ImageId: *i.ImageId, ProductId: i.ProductId,
		Region: i.Region, AddOns: i.AddOns, OsType: i.OsType, Status: i.Status, SshKeys: i.SshKeys,
		TenantId: tenantID, CustomerId: customerID,
	}))
}

func (s *Server) listInstances(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	// oneOf reports whether value is in the comma separated filter, or the
	// filter is not set.
	oneOf := func(filter, value string) bool {
		return !query.Has(filter) || slices.Contains(strings.Split(query.Get(filter), ","), value)
	}
	contains := func(filter string, values ...string) bool {
		return !query.Has(filter) || slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, query.Get(filter)) })
	}
	found := []contabo.InstanceResponse{}
	for _, i := range s.instances.byID {
		addOn := !query.Has("addOnIds") || slices.ContainsFunc(i.AddOns, func(a contabo.AddOnResponse) bool {
			return oneOf("addOnIds", strconv.FormatInt(a.Id, 10))
		})
		if addOn && contains("name", i.Name) && contains("displayName", i.DisplayName) &&
			contains("dataCenter", i.DataCenter) && contains("search", i.Name, i.DisplayName, i.IpConfig.V4.Ip) &&
			oneOf("region", i.Region) && oneOf("instanceIds", strconv.FormatInt(i.InstanceId, 10)) &&
			oneOf("status", string(i.Status)) && oneOf("productIds", i.ProductId) &&
			oneOf("productTypes", string(i.ProductType)) && oneOf("customerId", i.CustomerId) && oneOf("tenantId", string(i.TenantId)) {
			found = append(found, i.InstanceResponse)
		}
	}
	slices.SortFunc(found, func(a, b contabo.InstanceResponse) int { return int(a.InstanceId - b.InstanceId) })
	writeJSON(w, http.StatusOK, paged(s, r, found))
}
