package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/vault"
)

// registerVault mounts the vault surface (VAULT-01/02). Like the audit trail,
// it is TRANSVERSE: several kinds of administrator keep values here, so the
// guard only asks for a session and each handler scopes the caller to the
// planes their capabilities cover (RBAC-05).
func (a *API) registerVault(mux Mux) {
	mux.Handle("GET /api/vault", a.authed(a.listVault))
	mux.Handle("PUT /api/vault/{scope}/{name}", a.authed(a.putVaultEntry))
	mux.Handle("DELETE /api/vault/{scope}/{name}", a.authed(a.deleteVaultEntry))
	// Moving a stored secret in (see secrets.go): the value never leaves the
	// server, so this cannot be done through PUT /api/vault.
	mux.Handle("POST /api/vault/stash", a.authed(a.stashSecret))
	// The vault as an encrypted file (see vaultfile.go).
	a.registerVaultFile(mux)
}

// vaultScopes lists the planes a caller may WRITE: root covers the global ones,
// an infra admin the routing plane, an app admin the application one, and a
// tenant admin their own organisations.
func (a *API) vaultScopes(ctx context.Context, u store.User) []string {
	var scopes []string
	if u.Root || u.InfraAdmin {
		scopes = append(scopes, vault.ScopeInfra)
	}
	if u.Root || u.AppAdmin {
		scopes = append(scopes, vault.ScopeApp)
	}
	if administered, err := a.st.ListTenantsAdministeredBy(ctx, u.ID); err == nil {
		for _, t := range administered {
			scopes = append(scopes, vault.TenantScope(t.ID))
		}
	}
	return scopes
}

// visibleFrom adds to the scopes a caller may write (vaultScopes) what they
// may READ without editing: a tenant admin sees the application entries their
// tenant inherits, so they can tell what a ${name} will resolve to (and shadow
// it on purpose).
func visibleFrom(writable []string) []string {
	scopes := slices.Clone(writable)
	if !slices.Contains(scopes, vault.ScopeApp) {
		for _, sc := range scopes {
			if vault.IsTenantScope(sc) {
				scopes = append(scopes, vault.ScopeApp)
				break
			}
		}
	}
	return scopes
}

