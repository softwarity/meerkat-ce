package auth

import (
	"context"
	"net/http"
)

// The companion app's page of the profile (MOBILE-02) is drawn by Enterprise
// code (ee/mobile); the profile only links to it. mobileProfile says whether
// to: nil in the community image, which has no such page.
var mobileProfile func(ctx context.Context) bool

// RegisterMobileProfile is how ee/mobile says the profile offers its page,
// and when: only while a format of the mobile portal is on.
func RegisterMobileProfile(offered func(ctx context.Context) bool) { mobileProfile = offered }

// MobileHere says whether the page this request comes from may be opened on
// the person's phone (MOBILE-09): the companion app is offered, and the
// session acts in a tenant (a pairing is made in one). The portal bar and the
// account button then carry an entry that leads to the Mobile app page with
// this page named, whose code opens it on the phone.
func (h *Handler) MobileHere(r *http.Request) bool {
	if h.adminPlane || mobileProfile == nil || !mobileProfile(r.Context()) {
		return false
	}
	sess, err := h.sm.Resolve(r.Context(), r)
	if err != nil || sess.Pending != "" || sess.TokenID != "" {
		return false
	}
	return h.st.SessionTenant(r.Context(), sess.UserID, sess.TenantID) != ""
}
