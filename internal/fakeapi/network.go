package fakeapi

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Firewalls, private networks and VIP addresses.
type networkState struct {
	firewalls map[string]*firewall
	presets   []presetRules
	networks  map[int64]*privateNetwork
	vips      map[string]*vip

	// brokenServers are those on which Contabo fails to apply a firewall or to
	// install what a private network needs.
	brokenServers map[int64]bool
}

// BreakServer makes everything Contabo has to do on this server fail.
func (s *Server) BreakServer(instanceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.network.brokenServers[instanceID] = true
}

func (s *Server) networkRoutes() {
	s.network = networkState{
		firewalls:     map[string]*firewall{},
		networks:      map[int64]*privateNetwork{},
		vips:          map[string]*vip{},
		brokenServers: map[int64]bool{},
	}
	s.firewallRoutes()
	s.privateNetworkRoutes()
	s.vipRoutes()
}

// sortedValues gives a list call a stable order, which paging needs.
func sortedValues[K int64 | string, V any](objects map[K]V) []V {
	keys := make([]K, 0, len(objects))
	for key := range objects {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	values := make([]V, 0, len(keys))
	for _, key := range keys {
		values = append(values, objects[key])
	}
	return values
}

// fits applies one filter of a list call; an absent filter fits everything.
func fits(r *http.Request, filter, value string) bool {
	wanted := r.URL.Query().Get(filter)
	return wanted == "" || wanted == value
}

func anyServerWanted(r *http.Request, onIt func(instanceID int64) bool) bool {
	wanted := r.URL.Query().Get("instanceIds")
	if wanted == "" {
		return true
	}
	return slices.ContainsFunc(strings.Split(wanted, ","), func(text string) bool {
		id, err := strconv.ParseInt(text, 10, 64)
		return err == nil && onIt(id)
	})
}
