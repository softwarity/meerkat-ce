package admin

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/softwarity/meerkat/internal/store"
)

// Force a password change at the next sign-in (AUTH-10), for one account or
// for the whole installation.
//
// Distinct from a RESET on purpose: a reset replaces the password with a
// temporary one that has to be carried to its owner somehow, which is a phone
// call per person. This keeps the password everyone already knows and simply
// refuses to go further with it - the person signs in as usual and is sent
// straight to the change page.
//
// LOCAL accounts only, and the count says how many were touched. An account
// born at a directory or an OIDC provider has no password here to change:
// flagging it would send someone to a form that could not help them, in front
// of an authority that would let them in anyway.

// putMustChangePassword flags ONE account.
func (a *API) putMustChangePassword(w http.ResponseWriter, r *http.Request, actor store.User) {
	id := r.PathValue("id")
	target, err := a.st.GetUserByID(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if refusedRootTarget(w, actor, target, "flagging") {
		return
	}
	if target.PasswordHash == "" {
		writeErr(w, http.StatusUnprocessableEntity,
			"this account has no password here: it signs in through its authority, which owns its credentials")
		return
	}
	if err := a.st.SetMustChangePassword(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		a.internal(w, err)
		return
	}
	a.auditEvent(r.Context(), actor, "user.must-change-password", "user", id, target.Username, "",
		"must change password at next sign-in")
	writeJSON(w, http.StatusOK, map[string]int{"users": 1})
}

// postClearDev takes the dev capability from every account but root's: what a
// production gateway does once, instead of an installation-wide switch above
// the accounts. Root keeps its tooling, whatever it carries.
func (a *API) postClearDev(w http.ResponseWriter, r *http.Request, actor store.User) {
	n, err := a.st.ClearDevCapability(r.Context())
	if err != nil {
		a.internal(w, err)
		return
	}
	a.auditEvent(r.Context(), actor, "users.clear-dev", "user", "", "", "",
		fmt.Sprintf("the developer capability taken from %d accounts (root keeps its own)", n))
	writeJSON(w, http.StatusOK, map[string]int{"users": int(n)})
}

// postMustChangePasswordAll flags every local account - the answer to a leak,
// where the question is not which account but all of them.
//
// App-admin, like the one-account version beside it. It used to be root's on
// the grounds that it reaches every person at once, which is true and gives
// little power the capability does not already hold: an app-admin can flag any
// account but a root one, one by one, today. What this adds is speed during an
// incident, and that belongs to whoever is handling the identity side of it.
// The roots are flagged too: it keeps their password, and a leak does not ask
// whose account it reached.
//
// The ACTOR is spared. Being signed out of the console by one's own click, in
// the middle of an incident, is the wrong lesson at the wrong moment - and the
// admin can flag themselves from the list like anyone else.
func (a *API) postMustChangePasswordAll(w http.ResponseWriter, r *http.Request, actor store.User) {
	n, err := a.st.SetMustChangePasswordForAll(r.Context(), actor.ID)
	if err != nil {
		a.internal(w, err)
		return
	}
	// The kind is "user", singular, like every other event about an account:
	// this one touches all of them, which is what the ACTION says. A plural
	// kind of its own was a kind nothing else ever named - absent from the
	// trail's partition, and absent from what the live channel wakes.
	a.auditEvent(r.Context(), actor, "users.must-change-password", "user", "", "", "",
		"every local account must change its password at next sign-in")
	writeJSON(w, http.StatusOK, map[string]int{"users": int(n)})
}
