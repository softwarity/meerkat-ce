package admin

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/mobile"
	"github.com/softwarity/meerkat/internal/notifier"
	"github.com/softwarity/meerkat/internal/store"
)

// The companion app on the control plane (MOBILE-03, MOBILE-04): the menu the
// app shows on a phone and on a tablet, and a test push to one's own paired
// devices. Pairing and devices come next.
//
// Mounted on every image, and answering 404 on the community one, like the
// notifications: the screen asks whether the feature is here before drawing
// anything.

func (a *API) registerMobile(mux Mux) {
	mux.Handle("GET /api/mobile/portal", a.appAdmin(a.mobileLinked(a.getMobilePortal)))
	mux.Handle("PUT /api/mobile/portal", a.appAdmin(a.mobileLinked(a.putMobilePortal)))
	// The channel end to end, phone in hand: a push to the caller's own
	// devices, at once, and what the relay said of each.
	mux.Handle("POST /api/mobile/test", a.appAdmin(a.mobileLinked(a.testMobilePush)))
	// The phone test address (MOBILE-08): a temporary public address for
	// trying the app on a gateway with no public name, opened for a set
	// length. Closing what is not open is no error.
	mux.Handle("GET /api/mobile/test-address", a.appAdmin(a.mobileLinked(a.getMobileTestAddress)))
	mux.Handle("POST /api/mobile/test-address", a.appAdmin(a.mobileLinked(a.openMobileTestAddress)))
	mux.Handle("DELETE /api/mobile/test-address", a.appAdmin(a.mobileLinked(a.closeMobileTestAddress)))

	// The phones paired with an account: every tenant for root and the app
	// admins, one tenant's for its administrators. Removing one ends the
	// sessions its app opened.
	mux.Handle("GET /api/users/{id}/pairings", a.appAdmin(a.mobileLinked(a.userPairings)))
	mux.Handle("DELETE /api/users/{id}/pairings/{pairingId}", a.appAdmin(a.mobileLinked(a.deleteUserPairing)))
	mux.Handle("GET /api/tenants/{id}/members/{userId}/pairings", a.tenantScoped(a.mobileLinked(a.memberPairings)))
	mux.Handle("DELETE /api/tenants/{id}/members/{userId}/pairings/{pairingId}", a.tenantScoped(a.mobileLinked(a.deleteMemberPairing)))
}

func (a *API) userPairings(w http.ResponseWriter, r *http.Request, _ store.User) {
	userID := r.PathValue("id")
	if _, err := a.st.GetUserByID(r.Context(), userID); err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	a.writePairings(w, r, userID, "")
}

func (a *API) deleteUserPairing(w http.ResponseWriter, r *http.Request, actor store.User) {
	target, err := a.st.GetUserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	a.removePairing(w, r, actor, target, "")
}

// pairingMember is the member a tenant's administrator acts on, or false
// once it answered: a member of THIS tenant, and not an account that holds a
// capability of this gateway - the same line as its sign-ins and its password.
func (a *API) pairingMember(w http.ResponseWriter, r *http.Request, actor store.User, what string) (store.User, bool) {
	tenantID, userID := r.PathValue("id"), r.PathValue("userId")
	if _, err := a.st.GetMembership(r.Context(), userID, tenantID); err != nil {
		writeErr(w, http.StatusNotFound, "member not found")
		return store.User{}, false
	}
	target, err := a.st.GetUserByID(r.Context(), userID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return store.User{}, false
	}
	if refusedCapabilityHolder(w, actor, target, what) {
		return store.User{}, false
	}
	return target, true
}

func (a *API) memberPairings(w http.ResponseWriter, r *http.Request, actor store.User) {
	target, ok := a.pairingMember(w, r, actor, "reading the paired phones of")
	if !ok {
		return
	}
	a.writePairings(w, r, target.ID, r.PathValue("id"))
}

func (a *API) deleteMemberPairing(w http.ResponseWriter, r *http.Request, actor store.User) {
	target, ok := a.pairingMember(w, r, actor, "removing a paired phone of")
	if !ok {
		return
	}
	a.removePairing(w, r, actor, target, r.PathValue("id"))
}

