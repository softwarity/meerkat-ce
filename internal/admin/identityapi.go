package admin

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/softwarity/meerkat/internal/store"
)

// The identity API of the internal plane: a service behind the gateway lists
// the accounts and the tenants. Reads only, and only what a service needs to
// name a person or a tenant in its own screens - no password state, no
// privilege, no session.
//
// Off at installation: the list of everybody is not something a pod gets for
// having an address. An infrastructure administrator turns it on and says who
// calls, as for every other door of this plane.

// Where the services read, on the internal plane.
const (
	InternalUsersPath   = "/api/users"
	InternalTenantsPath = "/api/tenants"
)

const identityWhere = "Users, Identity API"

func (a *API) registerIdentityAPI(mux Mux) {
	mux.Handle("GET /api/settings/identity-api", a.domainAdmin(a.getIdentityAPI))
	mux.Handle("PUT /api/settings/identity-api", a.infraAdmin(a.putIdentityAPI))
}

// identityDoor is the identity API on the internal plane.
func (a *API) identityDoor() door {
	return door{scope: store.ScopeIdentity, where: identityWhere,
		access: func(ctx context.Context) store.InternalAccess { return a.st.IdentityAPI(ctx).Access }}
}

// identityOn refuses while the switch is off, whoever calls.
func (a *API) identityOn(next userHandler) userHandler {
	return func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !a.st.IdentityAPI(r.Context()).Enabled {
			writeErr(w, http.StatusForbidden,
				"the identity API is switched off on this gateway: an infrastructure administrator turns it on "+
					"in the console ("+identityWhere+")")
			return
		}
		next(w, r, actor)
	}
}

// internalUser is an account as a service reads it.
type internalUser struct {
	ID       string            `json:"id"`
	Username string            `json:"username"`
	Fullname string            `json:"fullname"`
	Email    string            `json:"email"`
	Enabled  bool              `json:"enabled"`
	Locale   string            `json:"locale,omitempty"`
	Timezone string            `json:"timezone,omitempty"`
	Fields   map[string]string `json:"fields,omitempty"`
	// Member is the account's membership of the tenant asked for (?tenant=),
	// absent otherwise.
	Member *internalMember `json:"member,omitempty"`
}

// internalMember is what a tenant says of one of its members.
type internalMember struct {
	Type    string            `json:"type"`
	Enabled bool              `json:"enabled"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// internalTenant is a tenant as a service reads it.
type internalTenant struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Enabled     bool              `json:"enabled"`
	Fields      map[string]string `json:"fields,omitempty"`
	// OwnFields are the values of the fields the tenant defines for itself.
	OwnFields map[string]string `json:"ownFields,omitempty"`
}

// listInternalUsers answers every account, by username - or, with ?tenant=,
// the members of that tenant, each with its membership.
func (a *API) listInternalUsers(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx := r.Context()
	users, err := a.st.ListUsers(ctx)
	if err != nil {
		a.internal(w, err)
		return
	}
	out := make([]internalUser, 0, len(users))
	tenantID := strings.TrimSpace(r.URL.Query().Get("tenant"))
	if tenantID == "" {
		for _, u := range users {
			out = append(out, internalUserOf(u))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if _, err := a.st.GetTenant(ctx, tenantID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "no tenant has the id "+tenantID+": "+InternalTenantsPath+" lists them")
			return
		}
		a.internal(w, err)
		return
	}
	members, err := a.st.ListMembers(ctx, tenantID)
	if err != nil {
		a.internal(w, err)
		return
	}
	of := make(map[string]store.Member, len(members))
	for _, m := range members {
		of[m.UserID] = m
	}
	for _, u := range users {
		m, ok := of[u.ID]
		if !ok {
			continue
		}
		v := internalUserOf(u)
		v.Member = &internalMember{Type: m.Type, Enabled: m.Enabled, Fields: m.Fields}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func internalUserOf(u store.User) internalUser {
	return internalUser{ID: u.ID, Username: u.Username, Fullname: u.Fullname, Email: u.Email,
		Enabled: u.Enabled, Locale: u.Locale, Timezone: u.Timezone, Fields: u.Fields}
}

// listInternalTenants answers every tenant, by name.
func (a *API) listInternalTenants(w http.ResponseWriter, r *http.Request, _ store.User) {
	tenants, err := a.st.ListTenants(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	out := make([]internalTenant, 0, len(tenants))
	for _, t := range tenants {
		out = append(out, internalTenant{ID: t.ID, Name: t.Name, Description: t.Description,
			Enabled: t.Enabled, Fields: t.Fields, OwnFields: t.OwnValues})
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- the setting, on the control plane ----

// identityAPIView is the setting and what the drawer needs around it.
type identityAPIView struct {
	Enabled bool               `json:"enabled"`
	Access  internalAccessView `json:"access"`
	// Where the services read, on the internal plane.
	Users   string `json:"users"`
	Tenants string `json:"tenants"`
}

func (a *API) getIdentityAPI(w http.ResponseWriter, r *http.Request, actor store.User) {
	m := a.st.IdentityAPI(r.Context())
	modes := []string{store.InternalAccessNone, store.InternalAccessToken}
	if a.onKubernetes() {
		modes = append(modes, store.InternalAccessCluster)
	}
	writeJSON(w, http.StatusOK, identityAPIView{
		Enabled: m.Enabled,
		Access:  internalAccessView{InternalAccess: m.Access, Modes: modes, Editable: actor.Root || actor.InfraAdmin},
		Users:   InternalUsersPath, Tenants: InternalTenantsPath,
	})
}

func (a *API) putIdentityAPI(w http.ResponseWriter, r *http.Request, actor store.User) {
	var in store.IdentityAPISettings
	if err := decodeStrict(r, &in); err != nil {
		writeErr(w, bodyStatus(err), "malformed identity API settings: "+err.Error())
		return
	}
	if err := store.SanitizeInternalAccess(&in.Access); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if in.Access.Mode == store.InternalAccessCluster && !a.onKubernetes() {
		writeErr(w, http.StatusUnprocessableEntity,
			"mode cluster checks a ServiceAccount token with the Kubernetes API, and this gateway does not "+
				"run on Kubernetes: allowed here are "+store.InternalAccessNone+" and "+store.InternalAccessToken)
		return
	}
	ctx := r.Context()
	before := a.st.IdentityAPI(ctx)
	if err := a.st.SetIdentityAPI(ctx, in); err != nil {
		a.internal(w, err)
		return
	}
	a.auditUpdate(ctx, actor, "settings.identity-api", "settings", "", "", "", before, in)
	a.getIdentityAPI(w, r, actor)
}
