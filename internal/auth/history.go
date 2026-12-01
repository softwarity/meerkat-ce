package auth

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/session"

	"github.com/softwarity/meerkat/internal/store"
)

// Sign-in history: every COMPLETED login (password, password+code, passkey)
// is recorded and listed on /profile/history. A durable random cookie names
// the browser - its hash rides on each event so the list can badge the rows
// made from THIS browser, same spirit as the passkey/trusted-browser badges.

// browserCookieName() carries the durable browser identifier - an opaque random
// token with no authority whatsoever; only its hash is stored, per event.
// Suffixed per installation: the browser is named by ONE gateway's history.
func browserCookieName() string { return session.Suffixed("MEERKAT_BROWSER") }

// How a sign-in completed; stored per event, translated at display time.
const (
	loginMethodPassword = "password"
	loginMethodTOTP     = "totp" // password + code (challenge or forced enrolment)
	loginMethodPasskey  = "passkey"
	// A code mailed to the address, instead of a password (AUTH-16).
	loginMethodEmailCode = "email-code"
	// The same first factors, once a second one was answered too. Kept as
	// distinct values rather than a flag: the history shows ONE label per
	// sign-in, and "authority + code" is a different sentence from either.
	loginMethodExternalTOTP  = "external-totp"
	loginMethodPasskeyTOTP   = "passkey-totp"
	loginMethodEmailCodeTOTP = "email-code-totp"
	// The same first factors, approved on the paired phone (MOBILE-06).
	loginMethodPhone          = "phone"
	loginMethodExternalPhone  = "external-phone"
	loginMethodPasskeyPhone   = "passkey-phone"
	loginMethodEmailCodePhone = "email-code-phone"
)

func browserTokenOf(r *http.Request) string {
	if c, err := r.Cookie(session.ForScheme(browserCookieName(), r)); err == nil {
		return c.Value
	}
	return ""
}

// clientIP is the caller as the gateway is entitled to believe it: the TCP
// peer, or what a TRUSTED proxy's X-Forwarded-For says (filters.ClientIP). The
// rule lives in internal/filters because the rate limiter reads it too, and who
// gets counted and what a history shows must not drift apart.
func clientIP(r *http.Request) string { return filters.ClientIP(r) }

// countryOf captures the viewer country a fronting CDN/LB resolved, when one
// did: the gateway is offline-first and never calls a GeoIP service itself.
// Cloudflare's "XX" (unknown) and "T1" (Tor) are treated as no answer.
func countryOf(r *http.Request) string {
	for _, name := range []string{"CF-IPCountry", "CloudFront-Viewer-Country", "X-Geo-Country"} {
		v := strings.ToUpper(strings.TrimSpace(r.Header.Get(name)))
		if len(v) == 2 && v != "XX" && v != "T1" {
			return v
		}
	}
	return ""
}

// recordLogin appends a sign-in event, minting the browser cookie on first
// sight. Best-effort: history must never fail a login. Call it BEFORE the
// redirect is written so the cookie can still ride the response.
func (h *Handler) recordLogin(w http.ResponseWriter, r *http.Request, userID, tenantID, method string) {
	token := browserTokenOf(r)
	if token == "" {
		t, err := randToken()
		if err != nil {
			slog.Warn("browser token mint failed", "err", err)
		} else {
			token = t
			http.SetCookie(w, &http.Cookie{
				Name: session.ForScheme(browserCookieName(), r), Value: token, Path: "/",
				HttpOnly: true, Secure: filters.Secure(r), SameSite: http.SameSiteLaxMode,
				MaxAge: 2 * 365 * 24 * 3600,
			})
		}
	}
	// The peer beside the address when they differ: the record says on whose
	// word the address was believed. The person's own history page shows the
	// address alone - an Ingress's pod address means nothing to them - and the
	// console, where an administrator reads it, shows both.
	ip, peer := filters.ClientAndPeer(r)
	e := store.LoginEvent{
		ID:      randomID(),
		Method:  method,
		Label:   browserLabel(r),
		IP:      ip,
		Peer:    peer,
		Country: countryOf(r),
		At:      time.Now().Unix(),
		// The tenant when it is already known; chosen next, the choice
		// writes it on this line (recordTenant).
		TenantID: tenantID,
	}
	if token != "" {
		e.BrowserHash = hashTrust(token)
	}
	if err := h.st.AddLoginEvent(r.Context(), e, userID); err != nil {
		slog.Warn("sign-in history record failed", "user", userID, "err", err)
	}
	// And the security trail (AUD-01): the history above is the person's own,
	// deleted with them; this line is the administrator's, and outlives them.
	// The organisation when it is already known - a person with one - and
	// empty when it is chosen next: that choice writes its own line.
	h.securityOfIn(r, secSignin, userID, tenantID, method)
}

