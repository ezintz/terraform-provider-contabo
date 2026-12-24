package fakeapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type (
	user    = contabo.UserResponse
	role    = contabo.RoleResponse
	account = contabo.UserSwitchAccount
)

// OwnUserID is the user the provider logs in as: the owner of the account.
const OwnUserID = "00000000-0000-4000-8000-000000000001"

// UserCommand is a call that made Contabo do something for a user without
// leaving anything a later call could read.
type UserCommand struct {
	Operation   string // operationId of the call
	UserID      string
	RedirectURL string
}

type accountState struct {
	users        map[string]user
	roles        map[int64]role
	hasPassword  map[string]bool
	commands     []UserCommand
	accounts     []account
	clientSecret string
	tokens       int // single sign-on tokens and account tokens handed out
}

// fullAccessRole is one of the roles Contabo provides.
const fullAccessRole int64 = 1

// AddUser puts a user in place as if it had been made in the customer panel.
func (s *Server) AddUser(email string, roles ...int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addUser(user{FirstName: "Jane", LastName: "Doe", Email: email, Enabled: true, Locale: "en", Roles: s.rolesByID(roles)})
}

// ChangeUser changes a user behind the provider's back.
func (s *Server) ChangeUser(id string, change func(*contabo.UserResponse)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.accounts.users[id]
	change(&u)
	s.accounts.users[id] = u
}

// RemoveUser deletes a user behind the provider's back.
func (s *Server) RemoveUser(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.accounts.users, id)
}

// SetPassword does what a user does with the link from Contabo's e-mail.
func (s *Server) SetPassword(userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accounts.hasPassword[userID] = true
}

// AddRole puts a role in place as if it had been made in the customer panel.
func (s *Server) AddRole(name string, permissions ...contabo.PermissionResponse) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID()
	permissions = append([]contabo.PermissionResponse{}, permissions...) // null is not allowed in an answer
	s.accounts.roles[id] = role{
		RoleId: id, Name: name, Type: "custom", Permissions: &permissions, TenantId: tenantID, CustomerId: customerID,
	}
	return id
}

// RemoveRole deletes a role behind the provider's back.
func (s *Server) RemoveRole(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.accounts.roles, id)
}

// AddAccount lets the login act for the account of another customer too.
func (s *Server) AddAccount(tenant, customer, email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kind := "business"
	s.accounts.accounts = append(s.accounts.accounts, account{
		UserId: s.newUserID(), TenantId: tenant, CustomerId: customer, Email: email,
		FirstName: "Max", LastName: "Muster", Locale: "de", RoleName: "Support",
		AccountDetails: contabo.AccountDetails{TenantId: &tenant, CustomerId: &customer, Email: &email, Type: &kind},
	})
}

// SetDefaultAccount changes the default behind the provider's back.
func (s *Server) SetDefaultAccount(tenant, customer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setDefaultAccount(tenant, customer)
}

// ClearDefaultAccount leaves the login without a default account.
func (s *Server) ClearDefaultAccount() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.accounts.accounts {
		s.accounts.accounts[i].Default = false
	}
}

// DefaultAccount is the default account as "tenant/customer", or "" when there
// is none.
func (s *Server) DefaultAccount() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.accounts.accounts {
		if a.Default {
			return a.TenantId + "/" + a.CustomerId
		}
	}
	return ""
}

// UserCommands lists the commands received, oldest first.
func (s *Server) UserCommands() []UserCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.accounts.commands)
}

// CurrentClientSecret is the secret the API client has now. The login of the
// stand-in goes on accepting ClientSecret after it was replaced, which the real
// login server will not.
func (s *Server) CurrentClientSecret() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accounts.clientSecret
}

func (s *Server) newUserID() string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", s.newID()) }

func (s *Server) addUser(u user) string {
	u.UserId, u.TenantId, u.CustomerId = s.newUserID(), tenantID, customerID
	s.accounts.users[u.UserId] = u
	return u.UserId
}

func (s *Server) rolesByID(ids []int64) []role {
	roles := []role{}
	for _, id := range ids {
		if r, ok := s.accounts.roles[id]; ok {
			roles = append(roles, r)
		}
	}
	return roles
}

func (s *Server) setDefaultAccount(tenant, customer string) *account {
	i := slices.IndexFunc(s.accounts.accounts, func(a account) bool { return a.TenantId == tenant && a.CustomerId == customer })
	if i < 0 {
		return nil
	}
	for j := range s.accounts.accounts {
		s.accounts.accounts[j].Default = i == j
	}
	return &s.accounts.accounts[i]
}

// passes applies a yes-or-no filter of a list call; an absent one lets
// everything through.
func passes(filter string, value bool) bool {
	return filter == "" || filter == strconv.FormatBool(value)
}

