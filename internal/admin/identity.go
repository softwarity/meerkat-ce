package admin

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/softwarity/meerkat/internal/appmail"
	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/license"
	"github.com/softwarity/meerkat/internal/notifier"
	"github.com/softwarity/meerkat/internal/store"
)

// Identity endpoints (users, tenants, memberships, global settings).
//
// Authorization model: superpowers (root/dev/tenantCreator) are global
// user flags; tenant administration is the OWNER/ADMIN membership on that
// tenant (TENANT-02). Every handler receives the resolved session user and
// enforces its own scope - the role-CSS gating in the console is comfort, the
// contract is here.

type userHandler func(w http.ResponseWriter, r *http.Request, actor store.User)

// authed resolves the session into a user and hands it to the handler.
func (a *API) authed(next userHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, err := a.sm.Resolve(r.Context(), r)
		if err != nil {
			a.unauthorized(w, r, "authentication required")
			return
		}
		if sess.Pending != "" {
			// AUTH-05: the login flow is not complete - nothing else answers.
			a.unauthorized(w, r, "login flow incomplete: finish the "+sess.Pending+" step first")
			return
		}
		actor, err := a.st.GetUserByID(r.Context(), sess.UserID)
		if err != nil || !actor.Enabled {
			writeErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		// The token's perimeter, checked once for the whole control plane
		// (MCP-02). It only ever takes away: a full token changes nothing to
		// what its owner may do, and a browser session carries no perimeter
		// at all.
		if sess.TokenScope == store.ScopeReadOnly && !readsOnly(r) {
			writeErr(w, http.StatusForbidden,
				"this token is read-only: it may read the gateway and run the testers, not change anything")
			return
		}
		// A service's token opens its own scheduled calls and nothing else
		// (SCHED-01). Refused HERE rather than by each endpoint declining it,
		// for the same reason read-only is: a perimeter written once holds for
		// the endpoint somebody adds next month without knowing this rule
		// exists. It lives in a deployment manifest, so what it can reach when
		// it leaks is one API and one account's schedules.
		if sess.TokenScope == store.ScopeSchedules && !strings.HasPrefix(r.URL.Path, schedulesPath) {
			writeErr(w, http.StatusForbidden,
				"this token opens "+schedulesPath+" and nothing else: it is a service's credential, not an operator's")
			return
		}
		// The same for a token that publishes notifications (NOTIF-05), and
		// narrower still: it opens the internal plane's door and nothing on
		// the control plane at all.
		if sess.TokenScope == store.ScopeNotifications && throughDoor(r.Context()) != store.ScopeNotifications {
			writeErr(w, http.StatusForbidden,
				"this token publishes notifications on the internal plane ("+notifier.InternalPath+
					") and opens nothing else: it is a service's credential, not an operator's")
			return
		}
		// And for a token that sends application mail (NOTIF-06): the
		// internal plane's door, nothing on the control plane.
		if sess.TokenScope == store.ScopeMail && throughDoor(r.Context()) != store.ScopeMail {
			writeErr(w, http.StatusForbidden,
				"this token sends application mail on the internal plane ("+appmail.InternalPath+
					") and opens nothing else: it is a service's credential, not an operator's")
			return
		}
		// And for a token that lists the accounts and the tenants: the
		// internal plane's door, nothing on the control plane.
		if sess.TokenScope == store.ScopeIdentity && throughDoor(r.Context()) != store.ScopeIdentity {
			writeErr(w, http.StatusForbidden,
				"this token lists the accounts and the tenants on the internal plane ("+InternalUsersPath+
					", "+InternalTenantsPath+") and opens nothing else: it is a service's credential, not an operator's")
			return
		}
		// A browser session (no token) that writes must prove it came from the
		// console itself (SEC-01): the cookie rides every request to this
		// origin, a token does not ride cross-site at all, so only the cookie
		// case is a CSRF vector.
		if sess.TokenID == "" && crossSiteWrite(r) {
			writeErr(w, http.StatusForbidden,
				"cross-site write refused: this endpoint answers the admin console on its own origin")
			return
		}
		// From here on, the audit knows WHICH token acted (MCP-03).
		r = r.WithContext(withActorToken(r.Context(), sess))
		// A write hands back the identifiers of the events it produced, so the
		// screen that made it can tell its own save from somebody else's when
		// the live channel reports both (see changeid.go).
		if isWrite(r) {
			ctx, ids := withChangeIDs(r.Context())
			r = r.WithContext(ctx)
			w = &changeIDWriter{ResponseWriter: w, ids: ids}
		}
		// Every write goes through here, which is the only reason the tape can
		// be complete: an endpoint added next month is recorded without anyone
		// remembering to record it.
		rec := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next(rec, r, actor)
		a.markConfigPoint(r, actor, rec.status)
	})
}

// statusWriter remembers what was answered, so a point is only taken after a
// change that succeeded.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap keeps http.ResponseController working (flush, hijack) for the handlers
// that stream - the console's log tail among them.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Hijack is forwarded EXPLICITLY, and Unwrap is not enough for it.
//
// http.ResponseController follows Unwrap; a plain type assertion does not, and
// a websocket library asking `w.(http.Hijacker)` gets a no from a wrapper that
// only unwraps. The console's live channel is mounted behind this funnel, so
// without this every upgrade answered 501 - the writer that records what was
// answered was quietly the thing refusing the connection.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hj.Hijack()
}

// unauthorized answers a 401, and the agent endpoint owes more than the rest:
// a bare refusal leaves a client with nothing to discover, while this one
// names where to go and authorise (RFC 9728). That header is the whole
// difference between "paste a token in a file" and "a browser opens".
func (a *API) unauthorized(w http.ResponseWriter, r *http.Request, detail string) {
	if r.Pattern == "/mcp" {
		w.Header().Set("WWW-Authenticate",
			`Bearer resource_metadata="`+originOf(r)+`/.well-known/oauth-protected-resource"`)
	}
	writeErr(w, http.StatusUnauthorized, detail)
}

// rootOnly restricts a handler to root users.
func (a *API) rootOnly(next userHandler) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !actor.Root {
			writeErr(w, http.StatusForbidden, "root privilege required")
			return
		}
		next(w, r, actor)
	})
}

// infraAdmin restricts a handler to root or infra-admin users (RBAC-05):
// the routing plane - routes, catalog, reload, built-in pages.
func (a *API) infraAdmin(next userHandler) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !actor.Root && !actor.InfraAdmin {
			writeErr(w, http.StatusForbidden, "infrastructure administration requires root or the infra-admin capability")
			return
		}
		next(w, r, actor)
	})
}

// appAdmin restricts a handler to root or app-admin users (RBAC-05): the
// application's identity - users, roles, global settings.
func (a *API) appAdmin(next userHandler) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !actor.Root && !actor.AppAdmin {
			writeErr(w, http.StatusForbidden, "application administration requires root or the app-admin capability")
			return
		}
		next(w, r, actor)
	})
}

// domainAdmin restricts a handler to anybody who administers a DOMAIN of the
// installation: root, the infra-admin capability or the app-admin one. For
// what is personal rather than domain-specific - a control-plane token acts
// with its owner's capabilities, read again on every request, so minting one
// never hands out more than the person already holds.
func (a *API) domainAdmin(next userHandler) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !actor.Root && !actor.InfraAdmin && !actor.AppAdmin {
			writeErr(w, http.StatusForbidden,
				"this needs an administration capability: root, infra-admin or app-admin")
			return
		}
		next(w, r, actor)
	})
}

// tenantCreator restricts a handler to root or the tenant-creator capability:
// founding a new organisation, which is a different act from administering an
// existing one. It used to be checked inside the handler, which made it
// invisible to anybody reading the guards - including the rights matrix, which
// then listed "any account" for an endpoint that refused almost everybody.
func (a *API) tenantCreator(next userHandler) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !actor.Root && !actor.TenantCreator {
			writeErr(w, http.StatusForbidden, "creating tenants requires root or the tenant-creator capability")
			return
		}
		next(w, r, actor)
	})
}

// devOrInfra restricts a handler to root, the infra-admin capability or the dev
// one: the developer surface that sits on the control plane (a test token for
// the API docs). Same reason as tenantCreator for being a guard rather than a
// line inside a handler.
func (a *API) devOrInfra(next userHandler) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !actor.Root && !actor.InfraAdmin && !actor.Dev {
			writeErr(w, http.StatusForbidden, "this needs the root, infra-admin or dev capability")
			return
		}
		next(w, r, actor)
	})
}

// tenantScoped restricts a handler to root, the tenant's OWNER (Tenant.OwnerID
// - ownership is decoupled from membership), or an ADMIN member of the tenant
// named by the {id} path value.
func (a *API) tenantScoped(next userHandler) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if actor.Root || a.administersTenant(r.Context(), actor.ID, r.PathValue("id")) {
			next(w, r, actor)
			return
		}
		writeErr(w, http.StatusForbidden, "tenant administration requires root, tenant ownership, or an ADMIN membership on this tenant")
	})
}

// administersTenant reports whether the user administers the tenant: its OWNER
// (owner_id, member or not) or an enabled ADMIN member. Root bypasses this.
func (a *API) administersTenant(ctx context.Context, userID, tenantID string) bool {
	if t, err := a.st.GetTenant(ctx, tenantID); err == nil && t.OwnerID == userID {
		return true
	}
	m, err := a.st.GetMembership(ctx, userID, tenantID)
	return err == nil && m.Enabled && m.Type == store.MemberAdmin
}

