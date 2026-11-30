package auth

import (
	"errors"
	"net/http"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// LoginMethodDevice names a session a paired device opened with its key
// (MOBILE-02): no password was typed, the device key signed the request, and
// the pairing it belongs to was confirmed by the person signed in on the web.
const LoginMethodDevice = "device"

// ErrDeviceRefused says why a paired device gets no session: the account or
// the tenant stopped letting it in, or the hours are closed. The message is
// the person's to read, in the app.
type ErrDeviceRefused struct{ Reason string }

func (e *ErrDeviceRefused) Error() string { return e.Reason }

// IssueDeviceSession opens a data-plane session for a paired device, in the
// tenant it was paired in: the same lifetime and the same hours as a sign-in
// there (TENANT-04, TENANT-05), and the group the tenant stamps when there is
// only one. The cookie rides w; the redirect is the caller's.
//
// No second factor is asked: the device key is one, held by the device, and
// the pairing was made from a session that had answered both.
func (h *Handler) IssueDeviceSession(w http.ResponseWriter, r *http.Request, userID, tenantID string) error {
	ctx := r.Context()
	u, err := h.st.GetUserByID(ctx, userID)
	if err != nil || !u.Enabled {
		return &ErrDeviceRefused{Reason: "this account is disabled: ask an administrator"}
	}
	if tenantID != "" {
		m, err := h.st.GetMembership(ctx, userID, tenantID)
		if err != nil || !m.Enabled {
			return &ErrDeviceRefused{Reason: "this account is no longer a member of the tenant this device was paired in"}
		}
		if t, err := h.st.GetTenant(ctx, tenantID); err != nil || !t.Enabled {
			return &ErrDeviceRefused{Reason: "the tenant this device was paired in is disabled"}
		}
	}
	inHours, until := h.hours(ctx, userID, tenantID)
	if !inHours {
		return &ErrDeviceRefused{Reason: h.tr(r, "errOutsideHours")}
	}
	ttl := 30 * time.Minute
	if iso, err := h.st.ResolveSessionTTL(ctx, userID, tenantID); err == nil {
		if d, err := store.ParseISODuration(iso); err == nil {
			ttl = d
		}
	}
	groupID, _ := h.groupForTenant(ctx, userID, tenantID)
	if _, err := h.sm.IssueWithin(ctx, w, r, userID, tenantID, groupID, ttl, "", "", LoginMethodDevice, until); err != nil {
		return errors.New("the session could not be opened")
	}
	_ = h.st.TouchLastConnection(ctx, userID)
	// The account's language and light or dark choice, which the app's menu
	// sets: its pages wear them. Unlike a browser's sign-in, an account that
	// follows the phone says so, or a choice taken back would stay.
	lang := http.Cookie{Name: langCookie, Value: u.Locale, Path: "/", MaxAge: int((365 * 24 * time.Hour).Seconds()), SameSite: http.SameSiteLaxMode}
	if u.Locale == "" {
		lang.MaxAge = -1
	}
	http.SetCookie(w, &lang)
	scheme := u.Scheme
	if scheme == "" {
		scheme = "auto"
	}
	http.SetCookie(w, &http.Cookie{Name: schemeCookie, Value: scheme, Path: "/", MaxAge: int((365 * 24 * time.Hour).Seconds()), SameSite: http.SameSiteLaxMode})
	return nil
}