// recordTenant writes the tenant a session entered into the sign-in history,
// which is what a tenant's administrators read. from is the tenant the
// session held before. Resolved right after the sign-in (from empty), it goes
// on the sign-in's own line; a switch later in the session is a line of its
// own; the same tenant chosen again is nothing new. Best-effort, like
// recordLogin.
func (h *Handler) recordTenant(r *http.Request, userID, from, tenantID string) {
	if from == tenantID {
		return
	}
	if from == "" {
		stamped, err := h.st.StampLoginTenant(r.Context(), userID, tenantID)
		if err != nil {
			slog.Warn("sign-in history tenant not recorded", "user", userID, "err", err)
			return
		}
		if stamped {
			return
		}
	}
	ip, peer := filters.ClientAndPeer(r)
	e := store.LoginEvent{
		ID: randomID(), Method: store.LoginMethodTenant, Label: browserLabel(r),
		IP: ip, Peer: peer, Country: countryOf(r), At: time.Now().Unix(), TenantID: tenantID,
	}
	if token := browserTokenOf(r); token != "" {
		e.BrowserHash = hashTrust(token)
	}
	if err := h.st.AddLoginEvent(r.Context(), e, userID); err != nil {
		slog.Warn("sign-in history tenant switch not recorded", "user", userID, "err", err)
	}
}

// ---- the /profile/history page ----

var profileHistoryPage = flowPage("profile-history", profileHistoryBody)

type profileHistoryData struct {
	flowChrome
	Events []loginEventView
}

// loginEventView is one history row, pre-formatted: the browser label, the
// localized method chip, the IP - country line, the localized timestamp.
type loginEventView struct {
	Label   string
	Method  string
	Meta    string // "IP - country", possibly empty
	When    moment
	Current bool
}

const profileHistoryBody = `    <style>
      /* min-width in REMS, not zero: the two pills beside it never wrap, so a
         zero floor let them squeeze this column to nothing and the address
         broke one character per line. Found by previewing the longest method
         name the catalogue has - which is what that preview is for. */
      .lh-lines { flex: 1; min-width: 7.5rem; display: grid; gap: 3px; text-align: start; }
      .lh-label { font-size: .88rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      /* the current browser needs no browser/os/ip - we ARE on it */
      .lh-label.here { color: var(--mk-tertiary); font-weight: 500; }
      .lh-meta {
        font-family: var(--mk-mono); font-size: .66rem;
        color: var(--mk-on-surface-variant); overflow-wrap: anywhere;
      }
      .lh-method {
        font-family: var(--mk-mono); font-size: .58rem; letter-spacing: .1em;
        text-transform: uppercase; color: var(--mk-on-surface-variant);
        padding: 3px 9px; border-radius: 999px; white-space: nowrap;
        border: 1px solid var(--mk-outline);
        /* Last to give way, and by an ellipsis rather than by pushing the row:
           a translation can be half again as long as the English. */
        min-width: 0; overflow: hidden; text-overflow: ellipsis;
      }
      .lh-when {
        font-family: var(--mk-mono); font-size: .68rem;
        color: var(--mk-on-surface-variant); white-space: nowrap;
      }
      .hint-line { margin: 0; padding: 8px 0 12px; font-size: .74rem; color: var(--mk-on-surface-variant); }
    </style>
    <div class="panel">
      <h2>{{.T.signinHistory}}</h2>
      <div class="rows">
      {{range .Events}}
      <div class="row">
        <div class="lh-lines">
          <span class="lh-label{{if .Current}} here{{end}}">{{.Label}}</span>
          {{if .Meta}}<span class="lh-meta">{{.Meta}}</span>{{end}}
        </div>
        <span class="lh-method">{{.Method}}</span>
        <span class="lh-when">{{.When.HTML}}</span>
      </div>
      {{else}}
      <p class="hint-line">{{.T.historyEmpty}}</p>
      {{end}}
      </div>
    </div>
    <p class="back"><a href="/profile/security">{{.T.back}}</a></p>
`