// registerIdentity mounts the identity endpoints on mux.
func (a *API) registerIdentity(mux Mux) {
	mux.Handle("GET /api/me", a.authed(a.me))
	mux.Handle("GET /api/me/avatar", a.authed(a.myAvatar))

	// Users are the APPLICATION's identity (RBAC-05): app-admin scope. Granting
	// or revoking root itself still requires root (privilege escalation guard).
	mux.Handle("GET /api/users", a.appAdmin(a.listUsers))
	mux.Handle("GET /api/users/lookup", a.authed(a.lookupUser))
	mux.Handle("POST /api/users", a.appAdmin(a.createUser))
	mux.Handle("PUT /api/users/{id}", a.appAdmin(a.updateUser))
	mux.Handle("POST /api/users/{id}/reset-password", a.appAdmin(a.resetPassword))
	// Force a change at the next sign-in, keeping the password in place: one
	// account (a root one is root's), or every local one at once.
	mux.Handle("POST /api/users/{id}/must-change-password", a.appAdmin(a.putMustChangePassword))
	mux.Handle("POST /api/users/must-change-password", a.appAdmin(a.postMustChangePasswordAll))
	// Closing a gateway's developer surface in one act (DEV-01): the dev
	// capability taken from every account but root's.
	mux.Handle("POST /api/users/clear-dev", a.appAdmin(a.postClearDev))
	mux.Handle("GET /api/users/{id}/logins", a.appAdmin(a.userLogins))
	mux.Handle("GET /api/users/{id}/identities", a.appAdmin(a.userIdentities))
	mux.Handle("GET /api/users/{id}/emails", a.appAdmin(a.userEmails))
	mux.Handle("PUT /api/users/{id}/emails", a.appAdmin(a.putUserEmails))
	mux.Handle("DELETE /api/users/{id}", a.appAdmin(a.deleteUser))

	mux.Handle("GET /api/tenants", a.authed(a.listTenants))
	mux.Handle("POST /api/tenants", a.tenantCreator(a.createTenant))
	mux.Handle("GET /api/tenants/{id}", a.tenantScoped(a.getTenant))
	mux.Handle("PUT /api/tenants/{id}", a.tenantScoped(a.updateTenant))
	mux.Handle("DELETE /api/tenants/{id}", a.tenantScoped(a.deleteTenant))
	mux.Handle("GET /api/tenants/{id}/members", a.tenantScoped(a.listMembers))
	mux.Handle("PUT /api/tenants/{id}/members/{userId}", a.tenantScoped(a.putMember))
	mux.Handle("DELETE /api/tenants/{id}/members/{userId}", a.tenantScoped(a.deleteMember))
	// Ownership transfer (TENANT-02): a tenant mutation, not a membership one -
	// tenantScoped lets ADMINs reach it, the handler narrows to root/owner.
	mux.Handle("POST /api/tenants/{id}/owner", a.tenantScoped(a.transferOwner))
	mux.Handle("POST /api/tenants/{id}/members/{userId}/reset-password", a.tenantScoped(a.resetMemberPassword))
	mux.Handle("GET /api/tenants/{id}/members/{userId}/logins", a.tenantScoped(a.memberLogins))

	mux.Handle("GET /api/settings", a.authed(a.getSettings))
	// The portal's icon picker searches the embedded Material Symbols catalogue
	// (PORTAL-01); any signed-in admin may read it, it changes nothing.
	mux.Handle("GET /api/portal/icons", a.authed(a.portalIcons))
	mux.Handle("PUT /api/settings", a.appAdmin(a.putSettings))
}

// ── me ───────────────────────────────────────────────────────────────────────

func (a *API) me(w http.ResponseWriter, r *http.Request, actor store.User) {
	tenants, err := a.st.ListUserTenants(r.Context(), actor.ID)
	if err != nil {
		a.internal(w, err)
		return
	}
	if tenants == nil {
		tenants = []store.UserTenant{}
	}
	// The session's active tenant (TENANT-03) - "" when none is selected.
	activeTenant := ""
	if sess, err := a.sm.Resolve(r.Context(), r); err == nil {
		activeTenant = sess.TenantID
	}
	// tenantAdmin drives the console's role-CSS: true when the user administers
	// at least one tenant - as its OWNER (even without a membership) or an ADMIN
	// member. Ownership is decoupled from membership, so the tenants list above
	// (memberships) is not enough to decide this.
	tenantAdmin := false
	if administered, err := a.st.ListTenantsAdministeredBy(r.Context(), actor.ID); err == nil {
		tenantAdmin = len(administered) > 0
	}
	// The mode, and the organisation a single installation serves: the console
	// targets it for Groups, Members and the rules without ever naming it.
	tenancy := a.st.Tenancy(r.Context())
	primary := ""
	if p, err := a.st.PrimaryTenant(r.Context()); err == nil {
		primary = p.ID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": actor, "tenants": tenants, "activeTenant": activeTenant, "tenantAdmin": tenantAdmin,
		"tenancy": tenancy, "primaryTenant": primary,
	})
}

// myAvatar answers the caller's profile photo, "" when they have none.
//
// Its own endpoint rather than a field of /api/me, and that is not tidiness:
// in production the console never calls /api/me at all - the gateway stamps
// the identity on <body> when it serves the page, and a 300 KB data URI does
// not go in an attribute. The photo therefore has to be asked for, once, by
// whoever draws it.
func (a *API) myAvatar(w http.ResponseWriter, r *http.Request, actor store.User) {
	avatar, err := a.st.GetUserAvatar(r.Context(), actor.ID)
	if err != nil {
		a.internal(w, err)
		return
	}
	// Always a body, even empty: a 204 leaves the caller parsing nothing, and
	// "this person has no photo" is an answer rather than an absence.
	writeJSON(w, http.StatusOK, map[string]string{"avatar": avatar})
}

// requireBusinessHours refuses a CHANGE to a working-hours window without the
// feature. Saving the window one already has is not a change, which matters:
// every screen that carries hours saves them alongside everything else, so a
// plain rename would otherwise be refused for a field nobody touched.
func (a *API) requireBusinessHours(ctx context.Context, want store.BusinessAccess, key string) error {
	var current store.BusinessAccess
	if err := a.st.GetSetting(ctx, key, &current); err == nil && businessAccessEqual(current, want) {
		return nil
	}
	return edition.Require("access hours")
}

// checkBusinessAccess refuses a window the gateway could not apply: a time zone
// it does not know, which would otherwise fail open at every sign-in.
func checkBusinessAccess(b store.BusinessAccess) error {
	if b.Timezone == "" {
		return nil
	}
	if _, err := time.LoadLocation(b.Timezone); err != nil {
		return fmt.Errorf("time zone %q is not allowed: an IANA name such as Europe/Paris or UTC", b.Timezone)
	}
	return nil
}

// businessAccessEqual compares two windows by value; the day list is ordered,
// so a plain element-wise walk is the comparison.
func businessAccessEqual(a, b store.BusinessAccess) bool {
	if a.Inherited != b.Inherited || a.Timezone != b.Timezone ||
		a.DateFrom != b.DateFrom || a.DateTo != b.DateTo || len(a.Days) != len(b.Days) {
		return false
	}
	for i := range a.Days {
		if a.Days[i] != b.Days[i] {
			return false
		}
	}
	return true
}

// ── users (root scope) ───────────────────────────────────────────────────────

