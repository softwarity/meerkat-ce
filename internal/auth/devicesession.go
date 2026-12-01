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

// DeviceGrant is what a paired device may do right now for its account, in
// the tenant it was paired in: the group to act in (the lone one in SINGLE
// mode, "" otherwise) and when the working hours close (0 for never).
type DeviceGrant struct {
	GroupID string
	Until   int64
}

// DeviceAccess is the one check every act of a paired device goes through -
// opening its web view, reading its menu, its notifications - the same a
// sign-in makes: the account enabled and inside its validity window, its
// membership and the tenant enabled, the working hours open, and the account
// still recognised by the authority it came from. A device key is a factor,
// not a pass around the rules: a contractor whose access ended yesterday
// stopped at the sign-in page and went on reading the gateway on the phone.
//
// Several groups in SINGLE mode: the device acts in none of them (GroupID ""),
// as there is no page on a phone to choose one. Roles granted through a group
// are then not seen, as before.
func (h *Handler) DeviceAccess(r *http.Request, userID, tenantID string) (DeviceGrant, error) {
	ctx := r.Context()
	u, err := h.st.GetUserByID(ctx, userID)
	if err != nil || !u.Enabled {
		return DeviceGrant{}, &ErrDeviceRefused{Reason: "this account is disabled: ask an administrator"}
	}
	if why := u.ValidityReason(time.Now()); why != "" {
		return DeviceGrant{}, &ErrDeviceRefused{Reason: why}
	}
	if tenantID != "" {
		m, err := h.st.GetMembership(ctx, userID, tenantID)
		if err != nil || !m.Enabled {
			return DeviceGrant{}, &ErrDeviceRefused{Reason: "this account is no longer a member of the tenant this device was paired in"}
		}
		if t, err := h.st.GetTenant(ctx, tenantID); err != nil || !t.Enabled {
			return DeviceGrant{}, &ErrDeviceRefused{Reason: "the tenant this device was paired in is disabled"}
		}
	}
	inHours, until := h.hours(ctx, userID, tenantID)
	if !inHours {
		return DeviceGrant{}, &ErrDeviceRefused{Reason: h.tr(r, "errOutsideHours")}
	}
	if ok, why := h.recognised(ctx, u, false); !ok {
		return DeviceGrant{}, &ErrDeviceRefused{Reason: why}
	}
	groupID, _ := h.groupForTenant(ctx, userID, tenantID)
	return DeviceGrant{GroupID: groupID, Until: until}, nil
}

// IssueDeviceSession opens a data-plane session for a paired device, in the
// tenant it was paired in: the same lifetime and the same hours as a sign-in
// there (TENANT-04, TENANT-05), and the group the tenant stamps when there is
// only one. The session carries the pairing, which ends it when removed. The
// cookie rides w; the redirect is the caller's.
//
// No second factor is asked: the device key is one, held by the device, and
// the pairing was made from a session that had answered both.
func (h *Handler) IssueDeviceSession(w http.ResponseWriter, r *http.Request, pairingID, userID, tenantID string) error {
	ctx := r.Context()
	grant, err := h.DeviceAccess(r, userID, tenantID)
	if err != nil {
		return err
	}
	u, err := h.st.GetUserByID(ctx, userID)
	if err != nil {
		return &ErrDeviceRefused{Reason: "this account is disabled: ask an administrator"}
	}
	ttl := 30 * time.Minute
	if iso, err := h.st.ResolveSessionTTL(ctx, userID, tenantID); err == nil {
		if d, err := store.ParseISODuration(iso); err == nil {
			ttl = d
		}
	}
	if _, err := h.sm.IssueForDevice(ctx, w, r, pairingID, userID, tenantID, grant.GroupID, ttl, LoginMethodDevice, grant.Until); err != nil {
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