// showProfileHistory renders the sign-in history, reached from Security.
func (h *Handler) showProfileHistory(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	data := profileHistoryData{flowChrome: listChrome(h.flowData(r, "titleHistory"))}
	// Times in the zone the person chose, else their browser's (when.go).
	loc := h.readerZone(r.Context(), sess.UserID)
	currentHash := ""
	if token := browserTokenOf(r); token != "" {
		currentHash = hashTrust(token)
	}
	events, err := h.st.ListLoginEvents(r.Context(), sess.UserID)
	if err != nil {
		slog.Warn("sign-in history list failed", "user", sess.UserID, "err", err)
	}
	for _, e := range events {
		// A tenant switch is not a sign-in: it is kept for the tenant's
		// administrators, and the person's own page lists the sign-ins.
		if e.Method == store.LoginMethodTenant {
			continue
		}
		current := e.BrowserHash != "" && e.BrowserHash == currentHash
		v := loginEventView{
			Method:  h.tr(r, methodKey(e.Method)),
			When:    momentOf(e.At, loc),
			Current: current,
		}
		if current {
			// We ARE this browser: no need to name the browser/OS/IP.
			v.Label = h.tr(r, "thisBrowser")
		} else {
			v.Label = e.Label
			var meta []string
			if e.IP != "" {
				meta = append(meta, e.IP)
			}
			if e.Country != "" {
				meta = append(meta, e.Country)
			}
			v.Meta = strings.Join(meta, " - ")
		}
		data.Events = append(data.Events, v)
	}
	writeFlow(w, profileHistoryPage, data, http.StatusOK)
}

func methodKey(method string) string {
	switch method {
	case loginMethodTOTP:
		return "methodTotp"
	case loginMethodPasskey:
		return "methodPasskey"
	case loginMethodPasskeyTOTP:
		return "methodPasskeyTotp"
	case loginMethodExternal:
		return "methodExternal"
	case loginMethodExternalTOTP:
		return "methodExternalTotp"
	case loginMethodEmailCode:
		return "methodEmailCode"
	case loginMethodEmailCodeTOTP:
		return "methodEmailCodeTotp"
	case loginMethodPhone:
		return "methodPhone"
	case loginMethodExternalPhone:
		return "methodExternalPhone"
	case loginMethodPasskeyPhone:
		return "methodPasskeyPhone"
	case loginMethodEmailCodePhone:
		return "methodEmailCodePhone"
	default:
		return "methodPassword"
	}
}

// withSecondFactor names the pair: the door someone came through, and the code
// they answered on top of it.
func withSecondFactor(first string) string {
	switch first {
	case loginMethodExternal:
		return loginMethodExternalTOTP
	case loginMethodPasskey:
		return loginMethodPasskeyTOTP
	case loginMethodEmailCode:
		return loginMethodEmailCodeTOTP
	default:
		return loginMethodTOTP
	}
}

// withPhone names the pair when the second factor was the phone's approval.
func withPhone(first string) string {
	switch first {
	case loginMethodExternal:
		return loginMethodExternalPhone
	case loginMethodPasskey:
		return loginMethodPasskeyPhone
	case loginMethodEmailCode:
		return loginMethodEmailCodePhone
	default:
		return loginMethodPhone
	}
}