func (s *Server) accountRoutes() {
	nothing := []contabo.PermissionResponse{}
	s.accounts = accountState{
		roles: map[int64]role{fullAccessRole: {
			RoleId: fullAccessRole, Name: "Full Access", Admin: true, AccessAllResources: true, Type: "default",
			Permissions: &nothing, TenantId: tenantID, CustomerId: customerID,
		}},
		hasPassword:  map[string]bool{OwnUserID: true},
		clientSecret: ClientSecret,
	}
	s.accounts.users = map[string]user{OwnUserID: {
		UserId: OwnUserID, FirstName: "Olivia", LastName: "Owner", Email: APIUser, EmailVerified: true,
		Enabled: true, Locale: "en", Owner: true, Roles: s.rolesByID([]int64{fullAccessRole}),
		TenantId: tenantID, CustomerId: customerID,
	}}
	s.accounts.accounts = []account{{
		UserId: OwnUserID, TenantId: tenantID, CustomerId: customerID, FirstName: "Olivia", LastName: "Owner",
		Email: APIUser, Locale: "en", RoleName: "Full Access", Owner: true, Default: true,
	}}
	s.userRoutes()
	s.userCommandRoutes()
	s.roleRoutes()
	s.ownAccountRoutes()
}

func (s *Server) userRoutes() {
	s.mux.HandleFunc("GET /v1/users", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var found []user
		for _, u := range s.accounts.users {
			if strings.Contains(u.Email, query.Get("email")) &&
				strings.Contains(u.FirstName+" "+u.LastName+" "+u.Email, query.Get("search")) &&
				passes(query.Get("enabled"), u.Enabled) && passes(query.Get("owner"), u.Owner) &&
				passes(query.Get("default"), u.UserId == OwnUserID) {
				found = append(found, u)
			}
		}
		slices.SortFunc(found, func(a, b user) int { return strings.Compare(a.UserId, b.UserId) })
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	// knownRoles answers the call itself when one of the roles does not exist.
	knownRoles := func(w http.ResponseWriter, ids *[]int64) ([]role, bool) {
		if ids == nil {
			return []role{}, true
		}
		roles := s.rolesByID(*ids)
		if len(roles) != len(*ids) {
			writeError(w, http.StatusBadRequest, "One of the roles does not exist")
			return nil, false
		}
		return roles, true
	}

	s.mux.HandleFunc("POST /v1/users", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateUserRequest](r)
		for _, u := range s.accounts.users {
			if strings.EqualFold(u.Email, body.Email) {
				writeError(w, http.StatusConflict, "User with email "+body.Email+" already exists")
				return
			}
		}
		roles, ok := knownRoles(w, body.Roles)
		if !ok {
			return
		}
		id := s.addUser(user{
			FirstName: body.FirstName, LastName: body.LastName, Enabled: body.Enabled, Totp: body.Totp,
			// Contabo's login server is a Keycloak, which keeps addresses in
			// lower case.
			Email:            strings.ToLower(body.Email),
			Locale:           contabo.UserResponseLocale(body.Locale),
			Roles:            roles,
			SecondaryEmail:   body.SecondaryEmail != nil && *body.SecondaryEmail,
			SendInvoiceEmail: body.SendInvoiceEmail != nil && *body.SendInvoiceEmail,
		})
		writeJSON(w, http.StatusCreated, wrapped(r, contabo.CreateUserResponseData{UserId: id, TenantId: tenantID, CustomerId: customerID}))
	})

	s.mux.HandleFunc("GET /v1/users/{userId}", func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.accounts.users[r.PathValue("userId")]
		if !ok {
			notFound(w, "User", r.PathValue("userId"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, u))
	})

	s.mux.HandleFunc("PATCH /v1/users/{userId}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("userId")
		u, ok := s.accounts.users[id]
		if !ok {
			notFound(w, "User", id)
			return
		}
		body := decode[contabo.UpdateUserRequest](r)
		if body.Roles != nil {
			if u.Roles, ok = knownRoles(w, body.Roles); !ok {
				return
			}
		}
		if body.FirstName != nil {
			u.FirstName = *body.FirstName
		}
		if body.LastName != nil {
			u.LastName = *body.LastName
		}
		if body.Enabled != nil {
			u.Enabled = *body.Enabled
		}
		if body.Totp != nil {
			u.Totp = *body.Totp
		}
		if body.SecondaryEmail != nil {
			u.SecondaryEmail = *body.SecondaryEmail
			if !u.SecondaryEmail {
				u.SecondaryEmailAddress = nil
			}
		}
		if body.Locale != nil {
			u.Locale = contabo.UserResponseLocale(*body.Locale)
		}
		if body.SendInvoiceEmail != nil {
			if !slices.ContainsFunc(u.Roles, func(r role) bool { return r.RoleId == fullAccessRole }) {
				writeError(w, http.StatusBadRequest, "Invoice emails need the Full Access role")
				return
			}
			u.SendInvoiceEmail = *body.SendInvoiceEmail
		}
		s.accounts.users[id] = u
		writeJSON(w, http.StatusOK, wrapped(r))
	})

	s.mux.HandleFunc("DELETE /v1/users/{userId}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("userId")
		if _, ok := s.accounts.users[id]; !ok {
			notFound(w, "User", id)
			return
		}
		delete(s.accounts.users, id)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) userCommandRoutes() {
	command := func(path, operation string, ownOnly bool) {
		s.mux.HandleFunc("POST /v1/users/{userId}/"+path, func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("userId")
			u, ok := s.accounts.users[id]
			switch {
			case ownOnly && id != OwnUserID:
				writeError(w, http.StatusForbidden, "Forbidden")
				return
			case !ok:
				notFound(w, "User", id)
				return
			case operation == "requestRecoveryCodesReset" && !u.Totp && !u.SecondaryEmail:
				writeError(w, http.StatusUnprocessableEntity, "2FA is not set up for this account")
				return
			}
			s.accounts.commands = append(s.accounts.commands, UserCommand{
				Operation: operation, UserID: id, RedirectURL: r.URL.Query().Get("redirectUrl"),
			})
			w.WriteHeader(http.StatusNoContent)
		})
	}
	command("reset-password", "resetPassword", false)
	command("resend-email-verification", "resendEmailVerification", false)
	command("mail-change-requests", "requestEmailChange", true)
	command("recovery-codes-reset-requests", "requestRecoveryCodesReset", true)
}