// vaultEntryView is one entry as the console sees it. A secret's value is
// NEVER sent: hasValue says it holds one, usedBy says where it is referenced.
type vaultEntryView struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Scope       string   `json:"scope"`
	Value       string   `json:"value,omitempty"`
	HasValue    bool     `json:"hasValue"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	CreatedAt   int64    `json:"createdAt"`
	UpdatedAt   int64    `json:"updatedAt"`
	// ExpiresAt is a REMINDER date (day, 0 = none): the day this entry's secret
	// is known to lapse at its source. It disables nothing - it only feeds the
	// daily digest (VAULT).
	ExpiresAt int64 `json:"expiresAt,omitempty"`
	// ReadOnly marks an inherited entry: a tenant admin sees the application
	// values their scope falls back to, but may only shadow them.
	ReadOnly bool `json:"readOnly,omitempty"`
	// UsedBy names the objects referencing this entry ("route: api"), so an
	// admin can tell a live entry from a leftover before deleting it.
	UsedBy []string `json:"usedBy,omitempty"`
	// Unreadable marks a secret this gateway's master key cannot open: after a
	// migration under another key, every name is listed and none resolves.
	// The value is never sent; this is the only thing said about it.
	Unreadable bool `json:"unreadable,omitempty"`
	// Expired says the reminder date has come: the value is known to have
	// lapsed at its source. It still resolves - the gateway cannot tell whether
	// it was rotated there - but it wants a look.
	Expired bool `json:"expired,omitempty"`
}

func (a *API) listVault(w http.ResponseWriter, r *http.Request, actor store.User) {
	// The caller's scopes, read once: each one is a query of the tenants they
	// administer.
	writable := a.vaultScopes(r.Context(), actor)
	if len(writable) == 0 {
		writeErr(w, http.StatusForbidden, "you administer no plane holding vault entries")
		return
	}
	visible := visibleFrom(writable)
	entries, err := a.st.ListVaultEntries(r.Context(), visible)
	if err != nil {
		a.internal(w, err)
		return
	}
	// Who uses an entry, as far as the reader may know it: a tenant admin
	// reads the application entries their tenant falls back to, and another
	// tenant's schedules fall back to the same ones - their names are that
	// tenant's business.
	usage, err := a.vaultUsage(r.Context(), func(sc store.Schedule) bool {
		if slices.Contains(writable, vault.ScopeApp) {
			return true
		}
		return sc.TenantID != "" && slices.Contains(writable, vault.TenantScope(sc.TenantID))
	})
	if err != nil {
		a.internal(w, err)
		return
	}
	unreadable, err := a.st.UnreadableVaultSecrets(r.Context(), visible)
	if err != nil {
		a.internal(w, err)
		return
	}
	empty, err := a.st.EmptyVaultSecrets(r.Context(), visible)
	if err != nil {
		a.internal(w, err)
		return
	}
	now := time.Now().Unix()
	out := make([]vaultEntryView, 0, len(entries))
	for _, e := range entries {
		out = append(out, vaultEntryView{
			Name: e.Name, Kind: e.Kind, Scope: e.Scope, Value: e.Value,
			// A secret's value never travels: whether it holds one does. An
			// import reserves the names its configuration expects, empty, and
			// those are the holes the screen and the rail have to show.
			HasValue:    e.Value != "" || e.Kind == vault.KindSecret && !empty[e.Scope+"/"+e.Name],
			Expired:     e.ExpiresAt > 0 && e.ExpiresAt <= now,
			Description: e.Description, Tags: e.Tags,
			CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, ExpiresAt: e.ExpiresAt,
			ReadOnly:   !slices.Contains(writable, e.Scope),
			UsedBy:     usage[vaultKey(e.Scope, e.Name)],
			Unreadable: unreadable[e.Scope+"/"+e.Name],
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) putVaultEntry(w http.ResponseWriter, r *http.Request, actor store.User) {
	var e vault.Entry
	if err := decodeStrict(r, &e); err != nil {
		writeErr(w, bodyStatus(err), "malformed vault entry: "+err.Error())
		return
	}
	e.Name = r.PathValue("name")
	e.Scope = r.PathValue("scope")
	if e.Kind == "" {
		e.Kind = vault.KindValue
	}
	if !vault.ValidScope(e.Scope) {
		writeErr(w, http.StatusUnprocessableEntity, "unknown scope "+e.Scope)
		return
	}
	if !slices.Contains(a.vaultScopes(r.Context(), actor), e.Scope) {
		writeErr(w, http.StatusForbidden, "you do not administer the "+e.Scope+" scope")
		return
	}
	_, err := a.st.GetVaultEntry(r.Context(), e.Scope, e.Name)
	existed := err == nil
	if err := a.st.SaveVaultEntry(r.Context(), e); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// A vault change moves what the routes resolve to: apply it now, exactly
	// like saving a route does.
	if err := a.reloadRouting(r.Context()); err != nil {
		a.internal(w, fmt.Errorf("saved, but reload failed: %w", err))
		return
	}
	action := "vault.create"
	if existed {
		action = "vault.update"
	}
	// The VALUE never reaches the audit trail - only that it changed.
	a.auditEvent(r.Context(), actor, action, "vault", e.Name, e.Name, "", e.Kind+" - "+e.Scope)
	writeJSON(w, http.StatusOK, vaultEntryView{Name: e.Name, Kind: e.Kind, Scope: e.Scope, HasValue: true})
}

func (a *API) deleteVaultEntry(w http.ResponseWriter, r *http.Request, actor store.User) {
	name, scope := r.PathValue("name"), r.PathValue("scope")
	// The right FIRST: a 404 or a 409 answered before it would tell anybody
	// signed in whether a name exists in a scope they do not administer.
	if !slices.Contains(a.vaultScopes(r.Context(), actor), scope) {
		writeErr(w, http.StatusForbidden, "you do not administer the "+scope+" scope")
		return
	}
	// Listed rather than read: reading opens a secret, and one this gateway's
	// key cannot open (a database moved under another key) is exactly the
	// kind somebody comes here to delete.
	entries, err := a.st.ListVaultEntries(r.Context(), []string{scope})
	if err != nil {
		a.internal(w, err)
		return
	}
	if !slices.ContainsFunc(entries, func(e vault.Entry) bool { return e.Name == name }) {
		writeErr(w, http.StatusNotFound, "vault entry not found")
		return
	}
	// Refuse to delete something the configuration still points at: the routes
	// would silently keep an unresolved ${name}.
	usage, err := a.vaultUsage(r.Context(), nil)
	if err != nil {
		a.internal(w, err)
		return
	}
	if used := usage[vaultKey(scope, name)]; len(used) > 0 {
		writeErr(w, http.StatusConflict, "still referenced by "+strings.Join(used, ", "))
		return
	}
	if _, err := a.st.DeleteVaultEntry(r.Context(), scope, name); err != nil {
		a.internal(w, err)
		return
	}
	a.auditEvent(r.Context(), actor, "vault.delete", "vault", name, name, "", "")
	w.WriteHeader(http.StatusNoContent)
}

// vaultKey is how vaultUsage files an entry: a name means nothing without
// its scope.
func vaultKey(scope, name string) string { return scope + "/" + name }

// vaultUsage maps an entry, by vaultKey, to the objects referencing it. Each
// holder is scanned as JSON, so a reference counts wherever it sits (an
// upstream, a filter argument, a client secret) without enumerating fields.
//
// A reference is to a name IN THE SCOPE ITS HOLDER RESOLVES IN, never to the
// name alone: a route reads the infra entries only, so the application entry
// of the same name is not its to hold - matching by name refused that
// deletion, and named the route as its user on the vault screen.
//
// Completeness is the point: this is what refuses the deletion of a live entry,
// and a holder missing from here is a holder whose secret can be deleted from
// under it, leaving an authority to fail at the next sign-in with an
// unresolved ${name}.
//
// showSchedule, when set, keeps out the schedules the reader may not know of;
// nil keeps them all, which is what a deletion's refusal counts.
func (a *API) vaultUsage(ctx context.Context, showSchedule func(store.Schedule) bool) (map[string][]string, error) {
	usage := map[string][]string{}
	add := func(label string, holder any, scopes ...string) error {
		raw, err := json.Marshal(holder)
		if err != nil {
			return err
		}
		for _, name := range vault.Refs(string(raw)) {
			for _, scope := range scopes {
				usage[vaultKey(scope, name)] = append(usage[vaultKey(scope, name)], label)
			}
		}
		return nil
	}
	routes, err := a.st.ListRoutes(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range routes {
		if err := add("route: "+r.Name, r, vault.ScopeInfra); err != nil {
			return nil, err
		}
	}
	providers, err := a.st.ListAuthProviders(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		if err := add("authority: "+p.Name, p.Config, vault.ScopeInfra); err != nil {
			return nil, err
		}
	}
	// The relay is infrastructure; only the display name in front of the
	// address is the application's (store.GetSMTP).
	relay := a.st.RawSMTP(ctx)
	fromName := relay.FromName
	relay.FromName = ""
	if err := add("mail relay", relay, vault.ScopeInfra); err != nil {
		return nil, err
	}
	if err := add("mail relay", fromName, vault.ScopeApp); err != nil {
		return nil, err
	}
	if err := add("telemetry", a.st.RawTelemetry(ctx).Headers, vault.ScopeInfra); err != nil {
		return nil, err
	}
	for _, auth := range a.st.RawTLS(ctx).ACME.Authorities {
		if err := add("ACME authority: "+auth.Name, auth.EABHMACKey, vault.ScopeInfra); err != nil {
			return nil, err
		}
	}
	// A schedule's headers resolve in its organisation, falling back to the
	// application entries - which one answers is decided at the call, by what
	// the organisation holds then, so both are held.
	schedules, err := a.st.ListSchedules(ctx, store.ScheduleFilter{})
	if err != nil {
		return nil, err
	}
	for _, sc := range schedules {
		if showSchedule != nil && !showSchedule(sc) {
			continue
		}
		scopes := []string{vault.ScopeApp}
		if sc.TenantID != "" {
			scopes = vault.ResolutionOrder(vault.TenantScope(sc.TenantID))
		}
		if err := add("schedule: "+sc.Name, sc.Headers, scopes...); err != nil {
			return nil, err
		}
	}
	// The git locations the configurations are pulled from and pushed to
	// (CFG-07): their access token is a reference, resolved in the infra
	// scope when a pull or a push runs. Left out, the token the forge needs
	// read "not used", and looked like a leftover to delete.
	remotes, err := a.st.ListConfigRemotes(ctx)
	if err != nil {
		return nil, err
	}
	for _, rm := range remotes {
		if err := add("git location: "+rm.Name, rm.TokenRef, vault.ScopeInfra); err != nil {
			return nil, err
		}
	}
	return usage, nil
}