func (a *API) listUsers(w http.ResponseWriter, r *http.Request, _ store.User) {
	users, err := a.st.ListUsers(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	if users == nil {
		users = []store.User{}
	}
	writeJSON(w, http.StatusOK, users)
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request, actor store.User) {
	var u store.User
	if err := decodeStrict(r, &u); err != nil {
		writeErr(w, bodyStatus(err), "malformed user: "+err.Error())
		return
	}
	u.Username = strings.TrimSpace(u.Username)
	if u.Username == "" {
		writeErr(w, http.StatusUnprocessableEntity, "username is required")
		return
	}
	// Privilege escalation guard (RBAC-05): an app-admin manages users but
	// never mints a root.
	if u.Root && !actor.Root {
		writeErr(w, http.StatusForbidden, "granting root requires root")
		return
	}
	if refusedCapabilityChange(w, actor, store.User{}, u) {
		return
	}
	// The custom fields at CREATION too, and not only on the next save: a
	// required field that can only be filled afterwards makes every new account
	// invalid the moment it exists, which is the opposite of what "required"
	// promises.
	fields, err := a.checkedFields(r.Context(), u.Fields)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	u.Fields = fields
	if err := store.ValidFromUntil(u.ValidFrom, u.ValidUntil); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := checkedPreferences(u); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// The account's own working hours: the same rule as on an update. Created
	// with a window of its own, the account skipped both the Enterprise check
	// and the time-zone one, and a zone nobody knows fails open at sign-in.
	store.SanitizeBusinessAccess(&u.BusinessAccess)
	if !u.BusinessAccess.Inherited {
		if err := edition.Require("access hours"); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		if err := checkBusinessAccess(u.BusinessAccess); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	// ?invite=true: the person is mailed a link to choose their password and
	// none is shown (AUTH-25). Checked BEFORE the account exists, so a refusal
	// leaves nothing behind.
	invite := r.URL.Query().Get("invite") == "true"
	if invite {
		if u.Email == "" {
			writeErr(w, http.StatusUnprocessableEntity, "an invitation needs the account's e-mail address: give one, or show a temporary password")
			return
		}
		if _, why := a.accessMailOrigin(r.Context()); why != "" {
			writeErr(w, http.StatusUnprocessableEntity, "no invitation can be mailed: "+why+"; show a temporary password instead")
			return
		}
	}
	u.ID = newID()
	// A generated one-time password, shown once in the response, and working
	// for the policy's TemporaryHours until its owner sets their own. An
	// invited account gets one too, which nobody ever reads: it holds the
	// account shut until the link is followed.
	password, err := randomSecret()
	if err != nil {
		a.internal(w, err)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		a.internal(w, err)
		return
	}
	u.PasswordHash = string(hash)
	u.MustChangePassword = !invite // generated password -> forced update at first login
	u.EmailVerified = true         // an admin answers for the address they type
	u.SelfRegistered = false
	if err := a.st.CreateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	created, err := a.st.GetUserByID(r.Context(), u.ID)
	if err != nil {
		a.internal(w, err)
		return
	}
	if invite {
		// Not sent, not created: an account nobody was told about, holding a
		// password nobody knows, would be a door with no key.
		if err := a.sendAccessMail(r, true, created); err != nil {
			if _, derr := a.st.DeleteUser(r.Context(), created.ID); derr != nil {
				a.internal(w, derr)
				return
			}
			writeErr(w, http.StatusBadGateway, "the invitation could not be sent, so the account was not created: "+err.Error())
			return
		}
		a.auditEvent(r.Context(), actor, "user.create", "user", created.ID, created.Username, "", "invitation mailed")
		writeJSON(w, http.StatusCreated, map[string]any{"user": created, "invited": true,
			"email": created.Email, "validHours": auth.AccessLinkHours})
		return
	}
	a.auditEvent(r.Context(), actor, "user.create", "user", created.ID, created.Username, "", "")
	writeJSON(w, http.StatusCreated, map[string]any{"user": created, "password": password,
		"validHours": a.st.GetPasswordPolicy(r.Context()).TemporaryHours})
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request, actor store.User) {
	var u store.User
	if err := decodeStrict(r, &u); err != nil {
		writeErr(w, bodyStatus(err), "malformed user: "+err.Error())
		return
	}
	u.ID = r.PathValue("id")
	current, err := a.st.GetUserByID(r.Context(), u.ID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	// A root account is root's to edit, whatever the change: its e-mail is
	// where a reset link goes, its enabled flag is whether it signs in at all.
	if refusedRootTarget(w, actor, current, "editing") {
		return
	}
	// Privilege escalation guard (RBAC-05): only root grants or revokes root.
	if u.Root != current.Root && !actor.Root {
		writeErr(w, http.StatusForbidden, "granting or revoking root requires root")
		return
	}
	if refusedCapabilityChange(w, actor, current, u) {
		return
	}
	// Self-lockout guard: whatever other roots exist, you never disable your
	// own account nor drop your own root - nothing proves you control the
	// other root account (learned the hard way).
	if u.ID == actor.ID && ((current.Enabled && !u.Enabled) || (current.Root && !u.Root)) {
		writeErr(w, http.StatusUnprocessableEntity, "refusing: you cannot disable your own account or drop your own root - have another root do it")
		return
	}
	// Lockout guard: the gateway must always keep one enabled root.
	losesRoot := current.Root && current.Enabled && (!u.Root || !u.Enabled)
	if losesRoot {
		if err := a.ensureAnotherRoot(r, current.ID); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	// The custom fields, against the definitions (Infra > Model): a value that
	// is not on a choice's list, a date that is not one, a required field left
	// empty. Checked here rather than in the store because only the API knows
	// what this installation defined - and refused with the sentence the form
	// shows, which names the field the way the person reading it sees it.
	fields, err := a.checkedFields(r.Context(), u.Fields)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	u.Fields = fields
	if err := store.ValidFromUntil(u.ValidFrom, u.ValidUntil); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := checkedPreferences(u); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// The account's own working hours (TENANT-04). A body that never mentioned
	// them - an older client, a script - decodes to the zero window, which is
	// not a decision: the account keeps its own. A window of its own is the
	// Enterprise feature, the same rule as the organisation's and the member's.
	if businessAccessEqual(u.BusinessAccess, store.BusinessAccess{}) {
		u.BusinessAccess = current.BusinessAccess
	}
	if !u.BusinessAccess.Inherited && !businessAccessEqual(current.BusinessAccess, u.BusinessAccess) {
		if err := edition.Require("access hours"); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		if err := checkBusinessAccess(u.BusinessAccess); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if err := a.st.UpdateUser(r.Context(), u); err != nil {
		if conflict(w, err) {
			return
		}
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// Disabled, or given another window: a cached API token of this account
	// must not keep answering until its entry ages out.
	a.sm.UserChanged(u.ID)
	// Disabled: its sessions END, on both planes (SEC-07). Every gate already
	// re-read the account and refused it, but the gateway's own pages - the
	// profile, the user button - kept answering an open session until it
	// expired; a person switched off mid-afternoon was still "signed in".
	if !u.Enabled {
		if n, err := a.st.DeleteSessionsForUser(r.Context(), u.ID); err != nil {
			slog.Warn("sessions of a disabled account not ended", "user", u.Username, "err", err)
		} else if n > 0 {
			a.sm.Revoked(u.ID)
		}
	}
	updated, err := a.st.GetUserByID(r.Context(), u.ID)
	if err != nil {
		a.internal(w, err)
		return
	}
	a.auditUpdate(r.Context(), actor, "user.update", "user", updated.ID, updated.Username, "", current, updated)
	writeJSON(w, http.StatusOK, updated)
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request, actor store.User) {
	a.writeResetPassword(w, r, actor, r.PathValue("id"), "")
}

// resetMemberPassword lets a tenant's OWNER/ADMIN reset one of THEIR members'
// passwords without needing root. The target must be a member of the tenant,
// and resetting a root account still requires root (no privilege escalation
// through a tenant).
func (a *API) resetMemberPassword(w http.ResponseWriter, r *http.Request, actor store.User) {
	tenantID, userID := r.PathValue("id"), r.PathValue("userId")
	if _, err := a.st.GetMembership(r.Context(), userID, tenantID); err != nil {
		writeErr(w, http.StatusNotFound, "member not found")
		return
	}
	target, err := a.st.GetUserByID(r.Context(), userID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if refusedCapabilityHolder(w, actor, target, "resetting the password of") {
		return
	}
	a.writeResetPassword(w, r, actor, userID, tenantID)
}

// refusedRootTarget answers 403 when somebody who is not root acts on a root
// account: editing it, resetting its password, flagging it or deleting it.
// Granting root is root's, and so is everything that would hand its account to
// somebody else - a temporary password, an e-mail address a reset goes to.
func refusedRootTarget(w http.ResponseWriter, actor, target store.User, what string) bool {
	if target.Root && !actor.Root {
		writeErr(w, http.StatusForbidden, what+" a root account requires root: ask a root administrator")
		return true
	}
	return false
}

// refusedCapabilityHolder is the tenant side of the same rule: a tenant's
// administrator may join any account to their tenant, so what they may do to
// a member stops at the accounts that carry a capability of this gateway.
// Resetting an app admin's password from a tenant would be taking over the
// application plane through a side door.
func refusedCapabilityHolder(w http.ResponseWriter, actor, target store.User, what string) bool {
	if actor.Root {
		return false
	}
	if held := heldCapabilities(target); len(held) > 0 {
		writeErr(w, http.StatusForbidden, what+" an account that holds a capability of this gateway ("+
			strings.Join(held, ", ")+") requires root: a tenant administrator acts on the tenant's own people only")
		return true
	}
	return false
}

// capability is one of the four gateway-wide capabilities below root, by the
// field the API names it with.
type capability struct {
	field string
	held  func(store.User) bool
}

var capabilities = []capability{
	{"infraAdmin", func(u store.User) bool { return u.InfraAdmin }},
	{"appAdmin", func(u store.User) bool { return u.AppAdmin }},
	{"dev", func(u store.User) bool { return u.Dev }},
	{"tenantCreator", func(u store.User) bool { return u.TenantCreator }},
}

// refusedCapabilityChange answers 403 when somebody who is not root changes
// capabilities they may not hand out: their OWN, whatever they are (a person
// does not widen nor narrow their own perimeter, another administrator does),
// or, on somebody else's account, one they do not hold themselves. An app
// admin manages accounts; it does not mint infra admins. Root is unchanged.
// before is the account as stored (the zero User for a new one), after what
// the body asks for.
func refusedCapabilityChange(w http.ResponseWriter, actor, before, after store.User) bool {
	if actor.Root {
		return false
	}
	var changed []capability
	for _, c := range capabilities {
		if c.held(before) != c.held(after) {
			changed = append(changed, c)
		}
	}
	if len(changed) == 0 {
		return false
	}
	if before.ID != "" && before.ID == actor.ID {
		writeErr(w, http.StatusForbidden, "you cannot change your own capabilities ("+changed[0].field+
			"): another administrator who holds them does it, or root")
		return true
	}
	var mine []string
	for _, c := range capabilities {
		if c.held(actor) {
			mine = append(mine, c.field)
		}
	}
	allowed := "none, only root can"
	if len(mine) > 0 {
		allowed = strings.Join(mine, ", ")
	}
	for _, c := range changed {
		if !c.held(actor) {
			writeErr(w, http.StatusForbidden, "granting or revoking "+c.field+" requires holding it yourself, or root; "+
				"the capabilities you may grant or revoke: "+allowed)
			return true
		}
	}
	return false
}

// heldCapabilities names the gateway-wide capabilities an account carries.
func heldCapabilities(u store.User) []string {
	var held []string
	if u.Root {
		held = append(held, "root")
	}
	if u.InfraAdmin {
		held = append(held, "infra admin")
	}
	if u.AppAdmin {
		held = append(held, "app admin")
	}
	if u.TenantCreator {
		held = append(held, "tenant creator")
	}
	if u.Dev {
		held = append(held, "developer")
	}
	return held
}

// userLogins returns a user's whole sign-in history (root, app admin), every
// tenant and none, newest first: the sign-ins the user sees on
// /profile/history, and the tenant switches.
func (a *API) userLogins(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := a.st.GetUserByID(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	events, err := a.st.ListLoginEvents(r.Context(), r.PathValue("id"))
	a.writeLogins(w, r, events, err)
}

// identityView is one authority someone can sign in through, and what that
// authority said about them last time. The provider NAME travels with it: an
// id names a row, not a service.
type identityView struct {
	store.Identity
	ProviderName string `json:"providerName"`
	ProviderKind string `json:"providerKind"`
	// Enabled: a revoked authority still shows - the link is a fact of this
	// account's history - but it no longer opens anything.
	ProviderEnabled bool `json:"providerEnabled"`
}

// identitiesView answers the whole question an admin asks in front of an
// account that cannot sign in: which authorities does it have, are any of them
// still standing, and would giving it a password change anything.
type identitiesView struct {
	Identities []identityView `json:"identities"`
	// LocalSignIn: the local-accounts authority is enabled (AUTH-24), so a
	// password would actually open the data plane. Setting one where it is
	// disabled would be a promise nobody can keep.
	LocalSignIn bool `json:"localSignIn"`
}

// userIdentities answers "how can this person get in, and what does the
// authority say about them" - the two questions an admin has when someone
// arrives through SSO and reaches nothing. The reported GROUPS are the ones a
// mapping would be written against, so they are shown verbatim, upstream's own
// names, rather than translated into anything of ours.
// userEmails lists the OTHER addresses of an account (AUTH-26): what it is
// also known by at the authorities it signs in through, each with whether the
// person confirmed it is theirs. Its own address, the one mail goes to, is
// the account's `email`.
func (a *API) userEmails(w http.ResponseWriter, r *http.Request, _ store.User) {
	userID := r.PathValue("id")
	if _, err := a.st.GetUserByID(r.Context(), userID); err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	rows, err := a.st.UserEmailRows(r.Context(), userID)
	if err != nil {
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// putUserEmails replaces them, whole. An address another account holds is
// refused: an address recognises one person. One typed here is not confirmed
// - an administrator typing it proves nothing about who reads it - so it is
// mailed a confirmation the person answers signed in to their account, when a
// link can be mailed; until then an arrival through an authority that vouches
// for it still names the account, which proves it is theirs the long way.
func (a *API) putUserEmails(w http.ResponseWriter, r *http.Request, actor store.User) {
	userID := r.PathValue("id")
	u, err := a.st.GetUserByID(r.Context(), userID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	var emails []string
	if err := decodeStrict(r, &emails); err != nil {
		writeErr(w, bodyStatus(err), "malformed addresses: expected a JSON array of e-mail addresses")
		return
	}
	old, _ := a.st.UserOtherEmails(r.Context(), userID)
	saved, err := a.st.SetUserOtherEmails(r.Context(), userID, emails)
	if err != nil {
		if errors.Is(err, store.ErrEmailTaken) {
			writeErr(w, http.StatusConflict, err.Error()+": an address recognises one account")
			return
		}
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if !sameStringSet(old, saved) {
		a.audit(r.Context(), store.AuditEvent{
			At: time.Now().Unix(), ActorID: actor.ID, ActorName: actor.Username, Action: "user.emails", Target: "user",
			TargetID: u.ID, TargetName: u.Username,
			Changes: []store.FieldChange{{Field: "otherEmails", From: orEmpty(old), To: saved}},
		})
	}
	for _, e := range saved {
		if !slices.Contains(old, e) {
			a.askAddressConfirmation(r, u, e)
		}
	}
	rows, err := a.st.UserEmailRows(r.Context(), userID)
	if err != nil {
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// askAddressConfirmation mails an address just typed on an account the link
// its holder confirms it with. Best effort, and silent when no link can be
// mailed (no relay, no public name the gateway vouches for): the address is
// stored either way, unconfirmed, and the person can ask for the confirmation
// from their profile.
func (a *API) askAddressConfirmation(r *http.Request, u store.User, email string) {
	ctx := r.Context()
	if a.Mailer == nil || !a.st.GetSMTP(ctx).Configured() {
		return
	}
	origin := a.vouchedDataOrigin(ctx)
	if origin == "" {
		return
	}
	msg, err := auth.OtherEmailMail(ctx, a.st, u, email, origin, r.Header.Get("Accept-Language"))
	if err == nil {
		err = a.Mailer(ctx, msg)
	}
	if err != nil {
		slog.Warn("address confirmation not mailed", "user", u.Username, "err", err)
	}
}

func (a *API) userIdentities(w http.ResponseWriter, r *http.Request, _ store.User) {
	userID := r.PathValue("id")
	if _, err := a.st.GetUserByID(r.Context(), userID); err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	links, err := a.st.IdentitiesOfUser(r.Context(), userID)
	if err != nil {
		a.internal(w, err)
		return
	}
	providers, err := a.st.ListAuthProviders(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	byID := make(map[string]store.AuthProvider, len(providers))
	for _, p := range providers {
		byID[p.ID] = p
	}
	out := make([]identityView, 0, len(links))
	for _, l := range links {
		p := byID[l.ProviderID]
		out = append(out, identityView{
			Identity: l, ProviderName: p.Name, ProviderKind: p.Kind, ProviderEnabled: p.Enabled,
		})
	}
	writeJSON(w, http.StatusOK, identitiesView{
		Identities: out, LocalSignIn: a.st.LocalSignInEnabled(r.Context()),
	})
}

// memberLogins is the tenant-scoped view of the same history: an OWNER/ADMIN
// of the tenant may consult the sign-ins of its members - not those of an
// account carrying a capability of this gateway, which they could join to
// their tenant just to read.
func (a *API) memberLogins(w http.ResponseWriter, r *http.Request, actor store.User) {
	tenantID, userID := r.PathValue("id"), r.PathValue("userId")
	if _, err := a.st.GetMembership(r.Context(), userID, tenantID); err != nil {
		writeErr(w, http.StatusNotFound, "member not found")
		return
	}
	target, err := a.st.GetUserByID(r.Context(), userID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if refusedCapabilityHolder(w, actor, target, "reading the sign-ins of") {
		return
	}
	// THIS tenant's lines only: what the person did in another tenant, or
	// before entering any, is not its administrators' to read.
	events, err := a.st.ListTenantLoginEvents(r.Context(), userID, tenantID)
	a.writeLogins(w, r, events, err)
}

// loginView is one line of a sign-in history, with the name of the tenant it
// entered: an id names a row, not a place somebody went.
type loginView struct {
	store.LoginEvent
	TenantName string `json:"tenantName,omitempty"`
}

func (a *API) writeLogins(w http.ResponseWriter, r *http.Request, events []store.LoginEvent, err error) {
	if err != nil {
		a.internal(w, err)
		return
	}
	names := map[string]string{}
	for _, e := range events {
		if _, seen := names[e.TenantID]; e.TenantID != "" && !seen {
			names[e.TenantID] = ""
			if t, err := a.st.GetTenant(r.Context(), e.TenantID); err == nil {
				names[e.TenantID] = t.Name
			}
		}
	}
	out := make([]loginView, 0, len(events))
	for _, e := range events {
		out = append(out, loginView{LoginEvent: e, TenantName: names[e.TenantID]})
	}
	writeJSON(w, http.StatusOK, out)
}

// writeResetPassword generates a temporary password, stores its hash with the
// must-change flag, returns it once, and records the reset (a security event -
// never the password itself). tenantID scopes a tenant-admin's member reset.
// Only for root: any other actor's reset mails the person a link instead.
func (a *API) writeResetPassword(w http.ResponseWriter, r *http.Request, actor store.User, id, tenantID string) {
	u, err := a.st.GetUserByID(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	// Both ways: a temporary password handed back, or a link mailed to an
	// address the caller may have written.
	if refusedRootTarget(w, actor, u, "resetting the password of") {
		return
	}
	// ?send=mail: a link to choose a new password is mailed instead, and the
	// current password keeps working until it is followed (AUTH-25).
	//
	// Only root chooses: anybody else's reset IS the mailed link. A temporary
	// password handed to an administrator is a password they know, for an
	// account that is not theirs; the link reaches the person and nobody else.
	if r.URL.Query().Get("send") == "mail" || !actor.Root {
		if !actor.Root {
			if u.Email == "" {
				writeErr(w, http.StatusUnprocessableEntity, fmt.Sprintf("account %q has no e-mail address, so no reset link "+
					"can reach it: give it one first; only root can hand out a temporary password", u.Username))
				return
			}
			if _, why := a.accessMailOrigin(r.Context()); why != "" {
				writeErr(w, http.StatusUnprocessableEntity, "no reset link can be mailed: "+why+
					"; only root can hand out a temporary password")
				return
			}
		}
		if err := a.sendAccessMail(r, false, u); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		a.auditEvent(r.Context(), actor, "user.reset-password", "user", id, u.Username, tenantID, "reset link mailed")
		writeJSON(w, http.StatusOK, map[string]any{"sent": true, "email": u.Email, "validHours": auth.AccessLinkHours})
		return
	}
	password, err := randomSecret()
	if err != nil {
		a.internal(w, err)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		a.internal(w, err)
		return
	}
	if err := a.st.SetUserPassword(r.Context(), id, string(hash), true); err != nil {
		if errors.Is(err, store.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		a.internal(w, err)
		return
	}
	a.auditEvent(r.Context(), actor, "user.reset-password", "user", id, u.Username, tenantID, "temporary password issued")
	writeJSON(w, http.StatusOK, map[string]any{"password": password,
		"validHours": a.st.GetPasswordPolicy(r.Context()).TemporaryHours})
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request, actor store.User) {
	id := r.PathValue("id")
	target, err := a.st.GetUserByID(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if refusedRootTarget(w, actor, target, "deleting") {
		return
	}
	if target.Root && target.Enabled {
		if err := a.ensureAnotherRoot(r, id); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if id == actor.ID {
		writeErr(w, http.StatusUnprocessableEntity, "you cannot delete your own account from here")
		return
	}
	existed, err := a.st.DeleteUser(r.Context(), id)
	if err != nil {
		a.internal(w, err)
		return
	}
	a.sm.UserChanged(id)
	if !existed {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	a.auditEvent(r.Context(), actor, "user.delete", "user", id, target.Username, "", "")
	w.WriteHeader(http.StatusNoContent)
}

// ensureAnotherRoot fails when no OTHER enabled root would remain.
func (a *API) ensureAnotherRoot(r *http.Request, excludeID string) error {
	another, err := a.st.AnotherRootThan(r.Context(), excludeID)
	if err != nil {
		return err
	}
	if another {
		return nil
	}
	return fmt.Errorf("refusing: %q is the last enabled root - promote another root first", excludeID)
}

// lookupUser resolves a username to a minimal identity (never the flags, never
// anything sensitive) so a tenant admin can add an existing user as a member.
// Restricted to root or someone administering at least one tenant - a plain
// user cannot probe usernames.
func (a *API) lookupUser(w http.ResponseWriter, r *http.Request, actor store.User) {
	if !actor.Root {
		administered, err := a.st.ListTenantsAdministeredBy(r.Context(), actor.ID)
		if err != nil {
			a.internal(w, err)
			return
		}
		if len(administered) == 0 {
			writeErr(w, http.StatusForbidden, "user lookup requires root or a tenant OWNER/ADMIN membership")
			return
		}
	}
	username := strings.TrimSpace(r.URL.Query().Get("username"))
	if username == "" {
		writeErr(w, http.StatusBadRequest, "username query parameter is required")
		return
	}
	u, err := a.st.GetUserByUsername(r.Context(), username)
	if err != nil || !u.Enabled {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": u.ID, "username": u.Username, "fullname": u.Fullname})
}

// ── tenants ──────────────────────────────────────────────────────────────────

func (a *API) listTenants(w http.ResponseWriter, r *http.Request, actor store.User) {
	var (
		tenants []store.Tenant
		err     error
	)
	if actor.Root {
		tenants, err = a.st.ListTenants(r.Context())
	} else {
		// A tenant admin sees exactly the tenants they administer.
		tenants, err = a.st.ListTenantsAdministeredBy(r.Context(), actor.ID)
	}
	if err != nil {
		a.internal(w, err)
		return
	}
	if tenants == nil {
		tenants = []store.Tenant{}
	}
	writeJSON(w, http.StatusOK, tenants)
}

func (a *API) createTenant(w http.ResponseWriter, r *http.Request, actor store.User) {
	// A SECOND organisation is what the licence covers - every installation
	// owns one from its first boot, and single-tenant mode never names it.
	if n, err := a.st.CountTenants(r.Context()); err == nil && n >= 1 {
		if err := edition.Require("more than one tenant"); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		if err := license.TenantRefusal(n); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		// Licensed, but this installation runs single: the organisation would
		// exist and be served to nobody, invisible in a console that never
		// mentions the notion. The mode is one switch away, so the refusal says
		// which one.
		if a.st.Tenancy(r.Context()) == store.TenancySingle {
			writeErr(w, http.StatusConflict,
				"this gateway serves a single tenant: turn on several tenants in Application / General before creating another")
			return
		}
	}
	var t store.Tenant
	if err := decodeStrict(r, &t); err != nil {
		writeErr(w, bodyStatus(err), "malformed tenant: "+err.Error())
		return
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		writeErr(w, http.StatusUnprocessableEntity, "tenant name is required")
		return
	}
	if t.GroupMode != "" && t.GroupMode != store.GroupModeMultiple && t.GroupMode != store.GroupModeSingle {
		writeErr(w, http.StatusUnprocessableEntity,
			"group mode must be MULTIPLE, SINGLE, or empty (default cumulative)")
		return
	}
	// Born with values only from somebody who may set them, like any later
	// change: creating an organisation is not a way round who fills it.
	fields, err := a.checkedTenantFields(r.Context(), t.Fields)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	t.Fields = fields
	if err := tenantFieldsWrite(actor, nil, t.Fields); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if status, err := a.checkedOwnFields(r.Context(), &t, nil); err != nil {
		writeErr(w, status, err.Error())
		return
	}
	t.ID = newID()
	t.CreatedBy = actor.ID // audit: stamped once, never changed
	// Every tenant has an owner from birth (the creator, root included) -
	// ownership is a tenant field now, so no tenant is ever ownerless.
	t.OwnerID = actor.ID
	// A tenant is born enabled - disabling is a later, deliberate act (PUT).
	t.Enabled = true
	if !t.BusinessAccess.Inherited && len(t.BusinessAccess.Days) == 0 {
		// No override provided -> inherit the global setting.
		t.BusinessAccess = store.BusinessAccess{Inherited: true}
	}
	// Born with a window of its own: the same rule as on an update. Created
	// that way, the tenant skipped both the Enterprise check and the time
	// zone one, and a zone nobody knows fails open at sign-in.
	if !t.BusinessAccess.Inherited {
		if err := edition.Require("access hours"); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		if err := checkBusinessAccess(t.BusinessAccess); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if err := a.st.SaveTenant(r.Context(), t); err != nil {
		if conflict(w, err) {
			return
		}
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// A non-root creator also joins their tenant as an ADMIN member (they work
	// in it). Root owns it from the outside without becoming a member.
	if !actor.Root {
		if err := a.st.SaveMembership(r.Context(), store.Membership{
			UserID: actor.ID, TenantID: t.ID, Type: store.MemberAdmin, Enabled: true,
			BusinessAccess: store.BusinessAccess{Inherited: true},
		}); err != nil {
			a.internal(w, err)
			return
		}
	}
	created, err := a.st.GetTenant(r.Context(), t.ID)
	if err != nil {
		a.internal(w, err)
		return
	}
	a.auditEvent(r.Context(), actor, "tenant.create", "tenant", created.ID, created.Name, created.ID, "")
	writeJSON(w, http.StatusCreated, created)
}

func (a *API) getTenant(w http.ResponseWriter, r *http.Request, _ store.User) {
	t, err := a.st.GetTenant(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "tenant not found")
		return
	}
	// Enrich (display-only): the creator's username and the current owner's.
	if t.CreatedBy != "" {
		if u, err := a.st.GetUserByID(r.Context(), t.CreatedBy); err == nil {
			t.CreatedByName = u.Username
		}
	}
	if t.OwnerID != "" {
		if u, err := a.st.GetUserByID(r.Context(), t.OwnerID); err == nil {
			t.OwnerName = u.Username
		}
	}
	writeJSON(w, http.StatusOK, t)
}

func (a *API) updateTenant(w http.ResponseWriter, r *http.Request, actor store.User) {
	var t store.Tenant
	if err := decodeStrict(r, &t); err != nil {
		writeErr(w, bodyStatus(err), "malformed tenant: "+err.Error())
		return
	}
	t.ID = r.PathValue("id")
	existing, err := a.st.GetTenant(r.Context(), t.ID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "tenant not found")
		return
	}
	// Same rule as a membership: inheriting poses no window, so it asks for
	// nothing.
	if !t.BusinessAccess.Inherited && !businessAccessEqual(existing.BusinessAccess, t.BusinessAccess) {
		if err := edition.Require("access hours"); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		if err := checkBusinessAccess(t.BusinessAccess); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	// Switching a tenant on or off is the application's decision, not its own
	// administrators': they would be the ones to turn it back on once it was
	// switched off for a reason.
	if t.Enabled != existing.Enabled && !actor.Root && !actor.AppAdmin {
		writeErr(w, http.StatusForbidden, "switching a tenant on or off requires root or app admin: "+
			"a tenant administrator changes its other settings, and leaves enabled as it is")
		return
	}
	// Closing a tenant to the routes that do not name it, or opening it again,
	// is the application's decision for the same reason: a restriction its own
	// administrators could lift would restrict nobody.
	if t.Restricted != existing.Restricted && !actor.Root && !actor.AppAdmin {
		writeErr(w, http.StatusForbidden, "restricting a tenant to the routes that name it requires root or app admin: "+
			"a tenant administrator changes its other settings, and leaves restricted as it is")
		return
	}
	// Ownership is NOT changed by the general update - it is transferred in the
	// Danger zone (POST .../owner). Carry the stored owner forward whatever the
	// payload says, so a round-trip cannot silently reassign it.
	t.OwnerID = existing.OwnerID
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		writeErr(w, http.StatusUnprocessableEntity, "tenant name is required")
		return
	}
	if t.GroupMode != "" && t.GroupMode != store.GroupModeMultiple && t.GroupMode != store.GroupModeSingle {
		writeErr(w, http.StatusUnprocessableEntity,
			"group mode must be MULTIPLE, SINGLE, or empty (default cumulative)")
		return
	}
	if t.Fields, err = a.checkedTenantFields(r.Context(), t.Fields); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// Compared with what the stored values would be once pruned the same way:
	// a field removed from the model is not a change this person made.
	prior, _ := a.checkedTenantFields(r.Context(), existing.Fields)
	if err := tenantFieldsWrite(actor, prior, t.Fields); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if status, err := a.checkedOwnFields(r.Context(), &t, &existing); err != nil {
		writeErr(w, status, err.Error())
		return
	}
	if err := a.st.SaveTenant(r.Context(), t); err != nil {
		if conflict(w, err) {
			return
		}
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	saved, err := a.st.GetTenant(r.Context(), t.ID)
	if err != nil {
		a.internal(w, err)
		return
	}
	// Audit the field-level diff (name, hours, group mode...) - not "tenant saved".
	a.auditUpdate(r.Context(), actor, "tenant.update", "tenant", saved.ID, saved.Name, saved.ID, existing, saved)
	writeJSON(w, http.StatusOK, saved)
}

func (a *API) deleteTenant(w http.ResponseWriter, r *http.Request, actor store.User) {
	id := r.PathValue("id")
	// Load it once: to check ownership (non-root) and to capture the name for
	// the audit trail before it is gone.
	t, err := a.st.GetTenant(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "tenant not found")
		return
	}
	// Destroying a tenant is for root or its owner - an ADMIN configures, the
	// owner (or root) disposes.
	if !actor.Root && t.OwnerID != actor.ID {
		writeErr(w, http.StatusForbidden, "deleting a tenant requires root or its owner")
		return
	}
	// Every installation holds at least one organisation, and a single one
	// serves the oldest: deleting the last left groups and memberships with
	// nowhere to hang, and deleting the served one put another - hidden by
	// single mode until then - in service without a word.
	if n, err := a.st.CountTenants(r.Context()); err == nil && n <= 1 {
		writeErr(w, http.StatusConflict, "the last tenant cannot be deleted")
		return
	}
	if a.st.Tenancy(r.Context()) == store.TenancySingle {
		if primary, err := a.st.PrimaryTenant(r.Context()); err == nil && primary.ID == id {
			writeErr(w, http.StatusConflict,
				"this gateway serves a single tenant and this is the one it serves: it cannot be deleted")
			return
		}
	}
	existed, err := a.st.DeleteTenant(r.Context(), id)
	if err != nil {
		a.internal(w, err)
		return
	}
	if !existed {
		writeErr(w, http.StatusNotFound, "tenant not found")
		return
	}
	// Its tokens went with it: no cached one may keep answering.
	a.sm.TokenChanged("*")
	a.auditEvent(r.Context(), actor, "tenant.delete", "tenant", id, t.Name, id, "")
	w.WriteHeader(http.StatusNoContent)
}

// ── members ──────────────────────────────────────────────────────────────────

func (a *API) listMembers(w http.ResponseWriter, r *http.Request, _ store.User) {
	members, err := a.st.ListMembers(r.Context(), r.PathValue("id"))
	if err != nil {
		a.internal(w, err)
		return
	}
	if members == nil {
		members = []store.Member{}
	}
	writeJSON(w, http.StatusOK, members)
}

func (a *API) putMember(w http.ResponseWriter, r *http.Request, actor store.User) {
	tenantID, userID := r.PathValue("id"), r.PathValue("userId")
	var m store.Membership
	if err := decodeStrict(r, &m); err != nil {
		writeErr(w, bodyStatus(err), "malformed membership: "+err.Error())
		return
	}
	m.TenantID, m.UserID = tenantID, userID
	u, err := a.st.GetUserByID(r.Context(), userID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	// Capture the prior membership (if any) so the audit can tell a grant from a
	// change (USER ↔ ADMIN, enable/disable).
	old, hadMembership := store.Membership{}, false
	if prev, err := a.st.GetMembership(r.Context(), userID, tenantID); err == nil {
		old, hadMembership = prev, true
	}
	// A per-person window is the third level of the same feature. Joining
	// someone or flipping their type is not: only a window of THEIR OWN asks
	// for the licence.
	//
	// Inherited is the test, not "did the value change". A brand new membership
	// has no previous one to compare against, and the zero value of a struct is
	// not "inherited" - so creating one, which is what ticking a group does,
	// was refused for a feature the tick has nothing to do with.
	if !m.BusinessAccess.Inherited && !businessAccessEqual(old.BusinessAccess, m.BusinessAccess) {
		if err := edition.Require("access hours"); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
	}
	// The values of the fields this tenant defines for its members, held to
	// those definitions. Left out (nil), the stored ones stay: the groups
	// tick and the access hours save a membership without knowing them.
	if m.Fields != nil {
		t, err := a.st.GetTenant(r.Context(), tenantID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "tenant not found")
			return
		}
		if m.Fields, err = store.ValidateUserValues(t.MemberFields, m.Fields); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	// Ownership is not a membership type - SaveMembership rejects OWNER (422).
	// Ownership is transferred through POST .../owner (TENANT-02).
	if err := a.st.SaveMembership(r.Context(), m); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	saved, err := a.st.GetMembership(r.Context(), userID, tenantID)
	if err != nil {
		a.internal(w, err)
		return
	}
	if hadMembership {
		a.auditUpdate(r.Context(), actor, "member.update", "membership", userID, u.Username, tenantID, old, saved)
	} else {
		a.auditEvent(r.Context(), actor, "member.add", "membership", userID, u.Username, tenantID, "type "+saved.Type)
	}
	writeJSON(w, http.StatusOK, saved)
}

// transferOwner reassigns the tenant's owner (TENANT-02). Reachable by tenant
// admins (tenantScoped), but only root or the CURRENT owner may actually
// transfer - an ADMIN cannot hand the tenant away. The new owner need not be a
// member; the previous owner keeps their membership (if any).
func (a *API) transferOwner(w http.ResponseWriter, r *http.Request, actor store.User) {
	tenantID := r.PathValue("id")
	var body struct {
		UserID string `json:"userId"`
	}
	if err := decodeStrict(r, &body); err != nil {
		writeErr(w, bodyStatus(err), "malformed request: expected {\"userId\": \"...\"}")
		return
	}
	t, err := a.st.GetTenant(r.Context(), tenantID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "tenant not found")
		return
	}
	if !actor.Root && t.OwnerID != actor.ID {
		writeErr(w, http.StatusForbidden, "transferring ownership requires root or the current owner")
		return
	}
	if _, err := a.st.GetUserByID(r.Context(), body.UserID); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "new owner: user not found")
		return
	}
	// Capture the outgoing owner's name for the audit before reassigning.
	oldOwnerName := ""
	if u, err := a.st.GetUserByID(r.Context(), t.OwnerID); err == nil {
		oldOwnerName = u.Username
	}
	if _, err := a.st.SetTenantOwner(r.Context(), tenantID, body.UserID); err != nil {
		a.internal(w, err)
		return
	}
	saved, err := a.st.GetTenant(r.Context(), tenantID)
	if err != nil {
		a.internal(w, err)
		return
	}
	// Enrich the same display fields as getTenant so the console can drop the
	// fresh tenant straight into its scope (creator + owner names).
	if u, err := a.st.GetUserByID(r.Context(), saved.CreatedBy); err == nil {
		saved.CreatedByName = u.Username
	}
	if u, err := a.st.GetUserByID(r.Context(), saved.OwnerID); err == nil {
		saved.OwnerName = u.Username
	}
	a.audit(r.Context(), store.AuditEvent{
		At: time.Now().Unix(), ActorID: actor.ID, ActorName: actor.Username, Action: "tenant.transfer-owner",
		Target: "tenant", TargetID: tenantID, TargetName: saved.Name, TenantID: tenantID,
		Changes: []store.FieldChange{{Field: "owner", From: oldOwnerName, To: saved.OwnerName}},
	})
	writeJSON(w, http.StatusOK, saved)
}

func (a *API) deleteMember(w http.ResponseWriter, r *http.Request, actor store.User) {
	tenantID, userID := r.PathValue("id"), r.PathValue("userId")
	if _, err := a.st.GetMembership(r.Context(), userID, tenantID); err != nil {
		writeErr(w, http.StatusNotFound, "membership not found")
		return
	}
	// Removing a membership never touches ownership (Tenant.OwnerID) - an owner
	// who was also a member simply becomes a non-member owner.
	if _, err := a.st.DeleteMembership(r.Context(), userID, tenantID); err != nil {
		a.internal(w, err)
		return
	}
	name := ""
	if u, err := a.st.GetUserByID(r.Context(), userID); err == nil {
		name = u.Username
	}
	a.auditEvent(r.Context(), actor, "member.remove", "membership", userID, name, tenantID, "")
	w.WriteHeader(http.StatusNoContent)
}

// ── global settings ──────────────────────────────────────────────────────────

// settingsPayload is the global level of the inheritable options - what tenant
// and membership overrides fall back to (TENANT-04/05). The "/" trap is NOT a
// setting: it is an ordinary catch-all route ordered last (ROUTE-10).
type settingsPayload struct {
	BusinessAccess store.BusinessAccess `json:"businessAccess"`
	SessionTTL     string               `json:"sessionTTL"`
	MFARequired    bool                 `json:"mfaRequired"` // gateway-wide second-factor policy (MFA-04)
	MFAEmailOTP    bool                 `json:"mfaEmailOtp"` // second-factor-by-mail fallback (MFA-02)
	// MFAPhoneApproval lets a sign-in be approved on a paired phone
	// (MOBILE-06), a second factor beside the code, in every edition: each
	// person adds a phone from their profile, through the push relay.
	MFAPhoneApproval bool `json:"mfaPhoneApproval"`
	// PhoneRelay is the last check of the push relay the approval goes
	// through (read only: the gateway writes it, every few minutes, while the
	// approval is on).
	PhoneRelay *phoneRelayState `json:"phoneRelay,omitempty"`
	// EmailSignin opens signing in with a mailed code INSTEAD of a password
	// (AUTH-16). Data plane only, and the second factor still runs behind it.
	EmailSignin     bool                       `json:"emailSignin"`
	PasskeysAllowed bool                       `json:"passkeysAllowed"` // gateway-wide passkey policy (AUTH-15)
	APITokens       bool                       `json:"apiTokens"`       // personal API tokens allowed (AUTH-16)
	TrustedBrowser  store.TrustedBrowserPolicy `json:"trustedBrowser"`  // remember-this-browser policy (MFA-03)
	SMTP            smtpPayload                `json:"smtp"`            // outbound e-mail (NOTIF-01)
	// SelfRegistration is the MASTER switch over every authority: off, a first
	// arrival creates no account anywhere. Which doors may create one is each
	// authority's own AutoCreate (Gateway, Authorities).
	SelfRegistration bool `json:"selfRegistration"`
	// ConfirmHours is how long a mailed confirmation link lives - a sign-up's
	// and a new address's (AUTH-22): 24, 48 or 168.
	ConfirmHours int `json:"confirmHours"`
	// AuthoritiesEnabled is read-only, and travels because this screen needs
	// it: self-registration mints a LOCAL account, so it says nothing useful
	// when no authority can answer at all. The authorities themselves are an
	// INFRA matter, which an app admin may not list, so the count comes from
	// here.
	AuthoritiesEnabled int `json:"authoritiesEnabled"`
	// RateLimit throttles the credential endpoints (SEC-10).
	RateLimit store.RateLimitPolicy `json:"rateLimit"`
	// PasswordPolicy is what a new password must satisfy (AUTH-10): length and
	// how many characters of each kind. Enforced where a password is TYPED -
	// sign-up, the forced change at first login, the profile, a reset link.
	PasswordPolicy store.PasswordPolicy `json:"passwordPolicy"`
	// PagesScheme imposes the flow pages' look: "" (the visitor decides),
	// "light" or "dark" (THEME-05).
	PagesScheme string `json:"pagesScheme"`
	// PageLayout is how those pages are ARRANGED (PAGE-02) - the name of a
	// built-in layout plus, for the two made of halves, which side the brand
	// takes.
	PageLayout store.PageLayout `json:"pageLayout"`
	// Portal is the navigation portal (PORTAL-01): the header-or-rail bar the
	// proxied applications wear, and the modules it lists. Off until an
	// operator builds one; the modules bind to UI routes and are filtered per
	// caller by those routes' access.
	Portal store.PortalConfig `json:"portal"`
	// Telemetry is read-only here: the screen that writes it is its own
	// endpoint (PUT /api/settings/telemetry), because turning an export on is
	// an Enterprise decision with its own refusal.
	Telemetry store.TelemetryConfig `json:"telemetry"`
	// DevMode was the installation-wide developer switch, retired: the dev
	// capability of each account decides alone (DEV-01). Accepted and ignored,
	// never sent, so a console tab opened before the upgrade can still save
	// this screen rather than being refused for a field it remembers.
	DevMode *bool `json:"devMode,omitempty"`
}

// smtpPayload is READ-ONLY context about outbound e-mail: who the recipient
// will see, and whether mail can go out at all.
//
// Nothing here is set from this screen. The address is not a free choice - a
// provider only lets you send as the account it authenticated - so it belongs
// to the relay (Infra, Mail relay); and the display name is the APPLICATION's
// name, from Branding. It used to be typed a second time here, next to a
// subject line that already read "Reset your <application> password": two
// names for one identity, free to disagree.
type smtpPayload struct {
	FromName string `json:"fromName,omitempty"`
	// Read-only mirrors of the relay, for context.
	RelayHost       string `json:"relayHost,omitempty"`
	RelayFrom       string `json:"relayFrom,omitempty"`
	Sender          string `json:"sender,omitempty"`
	RelayConfigured bool   `json:"relayConfigured"`
}

// loadSettingsPayload assembles the current global settings as the console sees
// them (SMTP password write-only). Shared by the GET handler and the audit's
// before-image on PUT.
func (a *API) loadSettingsPayload(ctx context.Context) (settingsPayload, error) {
	var p settingsPayload
	if err := a.st.GetSetting(ctx, store.SettingBusinessAccess, &p.BusinessAccess); err != nil {
		return p, err
	}
	if err := a.st.GetSetting(ctx, store.SettingSessionTTL, &p.SessionTTL); err != nil {
		return p, err
	}
	if err := a.st.GetSetting(ctx, store.SettingMFARequired, &p.MFARequired); err != nil {
		return p, err
	}
	p.MFAEmailOTP = a.st.MFAEmailOTPEnabled(ctx)
	p.MFAPhoneApproval = a.st.PhoneApprovalEnabled(ctx)
	var relay phoneRelayState
	if err := a.st.GetSetting(ctx, store.SettingPhoneRelay, &relay); err == nil {
		p.PhoneRelay = &relay
	}
	p.EmailSignin = a.st.EmailSigninEnabled(ctx)
	p.PasswordPolicy = a.st.GetPasswordPolicy(ctx)
	tb, err := a.st.GetTrustedBrowserPolicy(ctx)
	if err != nil {
		return p, err
	}
	p.TrustedBrowser = tb
	p.PasskeysAllowed = a.st.PasskeysAllowed(ctx)
	p.APITokens = a.st.APITokensAllowed(ctx)
	_ = a.st.GetSetting(ctx, store.SettingPagesScheme, &p.PagesScheme)
	p.PageLayout = store.DefaultPageLayout()
	_ = a.st.GetSetting(ctx, store.SettingPageLayout, &p.PageLayout)
	p.Portal = a.st.Portal(ctx)
	// Where traces go, RAW - references as references (OBS-04). Readable so
	// that "why am I seeing no traces" has an answer without a shell; not
	// writable by an agent, which is decided at the tool rather than here:
	// turning an export on points every span this gateway produces - route
	// names, endpoint templates, status codes, an operational map - at an
	// address in the request. That is a destination somebody decides.
	// A literal header is held back, as the telemetry screen holds it: this
	// read is open to every console account, and a collector's header is
	// most often its credential.
	p.Telemetry, _ = hideLiterals(a.st.RawTelemetry(ctx))
	smtp := a.st.GetSMTP(ctx)
	p.SMTP = smtpPayload{
		FromName: smtp.FromName, RelayHost: smtp.Host, RelayFrom: smtp.Address(),
		Sender: smtp.Sender(), RelayConfigured: smtp.Configured(),
	}
	reg := a.st.GetRegistrationPolicy(ctx)
	p.SelfRegistration = reg.Enabled
	p.ConfirmHours = reg.ConfirmHours

	if n, err := a.enabledAuthorities(ctx); err == nil {
		p.AuthoritiesEnabled = n
	}
	p.RateLimit = a.st.GetRateLimitPolicy(ctx)
	return p, nil
}

// enabledAuthorities counts the authorities that can actually authenticate
// someone, the local accounts included (AUTH-24): zero means nobody signs in
// to the data plane at all.
func (a *API) enabledAuthorities(ctx context.Context) (int, error) {
	all, err := a.st.ListAuthProviders(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range all {
		if p.Enabled {
			n++
		}
	}
	return n, nil
}

func (a *API) getSettings(w http.ResponseWriter, r *http.Request, _ store.User) {
	p, err := a.loadSettingsPayload(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *API) putSettings(w http.ResponseWriter, r *http.Request, actor store.User) {
	// Phone approval turned off: the accounts it was the only factor of are told.
	defer auth.PhoneApprovalWatch(r.Context(), a.st, a.Mailer)()
	// What is stored: the audit's before-image, and what the body is decoded
	// over (a second read, so the two never share a slice).
	before, err := a.loadSettingsPayload(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	p, err := a.loadSettingsPayload(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	// PARTIAL: a field the body does not name keeps its stored value. A
	// client written before a field existed - a script, an agent, an older
	// console tab - would otherwise switch a protection off by saving a
	// screen it never showed. Zero or false said out loud still applies.
	if err := decodeOver(r, &p); err != nil {
		writeErr(w, bodyStatus(err), "malformed settings: "+err.Error())
		return
	}
	// Checked before anything is written: a refusal must not leave half of
	// this screen saved.
	if err := store.SanitizeRegistration(&store.RegistrationPolicy{ConfirmHours: p.ConfirmHours}); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// A trusted-browser TTL, when set, must be a valid ISO-8601 duration.
	if p.TrustedBrowser.TTL != "" {
		if _, err := store.ParseISODuration(p.TrustedBrowser.TTL); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, "trusted-browser duration: "+err.Error())
			return
		}
	} else if p.TrustedBrowser.Allowed {
		writeErr(w, http.StatusUnprocessableEntity, "trusted-browser duration is required when trusted browsers are allowed")
		return
	}
	// The layout is checked here, with the rest, before anything is written:
	// refused after the hours and the policies were saved, it left half of
	// the screen applied.
	layout := p.PageLayout
	if err := store.SanitizePageLayout(&layout); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// Arranging the pages is part of white-label: making them look like the
	// integrator's product rather than ours - the same purchase as removing
	// the mark, so the same key.
	//
	// The gate is on the CHANGE, and that matters three times over. A settings
	// PUT carries the WHOLE payload, so every other screen sends the current
	// layout back untouched: refusing on the value would break saving a locale
	// on an unlicensed instance. A licence that lapses must keep serving what
	// was paid for - the model is perpetual, and an expired file silently
	// redrawing every customer's sign-in page is the "it worked yesterday"
	// this product refuses. And going back to the free default is always
	// allowed, or an instance could be stranded on a layout it cannot leave.
	current := store.DefaultPageLayout()
	_ = a.st.GetSetting(r.Context(), store.SettingPageLayout, &current)
	if layout != current && layout != store.DefaultPageLayout() {
		if err := edition.Require("arranging the built-in pages"); err != nil {
			writeErr(w, http.StatusUnprocessableEntity,
				"changing how the built-in pages are arranged "+err.Error()+
					" - the arrangement already in place keeps being served, and returning to the default one is always allowed")
			return
		}
	}
	// Working hours (TENANT-04) are internal control rather than security - no
	// attacker is stopped by opening hours - which is why they are sold while
	// MFA never will be. Gated on the WRITE only: a window already in place
	// keeps applying, licence or not.
	if err := a.requireBusinessHours(r.Context(), p.BusinessAccess, store.SettingBusinessAccess); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	// A zone the gateway does not know fails open at every sign-in, the same
	// check as an organisation's, a member's and an account's. On the change
	// only, like the edition gate: a window stored before this check must not
	// stop the rest of the screen from saving.
	if !businessAccessEqual(before.BusinessAccess, p.BusinessAccess) {
		if err := checkBusinessAccess(p.BusinessAccess); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	// Rate limiting (SEC-10): sane bounds; 0 attempts disables a limiter.
	if p.RateLimit.LoginAttempts < 0 || p.RateLimit.LoginAttempts > 1000 ||
		p.RateLimit.TotpAttempts < 0 || p.RateLimit.TotpAttempts > 100 ||
		p.RateLimit.AccountAttempts < 0 || p.RateLimit.AccountAttempts > 1000 {
		writeErr(w, http.StatusUnprocessableEntity,
			"rate limit attempts out of range (login 0-1000, totp 0-100, account 0-1000; 0 disables)")
		return
	}
	if p.RateLimit.LoginWindow == "" {
		p.RateLimit.LoginWindow = "PT15M"
	}
	if _, err := store.ParseISODuration(p.RateLimit.LoginWindow); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "rate limit window: "+err.Error())
		return
	}
	switch p.PagesScheme {
	case "", "light", "dark":
	default:
		writeErr(w, http.StatusUnprocessableEntity,
			"pages scheme "+p.PagesScheme+" is not allowed: use \"\" (the visitor decides), light or dark")
		return
	}
	// The portal (PORTAL-01) is validated against the routes as they are now:
	// every module must bind to a UI route, and an unknown one is refused
	// naming what is allowed. A route deleted LATER leaves a dangling
	// reference the served bar skips, and the stored portal lets it through.
	portal := p.Portal
	if err := store.RequirePortalMode(portal); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	routes, err := a.st.ListRoutes(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	stored := a.st.Portal(r.Context())
	if err := store.SanitizePortalConfig(&portal, routes, &stored); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// Everything above refuses; everything below writes, in ONE transaction:
	// a failure saves nothing, rather than half of this screen with an error
	// in the caller's hands.
	//
	// Nothing about the relay is written here: the address belongs to the relay
	// an infra admin owns, the display name is the application's own name
	// (Branding), and GetSMTP resolves vault references - storing what it
	// returns would replace "${smtp-password}" with the secret itself.
	if err := a.st.SetSettings(r.Context(),
		store.Setting{Key: store.SettingBusinessAccess, Value: p.BusinessAccess},
		store.Setting{Key: store.SettingSessionTTL, Value: p.SessionTTL},
		store.Setting{Key: store.SettingMFARequired, Value: p.MFARequired},
		store.Setting{Key: store.SettingMFAEmailOTP, Value: p.MFAEmailOTP},
		store.Setting{Key: store.SettingMFAPhoneApproval, Value: p.MFAPhoneApproval},
		store.Setting{Key: store.SettingEmailSignin, Value: p.EmailSignin},
		store.Setting{Key: store.SettingTrustedBrowser, Value: p.TrustedBrowser},
		// Bounded before it is stored: a length nobody can type would lock
		// every account out of its own password change, and this screen is
		// behind that same login.
		store.Setting{Key: store.SettingPasswordPolicy, Value: p.PasswordPolicy.Sanitize()},
		store.Setting{Key: store.SettingPasskeys, Value: p.PasskeysAllowed},
		store.Setting{Key: store.SettingAPITokens, Value: p.APITokens},
		store.Setting{Key: store.SettingRegistration, Value: store.RegistrationPolicy{
			Enabled: p.SelfRegistration, ConfirmHours: p.ConfirmHours}},
		store.Setting{Key: store.SettingRateLimit, Value: p.RateLimit},
		store.Setting{Key: store.SettingPagesScheme, Value: p.PagesScheme},
		store.Setting{Key: store.SettingPageLayout, Value: layout},
		store.Setting{Key: store.SettingPortal, Value: portal},
	); err != nil {
		a.internal(w, err)
		return
	}
	// The policy is part of every cached token decision.
	a.sm.TokenChanged("*")
	// Echoed back so the screen keeps its read-only context after a save.
	smtp := a.st.GetSMTP(r.Context())
	p.SMTP = smtpPayload{
		FromName: smtp.FromName, RelayHost: smtp.Host, RelayFrom: smtp.Address(),
		Sender: smtp.Sender(), RelayConfigured: smtp.Configured(),
	}
	p.DevMode = nil
	// The default route lives in the data plane's snapshot - apply on save.
	if err := a.reloadRouting(r.Context()); err != nil {
		a.internal(w, fmt.Errorf("saved, but reload failed: %w", err))
		return
	}
	// Read-only facts are answered by the server, never echoed back from the
	// payload: the console's copy was taken before this save and may already be
	// stale (an authority enabled meanwhile).
	if n, err := a.enabledAuthorities(r.Context()); err == nil {
		p.AuthoritiesEnabled = n
	}
	// Telemetry is read-only here (its own endpoint writes it): what a stale
	// tab sends back is not a change, and auditing it would record one that
	// never happened. The answer carries what is stored, too.
	p.Telemetry = before.Telemetry
	// Audit the changed knobs only (SMTP secrets redacted by the differ).
	a.auditUpdate(r.Context(), actor, "settings.update", "settings", "", "", "", before, p)
	writeJSON(w, http.StatusOK, p)
}

// ── helpers ──────────────────────────────────────────────────────────────────

func newID() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		panic(fmt.Sprintf("admin: id entropy unavailable: %v", err))
	}
	return hex.EncodeToString(raw)
}

func randomSecret() (string, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("admin: secret entropy unavailable: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// checkedPreferences refuses a time zone or a currency an application could
// not read: an IANA name, an ISO 4217 code, or nothing. Checked whether the
// preference is on or not - a value stored now travels the day it is.
func checkedPreferences(u store.User) error {
	if u.Timezone != "" {
		if _, err := time.LoadLocation(u.Timezone); err != nil {
			return fmt.Errorf("time zone %q is not allowed: an IANA name such as Europe/Paris or UTC", u.Timezone)
		}
	}
	return store.ValidCurrency(u.Currency)
}

// phoneRelayState is what the Security screen says of the push relay: the
// gateway's last check (internal/phone).
type phoneRelayState struct {
	OK      bool   `json:"ok"`
	At      string `json:"at"`
	Problem string `json:"problem,omitempty"`
}