func (s *Server) ownAccountRoutes() {
	s.mux.HandleFunc("GET /v1/users/client", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, wrapped(r, contabo.ClientResponse{
			Id: "6cdf5968-f9fe-4192-97c2-f349e813c5e8", ClientId: ClientID, Secret: s.accounts.clientSecret,
			TenantId: tenantID, CustomerId: customerID,
		}))
	})

	s.mux.HandleFunc("PUT /v1/users/client/secret", func(w http.ResponseWriter, r *http.Request) {
		s.accounts.clientSecret = fmt.Sprintf("client-secret-%d", s.newID())
		writeJSON(w, http.StatusOK, wrapped(r, contabo.ClientSecretResponse{
			Secret: s.accounts.clientSecret, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	s.mux.HandleFunc("GET /v1/users/is-password-set", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("userId")
		if id == "" {
			id = OwnUserID
		}
		if _, ok := s.accounts.users[id]; !ok {
			notFound(w, "User", id)
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, contabo.UserIsPasswordSetResponse{
			IsPasswordSet: s.accounts.hasPassword[id], TenantId: tenantID, CustomerId: customerID,
		}))
	})

	s.mux.HandleFunc("POST /v1/users/sso-token", func(w http.ResponseWriter, r *http.Request) {
		s.accounts.tokens++
		token := fmt.Sprintf("sso-%d", s.accounts.tokens)
		writeJSON(w, http.StatusOK, wrapped(r, contabo.SsoTokenResponse{
			SsoToken: token, Url: "https://my.contabo.com/account/sso/" + token, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	s.mux.HandleFunc("GET /v1/me/accounts", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var found []account
		for _, a := range s.accounts.accounts {
			if strings.Contains(a.Email, query.Get("email")) && passes(query.Get("default"), a.Default) {
				found = append(found, a)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/me/action/switchAccount", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.UserSwitchAccountRequest](r)
		if !slices.ContainsFunc(s.accounts.accounts, func(a account) bool {
			return a.TenantId == body.TenantId && a.CustomerId == body.CustomerId
		}) {
			notFound(w, "Account", body.TenantId+"/"+body.CustomerId)
			return
		}
		s.accounts.tokens++
		writeJSON(w, http.StatusOK, wrapped(r, contabo.UserSwitchAccountTokens{
			TenantId: body.TenantId, CustomerId: body.CustomerId,
			Token:        "token-for-" + body.CustomerId + "-" + body.Email,
			RefreshToken: "refresh-for-" + body.CustomerId,
		}))
	})

	s.mux.HandleFunc("PATCH /v1/me/account/{tenantId}/{customerId}", func(w http.ResponseWriter, r *http.Request) {
		tenant, customer := r.PathValue("tenantId"), r.PathValue("customerId")
		if !decode[contabo.UserSwitchAccountDefaultRequest](r).Default {
			writeError(w, http.StatusBadRequest, "One account has to be the default")
			return
		}
		changed := s.setDefaultAccount(tenant, customer)
		if changed == nil {
			notFound(w, "Account", tenant+"/"+customer)
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, *changed))
	})
}
