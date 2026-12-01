package session

import (
	"context"
	"net/http"
	"strings"
)

// The cookies that are Meerkat's credentials, or state of one of its flows:
// the ONE list the gateway reads to keep them from an application (an
// upstream sees the identity a route forwards, never what Meerkat keeps to
// establish it). A cookie the gateway sets is added here, or it reaches every
// application behind the gateway.
//
// Two kinds, after how the name is built:
//
//   - installationCookies are this installation's own (Suffixed): a session,
//     its readable deadline, a trusted browser, the browser's history mark.
//     Only THIS installation's spelling (and the bare one older versions set)
//     is Meerkat's here: another Meerkat published behind a route keeps its
//     own sessions.
//   - flowCookies are the same name for every installation: an email sign-in
//     in progress, an external sign-in attempt, a mailed code, the passkey
//     hint, the maintenance door.
//
// What is NOT here, on purpose: the visitor's preferences, MEERKAT_LANG and
// MEERKAT_SCHEME. They are the person's choice, not a credential, and an
// application may well render in the language its visitor picked.
var (
	installationCookies = []string{
		"MEERKAT_SESSION", "MEERKAT_ADMIN_SESSION",
		"MEERKAT_UNTIL", "MEERKAT_ADMIN_UNTIL",
		"MEERKAT_TRUST", "MEERKAT_BROWSER",
	}
	flowCookies = []string{
		"MEERKAT_SIGNIN", "MEERKAT_AUTH", "MEERKAT_MAILCODE", "MEERKAT_PASSKEY",
		"meerkat_maintenance_bypass",
	}
)

// uiSimCookiePrefix starts the cookie of one route's UI test (one per route,
// named after a hash of its id), suffixed like a session.
const uiSimCookiePrefix = "MEERKAT_UISIM_"

// IsGatewayCookie says whether a cookie of that name is Meerkat's, on either
// scheme (the __Host- spelling is the same cookie set over HTTPS).
func IsGatewayCookie(name string) bool {
	name = strings.TrimPrefix(name, SecurePrefix)
	if !strings.HasPrefix(name, "MEERKAT_") && !strings.HasPrefix(name, "meerkat_") {
		return false
	}
	for _, base := range flowCookies {
		if name == base {
			return true
		}
	}
	for _, base := range installationCookies {
		if name == base || name == Suffixed(base) {
			return true
		}
	}
	if rest, ok := strings.CutPrefix(name, uiSimCookiePrefix); ok {
		// Bare: <hash>. This installation's: <hash>_<suffix>.
		hash, suffix, suffixed := strings.Cut(rest, "_")
		return hash != "" && (!suffixed || (cookieSuffix != "" && suffix == cookieSuffix))
	}
	return false
}

// HasGatewayCookie says whether a request's Cookie header carries any of
// Meerkat's cookies. It reads the names in place, without building the
// cookies: it runs on every proxied request, and most carry none.
func HasGatewayCookie(h http.Header) bool {
	for _, line := range h.Values("Cookie") {
		for line != "" {
			var part string
			part, line, _ = strings.Cut(line, ";")
			name, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if IsGatewayCookie(name) {
				return true
			}
		}
	}
	return false
}

// StripGatewayCookies removes Meerkat's cookies from a request's Cookie
// header and keeps every other one exactly as the browser wrote it: an
// application's cookie the standard library would refuse to parse is still
// the application's.
func StripGatewayCookies(h http.Header) {
	lines := h.Values("Cookie")
	if len(lines) == 0 {
		return
	}
	var kept []string
	for _, line := range lines {
		for line != "" {
			var part string
			part, line, _ = strings.Cut(line, ";")
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			name, _, _ := strings.Cut(part, "=")
			if !IsGatewayCookie(name) {
				kept = append(kept, part)
			}
		}
	}
	h.Del("Cookie")
	if len(kept) > 0 {
		h.Set("Cookie", strings.Join(kept, "; "))
	}
}

// HasAPIToken says whether a request carries an "Authorization: Bearer mk_..."
// header at all: the cheap test before asking whether the token is live.
func HasAPIToken(r *http.Request) bool {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && strings.HasPrefix(strings.TrimSpace(raw), apiTokenPrefix)
}

// HasMeerkatToken says whether the request's Authorization header holds a
// value shaped exactly like a token Meerkat mints ("mk_" and 43 base64url
// characters), live or not. Such a value is Meerkat's whatever the gateway
// thinks of it: an expired, revoked or misplaced token must not reach an
// application either, which would hold a credential that was never its own.
func HasMeerkatToken(r *http.Request) bool {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	body, ok := strings.CutPrefix(strings.TrimSpace(raw), apiTokenPrefix)
	if !ok || len(body) != 43 {
		return false
	}
	for _, c := range body {
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
		if !letter && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// AuthenticatesWithToken says whether the request's Authorization header is a
// Meerkat API token this plane accepts: one the gateway authenticates the
// caller with, and therefore Meerkat's to keep. A Bearer value Meerkat does
// not accept is left to the application it was meant for.
func (m *Manager) AuthenticatesWithToken(ctx context.Context, r *http.Request) bool {
	if m == nil || !HasAPIToken(r) {
		return false
	}
	_, ok := m.resolveToken(ctx, r)
	return ok
}
