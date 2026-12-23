package fakeapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

var apiPermissions = []contabo.ApiPermissionsResponse{
	{ApiName: "/v1/compute/instances", Actions: []contabo.ApiPermissionsResponseActions{"CREATE", "READ", "UPDATE"}},
	{ApiName: "/v1/compute/snapshots", Actions: []contabo.ApiPermissionsResponseActions{"CREATE", "READ", "UPDATE", "DELETE"}},
	{ApiName: "/v1/tags", Actions: []contabo.ApiPermissionsResponseActions{"CREATE", "READ", "UPDATE", "DELETE"}},
	{ApiName: "/v1/users", Actions: []contabo.ApiPermissionsResponseActions{"CREATE", "READ", "UPDATE", "DELETE"}},
	{ApiName: "/v1/users/audits", Actions: []contabo.ApiPermissionsResponseActions{"READ"}},
}

// rolePermissions turns the permissions of a request into those of an answer,
// which adds the names of the tags. Tags belong to another area, so any id is
// accepted and its name made up.
func rolePermissions(asked []contabo.PermissionRequest) *[]contabo.PermissionResponse {
	permissions := []contabo.PermissionResponse{}
	for _, p := range asked {
		tags := []contabo.ResourcePermissionsResponse{}
		if p.Resources != nil {
			for _, id := range *p.Resources {
				tags = append(tags, contabo.ResourcePermissionsResponse{TagId: id, TagName: fmt.Sprintf("tag-%d", id)})
			}
		}
		permission := contabo.PermissionResponse{ApiName: p.ApiName, Resources: &tags}
		for _, action := range p.Actions {
			permission.Actions = append(permission.Actions, contabo.PermissionResponseActions(action))
		}
		permissions = append(permissions, permission)
	}
	// As Contabo does: when some permissions of a role name tags and others
	// none, those without come back with the tags of one that has some.
	for _, with := range permissions {
		if len(*with.Resources) == 0 {
			continue
		}
		for i := range permissions {
			if len(*permissions[i].Resources) == 0 {
				permissions[i].Resources = with.Resources
			}
		}
		break
	}
	return &permissions
}

// tagsWithAllResources answers as Contabo does when a role for all objects
// names tags, and reports whether it did.
func tagsWithAllResources(w http.ResponseWriter, all bool, asked []contabo.PermissionRequest) bool {
	for _, p := range asked {
		if all && p.Resources != nil && len(*p.Resources) > 0 {
			writeError(w, http.StatusBadRequest, "accessAllResources is set to true, remove resources from all roles permissions")
			return true
		}
	}
	return false
}

func (s *Server) roleRoutes() {
	s.mux.HandleFunc("GET /v1/roles", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var found []role
		for _, candidate := range s.accounts.roles {
			var permissions []contabo.PermissionResponse
			if candidate.Permissions != nil {
				permissions = *candidate.Permissions
			}
			apiName, tagName := query.Get("apiName"), query.Get("tagName")
			if strings.Contains(candidate.Name, query.Get("name")) &&
				(query.Get("type") == "" || candidate.Type == query.Get("type")) &&
				(apiName == "" || slices.ContainsFunc(permissions, func(p contabo.PermissionResponse) bool { return p.ApiName == apiName })) &&
				(tagName == "" || slices.ContainsFunc(permissions, func(p contabo.PermissionResponse) bool {
					return p.Resources != nil && slices.ContainsFunc(*p.Resources, func(t contabo.ResourcePermissionsResponse) bool { return t.TagName == tagName })
				})) {
				found = append(found, candidate)
			}
		}
		slices.SortFunc(found, func(a, b role) int { return int(a.RoleId - b.RoleId) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/roles", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateRoleRequest](r)
		var asked []contabo.PermissionRequest
		if body.Permissions != nil {
			asked = *body.Permissions
		}
		if tagsWithAllResources(w, body.AccessAllResources, asked) {
			return
		}
		created := role{
			RoleId: s.newID(), Name: body.Name, Admin: body.Admin, AccessAllResources: body.AccessAllResources,
			Permissions: rolePermissions(asked), Type: "custom", TenantId: tenantID, CustomerId: customerID,
		}
		s.accounts.roles[created.RoleId] = created
		writeJSON(w, http.StatusCreated, wrapped(r, contabo.CreateRoleResponseData{
			RoleId: created.RoleId, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	// changeable answers the call itself when the role cannot be changed.
	changeable := func(w http.ResponseWriter, id int64) (role, bool) {
		found, ok := s.accounts.roles[id]
		if !ok {
			notFound(w, "Role", id)
			return found, false
		}
		if found.Type == "default" {
			writeError(w, http.StatusForbidden, "Default roles cannot be modified or deleted")
			return found, false
		}
		return found, true
	}

	s.mux.HandleFunc("GET /v1/roles/{roleId}", func(w http.ResponseWriter, r *http.Request) {
		found, ok := s.accounts.roles[pathInt(r, "roleId")]
		if !ok {
			notFound(w, "Role", r.PathValue("roleId"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, found))
	})

	s.mux.HandleFunc("PUT /v1/roles/{roleId}", func(w http.ResponseWriter, r *http.Request) {
		changed, ok := changeable(w, pathInt(r, "roleId"))
		if !ok {
			return
		}
		body := decode[contabo.UpdateRoleRequest](r)
		if body.Permissions != nil && tagsWithAllResources(w, body.AccessAllResources, *body.Permissions) {
			return
		}
		changed.Name, changed.Admin, changed.AccessAllResources = body.Name, body.Admin, body.AccessAllResources
		if body.Permissions != nil {
			changed.Permissions = rolePermissions(*body.Permissions)
		}
		s.accounts.roles[changed.RoleId] = changed
		writeJSON(w, http.StatusOK, wrapped(r))
	})

	s.mux.HandleFunc("DELETE /v1/roles/{roleId}", func(w http.ResponseWriter, r *http.Request) {
		id := pathInt(r, "roleId")
		if _, ok := changeable(w, id); !ok {
			return
		}
		for _, u := range s.accounts.users {
			if slices.ContainsFunc(u.Roles, func(r role) bool { return r.RoleId == id }) {
				writeError(w, http.StatusConflict, "The role is still assigned to a user")
				return
			}
		}
		delete(s.accounts.roles, id)
		w.WriteHeader(http.StatusNoContent)
	})

	s.mux.HandleFunc("GET /v1/roles/api-permissions", func(w http.ResponseWriter, r *http.Request) {
		var found []contabo.ApiPermissionsResponse
		for _, p := range apiPermissions {
			if name := r.URL.Query().Get("apiName"); name == "" || p.ApiName == name {
				found = append(found, p)
			}
		}
		// The description promises no pagination block for this list, alone
		// among the paged ones.
		answer := paged(s, r, found)
		delete(answer, "_pagination")
		writeJSON(w, http.StatusOK, answer)
	})
}