// writePairings answers an account's phones, in one tenant when tenantID is
// set: a device is paired in the tenant its session was in, and another
// tenant's devices are not this tenant's administrators' to see.
func (a *API) writePairings(w http.ResponseWriter, r *http.Request, userID, tenantID string) {
	all, err := a.st.ListMobilePairings(r.Context(), userID, time.Now().Unix())
	if err != nil {
		a.internal(w, err)
		return
	}
	out := make([]store.MobilePairing, 0, len(all))
	for _, p := range all {
		if tenantID == "" || p.TenantID == tenantID {
			out = append(out, p)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// removePairing forgets one of target's devices, in tenantID only when set,
// and ends the sessions its app opened.
func (a *API) removePairing(w http.ResponseWriter, r *http.Request, actor, target store.User, tenantID string) {
	ctx := r.Context()
	p, err := a.st.GetMobilePairing(ctx, r.PathValue("pairingId"))
	if err != nil || p.UserID != target.ID || (tenantID != "" && p.TenantID != tenantID) {
		writeErr(w, http.StatusNotFound, "no such paired phone for "+target.Username+
			": list them with GET on the pairings of this account")
		return
	}
	if err := a.st.RemoveMobilePairing(ctx, p.ID); err != nil {
		a.internal(w, err)
		return
	}
	a.auditEvent(ctx, actor, "mobile.pairing.removed", "mobile", p.ID, p.Name, p.TenantID,
		"paired phone of "+target.Username+" removed by an administrator")
	w.WriteHeader(http.StatusNoContent)
}

// mobileLinked refuses on an image that does not carry the companion app.
func (a *API) mobileLinked(next userHandler) userHandler {
	return func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if !mobile.Linked() {
			writeErr(w, http.StatusNotFound, "the mobile app is part of the Enterprise edition, and this is the Community edition")
			return
		}
		next(w, r, actor)
	}
}

func (a *API) getMobilePortal(w http.ResponseWriter, r *http.Request, _ store.User) {
	writeJSON(w, http.StatusOK, a.st.Mobile(r.Context()))
}

func (a *API) putMobilePortal(w http.ResponseWriter, r *http.Request, actor store.User) {
	ctx := r.Context()
	// The app turned off takes phone approval with it: the accounts it was
	// the only factor of are told.
	defer auth.PhoneApprovalWatch(ctx, a.st, a.Mailer)()
	var cfg store.MobileConfig
	if err := decodeStrict(r, &cfg); err != nil {
		writeErr(w, bodyStatus(err), "malformed mobile portal: "+err.Error())
		return
	}
	routes, err := a.st.ListRoutes(ctx)
	if err != nil {
		a.internal(w, err)
		return
	}
	before := a.st.Mobile(ctx)
	if err := store.SanitizeMobileConfig(&cfg, routes, &before); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := a.st.SetSetting(ctx, store.SettingMobile, cfg); err != nil {
		a.internal(w, err)
		return
	}
	a.auditUpdate(ctx, actor, "mobile.portal", "mobile", "", "portal", "", before, cfg)
	writeJSON(w, http.StatusOK, cfg)
}

func (a *API) testMobilePush(w http.ResponseWriter, r *http.Request, actor store.User) {
	if a.Notify == nil || !notifier.Linked() {
		writeErr(w, http.StatusNotFound, "notifications are part of the Enterprise edition, and this is the Community edition")
		return
	}
	ctx := r.Context()
	out, err := a.Notify.TestPush(ctx, actor)
	if err != nil {
		var rf *notifier.Refusal
		if errors.As(err, &rf) {
			writeErr(w, rf.Status, rf.Message)
			return
		}
		a.internal(w, err)
		return
	}
	accepted := 0
	for _, res := range out.Results {
		if res.Status == "accepted" {
			accepted++
		}
	}
	a.auditEvent(ctx, actor, "mobile.test", "mobile", "", "test push", "",
		fmt.Sprintf("%d devices, %d accepted by the push relay", out.Devices, accepted))
	writeJSON(w, http.StatusOK, out)
}

// mobileTest is the phone test address, or false once it answered 404.
func (a *API) mobileTest(w http.ResponseWriter) (mobile.TestAddress, bool) {
	if a.MobileTest == nil {
		writeErr(w, http.StatusNotFound, "the phone test address is part of the Enterprise edition, and this is the Community edition")
		return nil, false
	}
	return a.MobileTest, true
}

func (a *API) getMobileTestAddress(w http.ResponseWriter, r *http.Request, _ store.User) {
	if t, ok := a.mobileTest(w); ok {
		writeJSON(w, http.StatusOK, t.Status(r.Context()))
	}
}

// openMobileTestAddress opens it, and waits for cloudflared to give its
// address: up to 45 seconds. The opening and the close are trailed by the
// implementation, which closes on its own too (its time, the tunnel dying).
func (a *API) openMobileTestAddress(w http.ResponseWriter, r *http.Request, actor store.User) {
	t, ok := a.mobileTest(w)
	if !ok {
		return
	}
	var body struct {
		Minutes int `json:"minutes"`
	}
	if err := decodeStrict(r, &body); err != nil {
		writeErr(w, bodyStatus(err), `the body must be {"minutes": 15, 30, 60, 120 or 240}: `+err.Error())
		return
	}
	out, err := t.Open(r.Context(), body.Minutes, actor)
	if err != nil {
		a.mobileTestRefused(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) closeMobileTestAddress(w http.ResponseWriter, r *http.Request, actor store.User) {
	t, ok := a.mobileTest(w)
	if !ok {
		return
	}
	out, err := t.Close(r.Context(), actor)
	if err != nil {
		a.mobileTestRefused(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) mobileTestRefused(w http.ResponseWriter, err error) {
	var rf *mobile.Refusal
	if errors.As(err, &rf) {
		writeErr(w, rf.Status, rf.Message)
		return
	}
	a.internal(w, err)
}
