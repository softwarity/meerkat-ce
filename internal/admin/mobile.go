package admin

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/softwarity/meerkat/internal/mobile"
	"github.com/softwarity/meerkat/internal/notifier"
	"github.com/softwarity/meerkat/internal/store"
)

// The companion app on the control plane (MOBILE-03, MOBILE-04): the menu the
// app shows on a phone and on a tablet, the push relay's address, and a test
// push to one's own paired devices. Pairing and devices come next.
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
	var cfg store.MobileConfig
	if err := decodeStrict(r, &cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed mobile portal: "+err.Error())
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
