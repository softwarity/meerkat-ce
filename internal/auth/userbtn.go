package auth

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/softwarity/meerkat/internal/evalmark"
	"github.com/softwarity/meerkat/internal/store"
)

// The <meerkat-user-button> web component (UIF): a self-contained vanilla
// custom element the gateway injects into UI routes' pages. It fetches its
// data (and localized labels) from /meerkat/user-button.json, and interacts
// with the gateway's own endpoints: profile, tenant switch, language and
// color-scheme cookies, logout. Everything is same-origin and offline-first.

// registerUserButton mounts the component's endpoints on the DATA plane.
func (h *Handler) registerUserButton(mux routes) {
	mux.HandleFunc("GET /meerkat/user-button.js", h.userButtonJS)
	mux.HandleFunc("GET /meerkat/user-button.json", h.userButtonJSON)
	mux.HandleFunc("GET /meerkat/page.js", h.pageJS)
	// One route's scheme script, named in the query - see schemeJS.
	mux.HandleFunc("GET /meerkat/scheme.js", h.schemeJS)
	mux.HandleFunc("POST /meerkat/locale", h.setLocale)
	mux.HandleFunc("POST /meerkat/scheme", h.setScheme)
}

// setLocale records the language someone picked from the button's menu on
// their ACCOUNT (I18N-04). The cookie already carries the choice for this
// browser; this is what makes it follow them to the next one, and what finally
// sends their transactional mail in the language they chose rather than the one
// an administrator typed.
//
// Only a code the APPLICATION offers is accepted: the field feeds a catalogue
// lookup and a header, so an arbitrary string has no business in it. Anonymous
// callers get a quiet 204 - the cookie did the work, and there is no account to
// write to.
func (h *Handler) setLocale(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Locale string `json:"locale"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		http.Error(w, "malformed body", http.StatusBadRequest)
		return
	}
	code := strings.TrimSpace(body.Locale)
	// Against what the ROUTES speak, which is the offer itself: the menu this
	// came from was drawn from the same list, so anything else is a forged
	// request rather than a stale page.
	if !containsFold(h.offeredLanguages(), code) {
		http.Error(w, "not one of the languages this gateway's routes speak", http.StatusUnprocessableEntity)
		return
	}
	sess, err := h.browserSession(r)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := h.st.SetUserLocale(r.Context(), sess.UserID, code); err != nil {
		http.Error(w, "could not store the language", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setScheme records the light/dark choice on the ACCOUNT, exactly as
// setLocale records the language (THEME-05). Both switches sit side by side in
// the same bar, and behaving differently is what nobody can explain: one would
// follow you to another machine and the other would not.
//
// Signed out - which most of the flow pages are - it answers 204 and only the
// cookie remains, which is all there is to remember.
func (h *Handler) setScheme(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Scheme string `json:"scheme"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		http.Error(w, "malformed body", http.StatusBadRequest)
		return
	}
	sess, err := h.browserSession(r)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := h.st.SetUserScheme(r.Context(), sess.UserID, body.Scheme); err != nil {
		// The store names what it allows; a value from a page that invented one
		// is a bad request, not a broken server.
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func containsFold(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

// userButtonScript is the button's script with the evaluation's menu entry
// and its rules in place (empty in the other editions).
func userButtonScript() string {
	return strings.NewReplacer("__MK_EVAL_CSS__", evalmark.Shown(evalmark.MenuCSS), "__MK_EVAL__", evalmark.Shown(evalmark.MenuEntry),
		"__MK_SNACKBAR__", snackbarJS,
		"__MK_NOTIFY_SW_SCOPE__", NotificationsWorkerScope, "__MK_NOTIFY_SW__", NotificationsWorkerPath).Replace(userButtonJS) +
		notifyDrawer
}

// notifyDrawer is the <meerkat-notify-drawer> component (NOTIF-05), which
// ee/notify registers: it rides in this script, so the account button and
// the portal bar both have it, and the community image carries none of it.
var notifyDrawer string

// RegisterNotifyDrawer installs the drawer's script. Called from ee/notify's
// init(), before any handler exists.
func RegisterNotifyDrawer(js string) {
	notifyDrawer = "\n" + js
	ChromeVersion = chromeVersion()
}

func (h *Handler) userButtonJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	// The evaluation line (EVAL-03) is spliced into the menu's markup, which
	// is the only place it appears: the button itself and the page around it
	// are untouched, so a hosted application's layout cannot move because of
	// it. Empty in the two shipped images, where the substitution removes the
	// placeholder and leaves the script byte-identical to what it always was.
	_, _ = w.Write([]byte(userButtonScript()))
}

type userButtonTenant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// userButtonLink is one reachable UI route: the Applications submenu. Group
// and Head are publicLink's: the container it sits in, and the first link of
// a run, where the menu draws the container's heading or the rule back out.
type userButtonLink struct {
	Name  string `json:"name"`
	Href  string `json:"href"`
	Group string `json:"group,omitempty"`
	Head  bool   `json:"head,omitempty"`
}

type userButtonPayload struct {
	Authenticated bool               `json:"authenticated"`
	Username      string             `json:"username,omitempty"`
	Fullname      string             `json:"fullname,omitempty"`
	Email         string             `json:"email,omitempty"`
	Initials      string             `json:"initials,omitempty"`
	Avatar        string             `json:"avatar,omitempty"`
	TenantID      string             `json:"tenantId,omitempty"`
	TenantName    string             `json:"tenantName,omitempty"`
	Tenants       []userButtonTenant `json:"tenants,omitempty"`
	// The language SUBMENU is not here: it is the ROUTE's locales, carried by
	// the component's own `languages` attribute (a different level from the
	// flow-page languages that translate the menu LABELS below).
	// Apps: the UI routes this session may open (public + authenticated +
	// granted role-gated ones) - navigation between the fronted applications.
	Apps []userButtonLink `json:"apps,omitempty"`
	// Groups: exclusive mode (RBAC-03) with a real choice - the Group
	// submenu; GroupID is the active one.
	Groups  []userButtonTenant `json:"groups,omitempty"`
	GroupID string             `json:"groupId,omitempty"`
	// Roles are the session's EFFECTIVE role names in the active tenant,
	// filtered to class-safe tokens - what roles.js stamps on <body>.
	Roles  []string `json:"roles,omitempty"`
	Scheme string   `json:"scheme"`
	// SchemeImposed says the integrator settled the light/dark question
	// (THEME-05): the button wears that scheme, stops following the system and
	// the visitor's cookie, and drops its own switch. Without this it kept
	// reading the cookie on its own and stayed dark on a light-only install -
	// the one place the choice was supposed to be visible.
	SchemeImposed bool `json:"schemeImposed,omitempty"`
	// Issues turns the "Report an issue" panel on (ISSUE-01): the tracker
	// setting is enabled AND the caller is signed in. It travels here (this
	// payload is no-store) because the component JS is cached for 5 minutes.
	Issues bool `json:"issues,omitempty"`
	// DevDocs turns the Developer submenu on (DOCS-01): the caller holds the
	// dev capability, which is the whole gate. Same reason as Issues for
	// riding here: the JS is cached, this payload is not.
	DevDocs bool `json:"devDocs,omitempty"`
	// Mobile offers to open this page on the person's phone (MOBILE-09), in
	// the companion app: Enterprise, a session in a tenant.
	Mobile bool `json:"mobile,omitempty"`
	// DevKey says this developer has already deposited a public key (DEV-11).
	// It carries a CHECK MARK in the menu and nothing else - never the key
	// itself, which is public but has no business travelling to every page.
	DevKey bool `json:"devKey,omitempty"`
	// Plug says the developer tunnel is open (Infra, Plug), which is when the
	// key entry means anything: a key for a closed door is not offered.
	Plug   bool              `json:"plug,omitempty"`
	Labels map[string]string `json:"labels"`
	// ThemeCSS carries the ACTIVE theme's tokens rescoped to :host - the
	// button wears the selected theme inside its shadow root, falling back to
	// system colors when a token is missing.
	ThemeCSS string `json:"themeCss"`
	// Served is what a developer's machine is answering for right now
	// (DEV-11), and it goes to EVERY visitor rather than to developers: it
	// changes what the application in front of them IS, so it is news for
	// whoever is looking at it.
	//
	// It rides here, in the payload the page fetches at load, because that is
	// the state - the live channel only keeps it fresh. A page whose socket
	// never opens still shows the truth it was served with.
	Served []servedName `json:"served,omitempty"`
	// Notifications is the reader's unread count and where their page is
	// (NOTIF-05): the button wears the count, and a menu entry leads to the
	// page. Absent when the feature is not here or not on for them.
	Notifications *NotifyBadge `json:"notifications,omitempty"`
}

// servedName is one overridden name, as a page needs it: what is served, and
// by whom. The ports and the cluster details are the operator's business, not
// a visitor's.
type servedName struct {
	Name string `json:"name"`
	Who  string `json:"who,omitempty"`
}

// userButtonJSON answers the component's data: who is signed in, which tenants
// they may switch to, the offered languages and the menu labels - all in the
// request's locale.
// userButtonLabels is every string the account menu draws, in one place.
//
// In one place because there are two callers now - the served button and the
// portal preview - and a menu whose preview knows fewer labels than the menu
// renders half its rows blank, which is exactly the screen somebody would open
// to translate them.
func userButtonLabels(t map[string]string) map[string]string {
	labels := userButtonMenuLabels(t)
	for k, v := range userButtonIssueLabels(t) {
		labels[k] = v
	}
	return labels
}

// userButtonMenuLabels is what the MENU draws: the rows, their submenus, and
// the developer tools that hang off it.
//
// The developer rows are translated like every other: the surfaces they open
// - the test bar, the plug banner, the key page - are met by testers too, and
// the plug banner by everybody while a service is plugged.
//
// Split from the issue panel's own strings because the two are previewed
// apart. Eighteen strings of a report form listed under the bar that carries
// the button is a list where the six that name the bar are lost - and the
// panel is a screen of its own, so it gets a screen of its own.
func userButtonMenuLabels(t map[string]string) map[string]string {
	labels := map[string]string{
		"profile":      t["profile"],
		"signIn":       t["signIn"],
		"signOut":      t["signOut"],
		"languages":    t["languages"],
		"colorScheme":  t["colorScheme"],
		"tenant":       t["tenant"],
		"group":        t["group"],
		"applications": t["applications"],
		"openOnPhone":  t["openOnPhone"],
		// The Developer submenu, the UI test bar it opens, and the plug
		// banner every page draws while a service is plugged.
		"developer":   t["developer"],
		"apiDocs":     t["apiDocs"],
		"devKey":      t["devKey"],
		"devTools":    t["devTools"],
		"devUser":     t["devUser"],
		"devRoles":    t["devRoles"],
		"devApply":    t["devApply"],
		"devExit":     t["devExit"],
		"devNote":     t["devNote"],
		"plugServed":  t["pluggedLead"],
		"schemeAuto":  t["schemeAuto"],
		"schemeLight": t["schemeLight"],
		"schemeDark":  t["schemeDark"],
		"cancel":      t["cancel"],
		// The row that OPENS the panel is the menu's, not the panel's - though
		// the panel wears it as its title too, so both previews carry it.
		"openIssue": t["openIssue"],
		// The notifications' entry and snackbar (NOTIF-05): drawn only when
		// the payload carries a count, which only the Enterprise image sends.
		"notifications": t["notifications"],
		"notifNew":      t["notifNew"],
		"notifOpen":     t["notifOpen"],
		"notifClose":    t["notifClose"],
		// The result of an action run from a desktop notification's button.
		"notifDone":   t["notifDone"],
		"notifFailed": t["notifFailed"],
		// A notification that asks to be acknowledged: the button on the
		// snackbar and the desktop, and the desktop's result.
		"notifAck":   t["notifAck"],
		"notifAcked": t["notifAcked"],
		// A notification sent to practise: its title is preceded by it on
		// the snackbar and the desktop.
		"notifExercise": t["notifExercise"],
		// Notifications given after their publication, once the reader's
		// rights moved: one news for them all.
		"notifMissed": t["notifMissed"],
		// The drawer the entry opens (Enterprise): its head and its rows.
		"notifBoard":     t["notifBoard"],
		"notifCloseOwed": t["notifCloseOwed"],
		"notifEmpty":     t["notifEmpty"],
		"notifUnfold":    t["notifUnfold"],
		"notifFold":      t["notifFold"],
		"notifUnread":    t["notifUnread"],
		// Its offer to show them on the desktop, from a click.
		"notifDesktop":        t["notifDesktop"],
		"notifDesktopBlocked": t["notifDesktopBlocked"],
	}
	return labels
}

// userButtonIssueLabels is the report form (ISSUE-01), every string of it.
func userButtonIssueLabels(t map[string]string) map[string]string {
	labels := map[string]string{
		// Its title, and the cross that shuts it: drawn by the panel, so a
		// preview of the panel has to carry them.
		"openIssue": t["openIssue"],
		"cancel":    t["cancel"],
	}
	for _, k := range []string{"issueDescription",
		"issueCaptureScreen", "issueCaptureHint", "issueIncludeConsole", "issueRecapture",
		"issueCrop", "issueApply", "issueReset", "issueRemove", "issueSend", "issueSending",
		"issueSent", "issueFailed", "issueTooLarge", "issueCaptureFailed",
		"issueDescriptionRequired", "issueContextNote"} {
		labels[k] = t[k]
	}
	return labels
}

func (h *Handler) userButtonJSON(w http.ResponseWriter, r *http.Request) {
	offered := h.offeredLanguages()
	p := prefsOf(r, offered)
	t := catalogue(p.Lang)
	labels := userButtonLabels(t)
	css, _, _ := h.chrome()
	// Lang/Labels are Meerkat's OWN strings, in a flow-page (embedded)
	// language - a different level from the route's forwarded locales, which
	// the component resolves itself from its `languages` attribute.
	scheme, imposed := p.Scheme, false
	if forced := h.imposedScheme(); forced != "" {
		scheme, imposed = forced, true
	}
	payload := userButtonPayload{
		Scheme: scheme, SchemeImposed: imposed, Labels: labels,
		ThemeCSS: strings.Replace(string(css), ":root", ":host", 1),
		Served:   h.servedNames(),
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	sess, err := h.browserSession(r)
	if err != nil || sess.Pending != "" {
		writeUserButtonJSON(w, payload)
		return
	}
	u, err := h.st.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		writeUserButtonJSON(w, payload)
		return
	}
	// The organisation it acts in, as the gateway judges its routes on it.
	sess.TenantID = h.st.SessionTenant(r.Context(), sess.UserID, sess.TenantID)
	payload.Authenticated = true
	payload.Username = u.Username
	payload.Fullname = u.Fullname
	payload.Email = u.Email
	payload.Initials = initials(u)
	payload.Issues = h.issuesEnabled(r)
	payload.Mobile = h.MobileHere(r)
	// Both halves: the installation offers the developer surface, and this
	// account holds the capability (DEV-01).
	payload.DevDocs = h.st.DevAllowed(r.Context(), u)
	if payload.DevDocs {
		keys, err := h.st.ListDevKeys(r.Context(), sess.UserID)
		payload.DevKey = err == nil && len(keys) > 0
		payload.Plug = h.st.Plug(r.Context()).Enabled
	}
	if avatar, err := h.st.GetUserAvatar(r.Context(), sess.UserID); err == nil {
		payload.Avatar = avatar
	}
	if sess.TenantID != "" {
		if tenant, err := h.st.GetTenant(r.Context(), sess.TenantID); err == nil {
			payload.TenantID = tenant.ID
			payload.TenantName = tenant.Name
		}
	}
	if memberships, err := h.activeMemberships(r.Context(), sess.UserID); err == nil && len(memberships) > 1 {
		for _, m := range memberships {
			payload.Tenants = append(payload.Tenants, userButtonTenant{ID: m.TenantID, Name: m.TenantName})
		}
	}
	// Same rule as the organisations above: a submenu offering ONE destination
	// is a click that leads where one already is. It appears when there is a
	// choice to make, and not before.
	if b, ok := h.Notifications(r); ok {
		payload.Notifications = &b
	}
	if links := h.reachableLinks(r.Context(), sess); len(links) > 1 {
		for _, l := range links {
			payload.Apps = append(payload.Apps, userButtonLink(l))
		}
	}
	if names, err := h.st.SessionRoleNames(r.Context(), sess.UserID, sess.TenantID, sess.GroupID); err == nil {
		for _, n := range names {
			if classToken.MatchString(n) {
				payload.Roles = append(payload.Roles, n)
			}
		}
	}
	// Exclusive mode with a real choice: the Group submenu (RBAC-03).
	if sess.TenantID != "" && h.st.EffectiveGroupMode(r.Context(), sess.TenantID) == store.GroupModeSingle {
		if groups, err := h.st.MemberGroups(r.Context(), sess.TenantID, sess.UserID); err == nil && len(groups) > 1 {
			payload.GroupID = sess.GroupID
			for _, g := range groups {
				payload.Groups = append(payload.Groups, userButtonTenant{ID: g.ID, Name: g.Name})
			}
		}
	}
	writeUserButtonJSON(w, payload)
}

func writeUserButtonJSON(w http.ResponseWriter, payload userButtonPayload) {
	b, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

// userButtonJS is the component itself: CHROME, and nothing but. Vanilla,
// shadow DOM, system colors (Canvas/CanvasText follow color-scheme), no
// external request beyond its own JSON. The two-word position's FIRST word is
// the anchored edge and decides the menu's opening direction: top-left drops
// the menu downward, left-top opens it to the right of the button.
//
// What happens to the PAGE - the language, the document's color scheme - is
// the page agent's (page.go). The button asks; it no longer acts. That is why
// it can sit behind a frame guard without taking the page's behaviour with it.
const userButtonJS = `(() => {
  // The nonce the gateway gave this script, read while it runs (currentScript
  // is null afterwards). A page whose policy restricts style-src refuses a
  // <style> without it, and the element then renders with no style at all.
  const NONCE = (document.currentScript && document.currentScript.nonce) || '';
  const nonced = (st) => { if (NONCE) st.nonce = NONCE; return st; };
  const STYLE_OPEN = NONCE ? '<style nonce="' + NONCE + '">' : '<style>';
  // A face declared inside a shadow root is ignored by browsers: the theme's
  // @font-face rules are lifted into the document once.
  const liftFonts = (css) => {
    const faces = (css || '').match(/@font-face\s*\{[^}]*\}/g);
    if (!faces || document.getElementById('mk-fonts')) return;
    const st = nonced(document.createElement('style'));
    st.id = 'mk-fonts';
    st.textContent = faces.join('\n');
    (document.head || document.documentElement).appendChild(st);
  };
  if (customElements.get('meerkat-user-button')) return;

  const COOKIE_SCHEME = 'MEERKAT_SCHEME';
  const setCookie = (k, v) => { document.cookie = k + '=' + v + ';path=/;max-age=31536000;SameSite=Lax'; };
  const getCookie = (k) => (document.cookie.split('; ').find(c => c.startsWith(k + '=')) || '').split('=')[1] || '';
  const darkMedia = matchMedia('(prefers-color-scheme: dark)');
  // The page agent, when the route injected one. Absent on a page that carries
  // the button by hand (the developer bar): the menu then draws no language
  // submenu and its scheme switch dresses the button alone.
  const page = () => window.meerkatPage;
  // One read of the session payload, shared with the agent when it is there.
  const payload = () => (page() && page().data
    ? page().data()
    : fetch('/meerkat/user-button.json', { credentials: 'same-origin' }).then(r => r.json()));
  // Material Symbols, not the Unicode glyphs: a sun character is drawn small
  // and off-centre inside its own em box, and how small depends on the
  // system font. A path fills the button the same way on every machine.
  const SCHEME_PATHS = {
    auto: 'M480-80q-83 0-156-31.5T197-197q-54-54-85.5-127T80-480q0-83 31.5-156T197-763q54-54 127-85.5T480-880q83 0 156 31.5T763-763q54 54 85.5 127T880-480q0 83-31.5 156T763-197q-54 54-127 85.5T480-80Zm40-83q116-14 198-98.5T800-480q0-134-82-218.5T520-797v634Z',
    light: 'M480-360q50 0 85-35t35-85q0-50-35-85t-85-35q-50 0-85 35t-35 85q0 50 35 85t85 35Zm0 80q-83 0-141.5-58.5T280-480q0-83 58.5-141.5T480-680q83 0 141.5 58.5T680-480q0 83-58.5 141.5T480-280ZM200-440H40v-80h160v80Zm720 0H760v-80h160v80ZM440-760v-160h80v160h-80Zm0 720v-160h80v160h-80ZM256-650l-101-97 57-59 96 100-52 56Zm492 496-97-101 53-55 101 97-57 59Zm-98-550 97-101 59 57-100 96-56-52ZM154-212l101-97 55 53-97 101-59-57Z',
    dark: 'M480-120q-150 0-255-105T120-480q0-150 105-255t255-105q14 0 27.5 1t26.5 3q-41 29-65.5 75.5T444-660q0 90 63 153t153 63q55 0 101-24.5t75-65.5q2 13 3 26.5t1 27.5q0 150-105 255T480-120Z'
  };
  const schemeIcon = (v) => '<svg class="ic" viewBox="0 -960 960 960" fill="currentColor" aria-hidden="true">' +
    '<path d="' + (SCHEME_PATHS[v] || SCHEME_PATHS.auto) + '"/></svg>';
  const SCHEME_NEXT = { auto: 'light', light: 'dark', dark: 'auto' };
  // A locale's ENDONYM (its name in itself: fr -> Francais), the language-menu
  // convention; falls back to the raw code.
  const langName = (code) => {
    try {
      const n = new Intl.DisplayNames([code], { type: 'language' }).of(code);
      return n ? n.charAt(0).toUpperCase() + n.slice(1) : code;
    } catch { return code; }
  };

  class MeerkatUserButton extends HTMLElement {
    connectedCallback() {
      // Inside the Meerkat app (its web view says MeerkatCompanion/ in its
      // user agent): the app's header and menu are the account's way out
      // and its way around, so the button stays out of the page.
      if (/\bMeerkatCompanion\//.test(navigator.userAgent)) { this.style.display = 'none'; return; }
      // Framed means a portal: the chrome belongs to the host page, which has
      // its own avatar and its own way out. Two user menus on one screen is a
      // trap - signing out from inside the frame ends a session the portal
      // still shows as open. Decided here rather than server-side on purpose:
      // the answer is then the same HTML for everyone, so no cache can serve
      // one context the other's page. in-frame forces it, for a frame that
      // carries no identity of its own.
      //
      // Nothing but chrome stops here: the framed page still follows the
      // language and the scheme, because the agent (page.go) is a separate
      // script that never looked at this guard.
      if (window.self !== window.top && !this.hasAttribute('in-frame')) return;
      if (this.shadowRoot) return;
      this.attachShadow({ mode: 'open' });
      // The menu names the active language, so it redraws when the page acts
      // on one - clicked here or in another tab. Before the page's own hook,
      // which the agent guarantees: a script that redraws in place never
      // reloads, and a menu redrawn after it would name the old language.
      if (page()) page().onLanguage(() => {
        if (!this.lastData) return;
        try {
          this.render(this.lastData, this.lastSim);
        } catch (e) {
          console.error('meerkat: the user button failed to redraw', e);
        }
      });
      // The button ITSELF honors the user's scheme choice (the cookie set on
      // the flow pages): the shadow's light-dark() theme tokens and system
      // colors follow the host's color-scheme. Driving the PAGE is the agent's
      // business, and only when the route offers the switch.
      //
      // Unless the route dressed it: a page with no switch has nothing for the
      // button to follow, so it says what the chrome wears here. It settles it
      // the way the integrator's own choice does - the system is not followed
      // and the payload does not override it below.
      const wear = this.getAttribute('scheme-wear');
      if (wear) this.schemeImposed = true;
      this.wearScheme(wear || getCookie(COOKIE_SCHEME) || 'auto');
      // In auto, follow the system live - unless it has been settled.
      darkMedia.addEventListener('change', () => {
        if (this.schemeImposed) return;
        if ((getCookie(COOKIE_SCHEME) || 'auto') === 'auto') this.wearScheme('auto');
      });
      payload()
        .then(data => {
          // The integrator settled light/dark: wear it, whatever the cookie or
          // the system say. Applied before rendering so the button never shows
          // one look and then swaps.
          if (data.schemeImposed && !wear) {
            this.schemeImposed = true;
            this.wearScheme(data.scheme);
          }
          // A dev on a UI route also asks whether a UI test runs here
          // (uisim.go) - the developer bar and the frame render from it.
          const route = this.getAttribute('route');
          if (data.authenticated && data.devDocs && route) {
            return fetch('/meerkat/dev-sim?route=' + encodeURIComponent(route), { credentials: 'same-origin' })
              .then(r => (r.ok ? r.json() : null))
              .catch(() => null)
              .then(sim => this.render(data, sim));
          }
          this.render(data, null);
        })
        .catch(() => {});
    }

    // The notifications (NOTIF-05) move while the page is open: one arrives,
    // one is read in another tab. The count is read again from the gateway,
    // which checks access, and a new one is said: on the desktop when the
    // browser lets this origin, in a snackbar on the page otherwise.
    watchNotifications() {
      this.watchingNotifications = true;
      const recount = () => fetch('/meerkat/notifications/counts', { credentials: 'same-origin' })
        .then(r => (r.ok ? r.json() : null))
        .then(b => {
          if (!b || !this.lastData) return;
          this.lastData.notifications = b;
          this.render(this.lastData, this.lastSim);
        })
        .catch(() => {});
      listenToNotifyWorker();
      page().onEvent('notification-state', recount);
      page().onEvent('notification', (d) => {
        recount();
        if (!d || (d.change !== 'new' && d.change !== 'missed')) return;
        // On the notifications page itself, the list shows it already: news
        // leading to where you are says nothing. The page may be the
        // integrator's, routed in its fragment (/app/#/inbox).
        const where = () => ((this.lastData && this.lastData.notifications) || {}).page || '/meerkat/notifications';
        try {
          const at = new URL(where(), location.href);
          if (at.pathname === location.pathname && at.hash === location.hash) return;
        } catch (e) {}
        // Given after their publication, the reader's rights having moved:
        // one news for them all, leading to the list - never one each.
        if (d.change === 'missed') {
          const L = (this.lastData && this.lastData.labels) || {};
          const it = { id: 'missed-' + Date.now(), level: 'info', title: (L.notifMissed || '%s').replace('%s', d.count || '') };
          const looking = !document.hidden && document.hasFocus();
          if (!looking && desktopAllowed()) showOnDesktop(it, () => { location.href = where(); }, '', L, where());
          const snack = { id: it.id, level: 'info', title: it.title, go: () => { location.href = where(); }, ack: null };
          if (document.hidden) this.unseen.push(snack);
          else if (this.shadowRoot) this.snackbar().show(snack);
          return;
        }
        // The desktop is for a tab or a window the reader is not looking at.
        // The page says it too, in a snackbar, as soon as it is seen: the
        // system may hold a desktop notification back (the browser not let in
        // the system's settings, a focus mode), and news that came while the
        // tab was hidden - sent from the console in another tab - would
        // otherwise never show at all.
        const looking = !document.hidden && document.hasFocus();
        const desk = !looking && desktopAllowed();
        // The message in the reader's language: the one this page speaks.
        const lang = (page() && page().resolvedLanguage && page().resolvedLanguage()) || document.documentElement.lang || '';
        fetch('/meerkat/notifications.json?unread=1&limit=10' + (lang ? '&lang=' + encodeURIComponent(lang) : ''), { credentials: 'same-origin' })
          .then(r => (r.ok ? r.json() : null))
          .then(list => {
            // A message sent to every tenant is one item, whichever of its
            // copies the news names, and it is said once on this page.
            let it = ((list && list.items) || []).find(x => x.id === d.id || (x.ids || []).includes(d.id));
            if (!it) return;
            const key = it.group || it.id;
            if (this.told.has(key)) return;
            this.told.add(key);
            // One sent in another tenant than this session's: its title says
            // which, and on the desktop it carries no Open and no action -
            // they would act in a tenant this page does not act in. Its click
            // leads to the notifications page, where it is read. Sent to
            // several of the reader's tenants, none of them this one: the
            // first two names, and how many more.
            // An exercise says so first, wherever it shows: the snackbar, the
            // desktop.
            if (it.exercise) {
              const ex = ((this.lastData && this.lastData.labels) || {}).notifExercise || 'EXERCISE';
              it = Object.assign({}, it, { title: ex + ': ' + it.title });
            }
            if (it.tenant && it.here === false) {
              const names = ((it.tenants || []).length ? it.tenants : [it.tenant]).map(t => t.name);
              const short = names.slice(0, 2).join(', ') + (names.length > 2 ? ' +' + (names.length - 2) : '');
              it = Object.assign({}, it, { title: short + ': ' + it.title, detail: null, actions: [] });
            }
            if (desk) showOnDesktop(it, () => { location.href = where(); }, lang, (this.lastData && this.lastData.labels) || {}, where());
            // Open leads where the notification does, read on the way, as the
            // drawer's: none without a link - the bell lists it.
            // Named apart from the event's d, which this block reads above.
            const link = it.detail;
            const go = link && link.url
              ? () => fetch('/meerkat/notifications/' + encodeURIComponent(it.id) + '/read', { method: 'POST', credentials: 'same-origin' })
                .catch(() => {})
                .then(() => { if (link.external) window.open(link.url, '_blank', 'noopener'); else location.href = link.url; })
              : null;
            // The desktop, offered on the first news of this page while the
            // browser was never asked: the reader's click on it is what lets
            // the page ask.
            let offer = null;
            if (!this.deskOffered && deskAskable()) {
              this.deskOffered = true;
              offer = () => askDesktop().then(() => this.syncNotifyWorker(this.lastData));
            }
            // One that asks to be acknowledged carries the button, from any
            // tenant: acknowledging opens nothing.
            const ack = it.ack && !it.acknowledged
              ? () => fetch('/meerkat/notifications/' + encodeURIComponent(it.id) + '/ack', { method: 'POST', credentials: 'same-origin' })
                .then(r => r.ok, () => false)
              : null;
            const snack = { id: key, level: it.level, title: it.title, go, ack, desk: offer };
            if (document.hidden) this.unseen.push(snack);
            else if (this.shadowRoot) this.snackbar().show(snack);
          })
          .catch(() => {});
      });
      // Back on the tab: what came while it was hidden, at most the three a
      // stack holds.
      this.unseen = [];
      // What this page said already, by item: a message sent to every tenant
      // may be news twice (a copy per tenant), it is one item.
      this.told = new Set();
      document.addEventListener('visibilitychange', () => {
        if (document.hidden || !this.unseen.length || !this.shadowRoot) return;
        this.unseen.splice(0).slice(-3).forEach((s) => this.snackbar().show(s));
      });
    }

    // The desktop helper lives exactly while it can serve: registered once
    // this reader has the notifications, on a secure origin, with the
    // desktop allowed; unregistered when one of those goes - the permission
    // taken back, the notifications turned off for this reader. A visitor
    // signed out leaves it as it is, and a plain page load registers nothing.
    // Settled again on each change of the two, the permission included.
    syncNotifyWorker(data) {
      if (!data || !window.isSecureContext || !navigator.serviceWorker) return;
      const on = !!data.notifications;
      if (!on && !data.authenticated) return;
      const allowed = on && desktopAllowed();
      const state = (on ? 'on' : 'off') + '/' + (allowed ? 'allowed' : 'not');
      if (this.notifyState === state) return;
      this.notifyState = state;
      if (allowed) notifyWorker();
      else dropNotifyWorker();
      if (on && !this.watchingPermission && navigator.permissions && navigator.permissions.query) {
        this.watchingPermission = true;
        navigator.permissions.query({ name: 'notifications' })
          .then((st) => st.addEventListener('change', () => this.syncNotifyWorker(this.lastData)))
          .catch(() => {});
      }
    }

    // The stack of snackbars, made once and kept across redraws: render()
    // rewrites the shadow root, and puts the same nodes back, timers and all.
    snackbar() {
      if (!this.snacks) {
        this.snacks = mkSnackbar({
          nonce: NONCE,
          label: (k) => ((this.lastData && this.lastData.labels) || {})[k] || ''
        });
      }
      this.snacks.attach(this.shadowRoot);
      return this.snacks;
    }

    // The button dresses ITSELF: the shadow's light-dark() theme tokens and
    // system colors follow this color-scheme. The document is the agent's.
    wearScheme(v) {
      this.style.colorScheme = (v === 'light' || v === 'dark') ? v : '';
    }

    // Whether this page offers the switch: a session, a route that takes a
    // choice, and nobody who settled it for everyone.
    schemeOffered(data) {
      return !!data && !!data.authenticated && this.getAttribute('scheme') === 'select' && !data.schemeImposed;
    }

    // What the switch shows for a choice, and what a click picks next. Two
    // states or three: an application with no follow-the-system state
    // (no-auto) cycles light <-> dark, and a choice of auto already made shows
    // as what the system currently resolves it to.
    schemeStep(cur) {
      if (this.hasAttribute('no-auto')) {
        const shown = cur === 'light' || cur === 'dark' ? cur : (darkMedia.matches ? 'dark' : 'light');
        return { shown, next: shown === 'dark' ? 'light' : 'dark' };
      }
      return { shown: cur || 'auto', next: SCHEME_NEXT[cur] || 'light' };
    }

    pickScheme(v) {
      // Through the agent when the route injected one: it owns the page, the
      // channel to the other tabs and the call that stores the choice on the
      // account. Alone (the developer bar), the button does the two parts it
      // can do by itself.
      if (page() && page().pickScheme) {
        page().pickScheme(v);
      } else {
        setCookie(COOKIE_SCHEME, v);
        fetch('/meerkat/scheme', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ scheme: v }),
          credentials: 'same-origin',
        }).catch(() => {});
      }
      this.wearScheme(v);
      // Kept, so a redraw (a language picked) shows the choice just made.
      if (this.lastData) this.lastData.scheme = v;
      this.paintSchemeSwitch();
    }

    // The portal bar (PORTAL-01) draws the switch beside this button and hands
    // it over: its look is the bar's, what it shows and does is decided here,
    // with the rest of the scheme. Hidden whenever this page offers nothing to
    // switch: a route with no colour scheme, a scheme settled, nobody signed in.
    bindSchemeSwitch(el) {
      this.schemeSwitch = el;
      el.addEventListener('click', (e) => {
        e.stopPropagation();
        if (!this.lastData) return;
        this.pickScheme(this.schemeStep(this.lastData.scheme).next);
      });
      this.paintSchemeSwitch();
    }

    paintSchemeSwitch() {
      const el = this.schemeSwitch;
      if (!el) return;
      const data = this.lastData;
      el.hidden = !this.schemeOffered(data);
      if (el.hidden) return;
      const label = (data.labels || {}).colorScheme || '';
      el.title = label;
      el.setAttribute('aria-label', label);
      el.innerHTML = schemeIcon(this.schemeStep(data.scheme).shown);
    }

    render(data, sim) {
      // Kept so the button can redraw ITSELF without asking the gateway
      // again - after a language change, say.
      this.lastData = data;
      this.lastSim = sim;
      const h = parseInt(this.getAttribute('height'), 10) || 24;
      const position = this.getAttribute('position') || 'top-right';
      const shape = this.getAttribute('shape') === 'square' ? 'square' : 'round';
      const namePos = this.getAttribute('name'); // 'before' | 'after' | null (hidden)
      const [edge, align] = position.split('-');
      // Per-corner gaps: pad-y from the top/bottom edge, pad-x from the side.
      const padY = parseInt(this.getAttribute('pad-y'), 10);
      const padX = parseInt(this.getAttribute('pad-x'), 10);

      // Inside the portal bar (PORTAL-01): the button is not a fixed corner of
      // the page, it is one control in a row the bar lays out - so it sits
      // static and inline, and the bar's own navigation replaces its
      // Applications submenu.
      const inPortal = this.hasAttribute('in-portal');

      // Four corners; the menu opens away from the anchored edge.
      const host = { [edge]: (isNaN(padY) ? 12 : padY) + 'px', [align]: (isNaN(padX) ? 12 : padX) + 'px' };
      // The host positioning: fixed to a corner on a page; inside the bar it is
      // in flow but RELATIVE, so the menu (absolutely placed by menuPlace) opens
      // from the button - upward when the button sits at the bottom of a rail.
      const hostPos = inPortal
        ? 'position: relative; '
        : 'position: fixed; z-index: 2147483000; ' + Object.entries(host).map(([k, v]) => k + ':' + v + ';').join('');
      const menuPlace =
        // A tight 3px: on a light page the button's surface blends into the
        // background and any real gap READS twice as large.
        (edge === 'top' ? 'top: calc(100% + 3px);' : 'bottom: calc(100% + 3px);') +
        (align === 'left' ? 'left: 0;' : 'right: 0;');
      const btnRadius = shape === 'round' ? '999px' : Math.max(4, Math.round(h * 0.18)) + 'px';
      const avatarRadius = shape === 'round' ? '50%' : Math.max(3, Math.round(h * 0.14)) + 'px';

      const L = data.labels || {};
      const auth = !!data.authenticated;
      // The notifications entry and badge are this button's unless the bar
      // it rides in carries them (NOTIF-05).
      const notifHere = !!data.notifications && !(inPortal && data.notifications.inBar);
      // Issue reports (ISSUE-01): start collecting the console tail as soon
      // as we know the tracker is on - a report attaches the recent output.
      if (auth && data.issues) hookConsole();

      // Signed out: the button IS the sign-in action, no menu. Icon only in
      // the compact form (no username configured), icon + label otherwise.
      if (!auth) {
        const compact = !namePos;
        const ic = Math.round(h * 0.58);
        liftFonts(data.themeCss);
        this.shadowRoot.innerHTML =
          STYLE_OPEN + (data.themeCss || '') + '</style>' +
          STYLE_OPEN +
          ':host { all: initial; color-scheme: light dark; ' + hostPos + ' }' +
          '* { box-sizing: border-box; }' +
          '.btn { display: inline-flex; align-items: center; gap: .4em; height: ' + h + 'px;' +
          ' padding: 0 ' + (compact ? Math.max(3, Math.round((h - ic) / 2)) + 'px' : '.6em') + ';' +
          ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 25%, transparent)); border-radius: ' + btnRadius + '; cursor: pointer;' +
          ' background: var(--mk-surface-container, Canvas); color: var(--mk-on-surface, CanvasText); font-family: var(--mk-font, system-ui);' +
          ' font-size: ' + Math.max(11, Math.round(h * 0.42)) + 'px; }' +
          '.btn:hover { border-color: var(--mk-secondary, var(--mk-primary, color-mix(in srgb, CanvasText 45%, transparent))); }' +
          '.ic { width: ' + ic + 'px; height: ' + ic + 'px; }' +
          '</style>' +
          '<button class="btn" id="signin" title="' + esc(L.signIn) + '" aria-label="' + esc(L.signIn) + '">' +
          '<svg class="ic" viewBox="0 -960 960 960" fill="currentColor" aria-hidden="true"><path d="M480-120v-80h280v-560H480v-80h280q33 0 56.5 23.5T840-760v560q0 33-23.5 56.5T760-120H480Zm-80-160-55-58 102-102H120v-80h327L345-622l55-58 200 200-200 200Z"/></svg>' +
          (compact ? '' : '<span>' + esc(L.signIn) + '</span>') +
          '</button>';
        this.shadowRoot.getElementById('signin').addEventListener('click', () => {
          location.href = '/login?next=' + encodeURIComponent(location.pathname + location.search);
        });
        this.paintSchemeSwitch();
        return;
      }

      // Cascading submenus: a child panel FLIES OUT beside the menu, away
      // from the anchored side (menu on the right edge -> panel opens left),
      // vertically grown away from the anchored edge (menu above the button
      // -> panel grows upward). The parent row's chevron sits on the opening
      // side and points the actual direction.
      const flyLeft = align !== 'left';
      const chev = '<span class="chev">' + (flyLeft ? '&#8249;' : '&#8250;') + '</span>';
      const subMenu = (label, inner, key) =>
        '<div class="has-sub"' + (key ? ' data-sub="' + key + '"' : '') + '><button class="item parent">' +
        (flyLeft ? chev : '') + '<span class="grow">' + esc(label) + '</span>' + (flyLeft ? '' : chev) +
        '</button><div class="sub">' + inner + '</div></div>';

      const items = [];
      if (auth) {
        // The head IS the profile link (one entry saved), and the 3-state
        // scheme button rides ITS line (another entry saved): auto -> light
        // -> dark, same glyphs as the flow pages' switcher.
        // Two states or three. An application with no follow-the-system state
        // (no-auto) must not be offered a switch with a position nothing behind
        // it can hold: the cycle becomes light <-> dark, and a choice of auto
        // already made shows as what the system currently resolves it to.
        //
        // Inside the portal bar the switch leaves this line for the bar itself,
        // beside the button (paintSchemeSwitch): one click instead of two for
        // the control a visitor reaches for most.
        const { shown, next } = this.schemeStep(data.scheme);
        const schemeBtn = this.schemeOffered(data) && !inPortal
          ? '<button class="sw on" data-scheme-cycle="' + next +
            '" title="' + esc(L.colorScheme) + '">' + schemeIcon(shown) + '</button>'
          : '';
        // Where we are travels with the link, so the profile can send someone
        // back HERE rather than to the application's front door - its
        // Applications list is built from route entry points and can only land
        // on a root.
        //
        // The href is written when the menu OPENS, not here: an application
        // that routes on the client changes the address without redrawing
        // this component, and a value baked at render time is the address of
        // whatever page happened to be showing when it first loaded.
        //
        // And the parameter is named from, not next: next is the sign-in
        // flow's word for where to go AFTER, it is written by other hands, and
        // sharing it is how a profile ended up offering "back to /login".
        items.push('<div class="head-row"><a class="head" href="/profile" title="' + esc(L.profile) + '"><strong>' + esc(data.username) + '</strong>' +
          (data.tenantName ? '<span class="sub-line">' + esc(data.tenantName) + '</span>' : '') + '</a>' + schemeBtn + '</div>');
        // The notifications page (NOTIF-05), when the gateway carries them and
        // they are on for this tenant. Not when the portal bar this button
        // rides in carries its own entry (inBar), which leads there with the
        // same count: one entry, one badge.
        // With the drawer (Enterprise), the entry opens it along the side of
        // the page opposite the button; the drawer leads to the page.
        if (notifHere) {
          const n = data.notifications.total || 0;
          const inner = '<span>' + esc(L.notifications || 'Notifications') + '</span>' + (n ? '<span class="count">' + n + '</span>' : '');
          items.push(customElements.get('meerkat-notify-drawer')
            ? '<button class="item" data-notify-drawer>' + inner + '</button>'
            : '<a class="item" href="' + esc(data.notifications.page) + '">' + inner + '</a>');
        }
        // The fronted applications this session may open; the current one is
        // ticked (matched on its entry path). Suppressed inside the portal bar,
        // whose own navigation IS this list (PORTAL-01).
        // A container of the catalogue is a heading over its modules, which
        // sit indented under it; a module back at the top level after one
        // gets a rule instead. Two levels, and no third flyout: a heading
        // reads the same under a finger as under a mouse.
        if (!inPortal && (data.apps || []).length) {
          items.push(subMenu(L.applications, data.apps.map((a, i) => {
            const cur = a.href === '/' ? location.pathname === '/'
              : (location.pathname === a.href || location.pathname.startsWith(a.href + '/'));
            const head = !a.head ? '' : (i ? '<hr>' : '') + (a.group ? '<div class="group">' + esc(a.group) + '</div>' : '');
            return head + '<a class="item' + (a.group ? ' in' : '') + '" href="' + esc(a.href) + '"><span>' + esc(a.name) + '</span>' +
              (cur ? mark() : '') + '</a>';
          }).join(''), 'apps'));
        }
        // This page on the person's phone (MOBILE-09): the Mobile app page
        // with this page named, whose code opens it in the app. Inside the
        // portal bar, the bar's own icon does it.
        if (data.mobile && !inPortal) {
          items.push('<a class="item" href="/profile/mobile?open=' + encodeURIComponent(location.pathname + location.search) +
            '"><span>' + esc(L.openOnPhone || 'Open on my phone') + '</span></a>');
        }
        if ((data.tenants || []).length > 1) {
          items.push(subMenu(L.tenant, data.tenants.map(t =>
            '<button class="item pick" data-tenant="' + esc(t.id) + '" ' +
            (t.id === data.tenantId ? 'disabled' : '') + '><span>' + esc(t.name) + '</span>' +
            (t.id === data.tenantId ? mark() : '') + '</button>').join('')));
        }
        // Exclusive group mode (RBAC-03): pick the ONE group whose roles apply.
        if ((data.groups || []).length) {
          items.push(subMenu(L.group, data.groups.map(g =>
            '<button class="item pick" data-group="' + esc(g.id) + '" ' +
            (g.id === data.groupId ? 'disabled' : '') + '><span>' + esc(g.name) + '</span>' +
            (g.id === data.groupId ? mark() : '') + '</button>').join('')));
        }
        // The language submenu offers this ROUTE's locales (the languages
        // attribute) - the application's own languages, not the gateway's.
        const langCodes = (this.getAttribute('languages') || '').split(',').filter(Boolean);
        // Which language the check mark sits on: the one the agent resolved
        // for this page - asked rather than worked out again, so the menu can
        // never name a language the page is not in.
        let activeLang = page() ? page().resolvedLanguage() : '';
        if (!activeLang && langCodes.length) activeLang = langCodes[0];
        if (langCodes.length > 1) {
          items.push(subMenu(L.languages, langCodes.map(code =>
            '<button class="item pick" data-lang="' + esc(code) + '" ' +
            (code === activeLang ? 'disabled' : '') + '><span>' + esc(langName(code)) + '</span>' +
            (code === activeLang ? mark() : '') + '</button>').join('')));
        }
        // Developer submenu (DOCS-01): the API docs entry, when the docs are
        // exposed AND the caller holds the dev capability - more entries will
        // join it. The flag rides the payload, never this cached JS.
        if (data.devDocs) {
          // Second entry: the UI test mode (DEV-10), only on a proxied UI
          // route (the route attribute names it).
          items.push(subMenu(L.developer || 'Developer',
            // The key FIRST, because it is the prerequisite: without it
            // deposited, plug is refused and the message names a fingerprint
            // the person has no way to match against anything they hold. It
            // lived two levels down in the profile, which is where it was
            // never found.
            (data.plug
              ? '<a class="item" href="/profile/dev/key"><span>' + esc(L.devKey || 'plug key') + '</span>' +
                (data.devKey ? mark() : '') + '</a>'
              : '') +
            '<a class="item" href="/meerkat/apidocs/"><span>' + esc(L.apiDocs || 'OpenAPI docs') + '</span></a>' +
            (this.getAttribute('route')
              ? '<button class="item" id="devtools"><span>' + esc(L.devTools || 'UI test mode') + '</span>' +
                (sim && sim.active ? mark() : '') + '</button>'
              : '')));
        }
        // The issue tracker's entry point (ISSUE-01), only when the payload
        // says the feature is on - the flag never lives in this cached JS.
        if (data.issues) {
          items.push('<button class="item" id="issue"><span>' + esc(L.openIssue || 'Report an issue') + '</span></button>');
        }
        items.push('<hr>');
        items.push('<button class="item out" id="logout"><span>' + esc(L.signOut) + '</span></button>');
      }

      liftFonts(data.themeCss);
      this.shadowRoot.innerHTML =
        STYLE_OPEN + (data.themeCss || '') + '</style>' +
        STYLE_OPEN +
        ':host { all: initial; color-scheme: light dark; ' + hostPos + ' }' +
        '* { box-sizing: border-box; font-family: var(--mk-font, system-ui, sans-serif); }' +
        '.btn { display: flex; align-items: center; gap: .45em; height: ' + h + 'px;' +
        ' padding: 0 ' + (namePos === 'after' && auth ? '.55em' : '.15em') + ' 0 ' + (namePos === 'before' && auth ? '.55em' : '.15em') + ';' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 25%, transparent)); border-radius: ' + btnRadius + '; cursor: pointer;' +
        ' background: var(--mk-surface-container, Canvas); color: var(--mk-on-surface, CanvasText); font-family: var(--mk-font, system-ui);' +
        ' font-size: ' + Math.max(11, Math.round(h * 0.42)) + 'px; }' +
        '.btn:hover { border-color: var(--mk-secondary, var(--mk-primary, color-mix(in srgb, CanvasText 45%, transparent))); }' +
        '.avatar { width: ' + (h - 6) + 'px; height: ' + (h - 6) + 'px; border-radius: ' + avatarRadius + ';' +
        ' display: grid; place-items: center; background: var(--mk-primary, color-mix(in srgb, CanvasText 82%, Canvas)); color: var(--mk-on-primary, Canvas);' +
        ' font-weight: 700; font-size: ' + Math.max(9, Math.round(h * 0.34)) + 'px; object-fit: cover; }' +
        '.wrap { position: relative; }' +
        '.btn { position: relative; }' +
        '.nb, .count { min-width: 16px; height: 16px; padding: 0 4px; border-radius: 999px; display: inline-grid; place-items: center;' +
        ' background: var(--mk-error, #d32f2f); color: var(--mk-on-error, #fff); font-size: 10px; font-weight: 700; line-height: 1; }' +
        '.nb { position: absolute; top: -5px; ' + (align === 'left' ? 'right' : 'left') + ': -5px; }' +
        '.menu { position: absolute; ' + menuPlace + ' min-width: 210px; padding: 6px;' +
        ' background: var(--mk-surface-container, Canvas); color: var(--mk-on-surface, CanvasText);' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' font-family: var(--mk-font, system-ui); border-radius: var(--mk-radius, 10px);' +
        ' box-shadow: 0 8px 30px rgba(0,0,0,.25); display: none; z-index: 3; }' +
        '.menu.open { display: block; }' +
        '.head-row { display: flex; align-items: center; gap: 4px; padding-inline-end: 6px; }' +
        '.head-row .head { flex: 1; min-width: 0; }' +
        '.head { padding: 8px 10px; display: grid; color: inherit; text-decoration: none; border-radius: 7px; cursor: pointer; }' +
        '.head:hover { background: var(--mk-surface-container-high, color-mix(in srgb, CanvasText 10%, transparent)); }' +
        '.head .sub-line { font-size: .78em; opacity: .65; }' +
        '.item { display: flex; align-items: center; justify-content: space-between; gap: 10px; width: 100%;' +
        ' padding: 7px 10px; border: 0; border-radius: 7px; background: none; color: inherit; text-align: start;' +
        ' font-size: .9em; text-decoration: none; cursor: pointer; }' +
        '.item:hover:not(:disabled) { background: var(--mk-surface-container-high, color-mix(in srgb, CanvasText 10%, transparent)); }' +
        '.item:disabled { cursor: default; opacity: .85; }' +
        '.item.out { color: var(--mk-error, color-mix(in srgb, red 70%, CanvasText)); }' +
        '.chev { opacity: .55; }' +
        '.group { padding: 8px 10px 4px; font-size: .72em; font-weight: 600; letter-spacing: .06em; text-transform: uppercase;' +
        ' color: var(--mk-on-surface-variant, color-mix(in srgb, CanvasText 65%, transparent)); }' +
        '.item.in { padding-inline-start: 22px; }' +
        '.grow { flex: 1; text-align: start; }' +
        // Flyout submenus: a sibling panel of the parent row, opening away
        // from the anchored side and growing away from the anchored edge.
        '.has-sub { position: relative; }' +
        '.has-sub > .sub { position: absolute; ' +
        (flyLeft ? 'right: calc(100% - 2px);' : 'left: calc(100% - 2px);') +
        (edge === 'top' ? ' top: -6px;' : ' bottom: -6px;') +
        ' min-width: 180px; max-height: 60vh; overflow-y: auto; padding: 6px; display: none;' +
        ' background: var(--mk-surface-container, Canvas); color: var(--mk-on-surface, CanvasText);' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' border-radius: var(--mk-radius, 10px); box-shadow: 0 8px 30px rgba(0,0,0,.25); z-index: 1; }' +
        '.has-sub:hover > .sub, .has-sub.open > .sub { display: block; }' +
        '.has-sub:hover > .parent, .has-sub.open > .parent { background: var(--mk-surface-container-high, color-mix(in srgb, CanvasText 10%, transparent)); }' +
        // A round button around ONE glyph: the sun and moon are small inside
        // their own em box and sit off its centre, so a padded text button drew
        // them low and tiny. A fixed square with the glyph centred by flex - and
        // a size of its own - makes the three states the same shape.
        '.sw { display: inline-flex; align-items: center; justify-content: center; width: 28px; height: 28px;' +
        ' padding: 0; border: 1px solid transparent; border-radius: 999px; background: none;' +
        ' color: var(--mk-on-surface-variant, color-mix(in srgb, CanvasText 65%, transparent)); cursor: pointer;' +
        ' line-height: 1; }' +
        '.sw svg { width: 18px; height: 18px; display: block; }' +
        '.sw:hover { border-color: var(--mk-outline, color-mix(in srgb, CanvasText 25%, transparent)); }' +
        // One pair, the glyph's colour and the fill it sits on: on-surface on
        // surface-container-high. It used to take on-secondary-container -
        // the colour meant for a secondary-container fill - over this other
        // fill, and a theme whose two differ drew a dark moon on dark and a
        // white sun on light.
        '.sw.on { color: var(--mk-on-surface, CanvasText); border-color: var(--mk-outline, color-mix(in srgb, CanvasText 25%, transparent));' +
        ' background: var(--mk-surface-container-high, color-mix(in srgb, CanvasText 10%, transparent)); }' +
        'hr { border: 0; border-top: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 15%, transparent)); margin: 6px 4px; }' +
        '.mark { font-weight: 700; }' +
        // Issue panel (ISSUE-01): a non-blocking floating card - no backdrop,
        // the page stays usable; the open dropdown (z-index 3) beats it.
        '.ip { position: fixed; width: min(340px, calc(100vw - 16px)); z-index: 2;' +
        ' background: var(--mk-surface-container, Canvas); color: var(--mk-on-surface, CanvasText);' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' border-radius: var(--mk-radius, 10px); box-shadow: 0 12px 40px rgba(0,0,0,.3);' +
        ' font-family: var(--mk-font, system-ui); font-size: 13px; }' +
        '.ip-head { display: flex; align-items: center; justify-content: space-between; gap: 8px;' +
        ' padding: 8px 12px; cursor: move; touch-action: none; user-select: none; font-weight: 600;' +
        ' border-bottom: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 15%, transparent)); }' +
        '.ip-x { border: 0; background: none; color: inherit; cursor: pointer; padding: 3px;' +
        ' display: grid; place-items: center; border-radius: 6px; }' +
        '.ip-x:hover { background: var(--mk-surface-container-high, color-mix(in srgb, CanvasText 10%, transparent)); }' +
        '.ip-body { display: grid; gap: 8px; padding: 10px 12px 12px; max-height: calc(100vh - 140px); overflow-y: auto; }' +
        '.ip-desc { width: 100%; resize: vertical; min-height: 64px; padding: 6px 8px; border-radius: 7px;' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' background: var(--mk-surface, Canvas); color: inherit; font: inherit; }' +
        '.ip-stage { position: relative; }' +
        '.ip-stage canvas { display: block; width: 100%; border-radius: 6px;' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent)); }' +
        '.ip-ov { position: absolute; inset: 0; cursor: crosshair; touch-action: none; }' +
        '.ip-sel { position: absolute; display: none; border: 1px dashed #fff; outline: 1px dashed #000;' +
        ' background: rgba(0,0,0,.15); pointer-events: none; }' +
        '.ip-tools { display: flex; flex-wrap: wrap; gap: 6px; }' +
        '.ip-tools button { padding: 5px 10px; border-radius: 7px; background: none; color: inherit;' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' cursor: pointer; font: inherit; font-size: .9em; }' +
        '.ip-tools button:hover { background: var(--mk-surface-container-high, color-mix(in srgb, CanvasText 10%, transparent)); }' +
        '.ip-cap-hint { flex-basis: 100%; margin: 0; }' +
        '.ip-opt { display: flex; align-items: center; gap: 8px; font-size: .85em; cursor: pointer; user-select: none; }' +
        '.ip-opt input { margin: 0; accent-color: var(--mk-secondary, var(--mk-primary, CanvasText)); }' +
        '.ip-note { margin: 0; font-size: .78em; opacity: .65; }' +
        '.ip-msg { margin: 0; font-size: .85em; color: var(--mk-error, color-mix(in srgb, red 70%, CanvasText)); }' +
        '.ip-actions { display: flex; justify-content: flex-end; }' +
        '.ip-send { padding: 6px 14px; border-radius: 7px; border: 1px solid transparent; cursor: pointer;' +
        ' background: var(--mk-primary, CanvasText); color: var(--mk-on-primary, Canvas); font: inherit; font-size: .9em; }' +
        '.ip-send:hover { filter: brightness(1.1); }' +
        '.ip-send:disabled { opacity: .6; cursor: default; }' +
        // Developer bar (DEV-10): a top-center strip driving the UI test
        // mode, collapsible to a small DEV tab; the frame marks every page
        // served under a simulated identity. Amber on purpose: NOT themed,
        // it must stand out on any application.
        '.db-frame { position: fixed; inset: 0; pointer-events: none; border: 3px solid #f59e0b; z-index: 1; }' +
        // Draggable along its edge, like the plug strip at the bottom: the one
        // real defect of a fixed bar is that it covers something. --db-x is
        // the anchor, unset meaning centred.
        '.db { position: fixed; top: 0; left: var(--db-x, 50%); transform: translateX(-50%); z-index: 2;' +
        ' display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 6px 10px;' +
        ' max-width: min(720px, calc(100vw - 20px));' +
        ' background: var(--mk-surface-container, Canvas); color: var(--mk-on-surface, CanvasText);' +
        ' border: 1px solid #f59e0b; border-top: 0; border-radius: 0 0 10px 10px;' +
        ' box-shadow: 0 8px 30px rgba(0,0,0,.25); font-family: var(--mk-font, system-ui); font-size: 12px; }' +
        '.db.min > *:not(.db-tab) { display: none; }' +
        // Collapsed, the bar body vanishes entirely: only the handle stays,
        // sliding up to the viewport edge.
        '.db.min { padding: 0; border: 0; box-shadow: none; }' +
        // The handle: a drawer pull hanging under the bar, CENTERED, so the
        // bar retracts around it without the handle jumping sideways.
        '.db-tab { position: absolute; top: 100%; left: 50%; transform: translateX(-50%);' +
        ' display: flex; align-items: center; gap: 5px; padding: 2px 10px; font: inherit;' +
        ' cursor: grab; touch-action: none; user-select: none;' +
        ' background: var(--mk-surface-container, Canvas); color: inherit;' +
        ' border: 1px solid #f59e0b; border-top: 0; border-radius: 0 0 8px 8px; }' +
        '.db-tab:active { cursor: grabbing; }' +
        // The word and its chevron in the bar's orange, like the plug tab: no
        // filled badge. Darker on a light page, where #f59e0b reads at 2:1.
        '.db-badge, .db-chev { color: light-dark(#b45309, #f59e0b); }' +
        '.db-badge { font-weight: 700; font-size: 12px; }' +
        '.db label { display: flex; align-items: center; gap: 5px; }' +
        // Scoped to the text input: a bare ".db input" would also stretch the
        // popup's checkboxes to this width.
        '.db .db-user { padding: 4px 6px; border-radius: 6px; font: inherit; color: inherit; width: 120px;' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' background: var(--mk-surface, Canvas); }' +
        '.db-dd { position: relative; }' +
        '.db-roles-btn { padding: 4px 10px; border-radius: 6px; font: inherit; color: inherit; cursor: pointer;' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' background: var(--mk-surface, Canvas); }' +
        // z-index: with auto, the bar's LATER flex items (the note) paint
        // over the popup's top - seen as a "transparent" panel start.
        '.db-pop { position: absolute; top: calc(100% + 6px); left: 0; min-width: 190px; max-height: 50vh;' +
        ' overflow-y: auto; padding: 6px; display: none; z-index: 1;' +
        ' background: var(--mk-surface-container, Canvas); color: var(--mk-on-surface, CanvasText);' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent));' +
        ' border-radius: 10px; box-shadow: 0 8px 30px rgba(0,0,0,.25); }' +
        '.db-pop.open { display: block; }' +
        '.db-opt { display: flex; align-items: center; gap: 7px; padding: 3px 6px; border-radius: 6px;' +
        ' cursor: pointer; font-size: 12px; }' +
        '.db-opt:hover { background: var(--mk-surface-container-high, color-mix(in srgb, CanvasText 10%, transparent)); }' +
        '.db-opt input { margin: 0; accent-color: var(--mk-secondary, var(--mk-primary, CanvasText)); }' +
        // margin-left auto: the actions sit apart, at the bar's right edge.
        '.db-apply { margin-inline-start: auto; padding: 4px 12px; border-radius: 6px; border: 1px solid transparent; cursor: pointer;' +
        ' background: var(--mk-primary, CanvasText); color: var(--mk-on-primary, Canvas); font: inherit; }' +
        '.db-apply:disabled { opacity: .6; cursor: default; }' +
        '.db-exit { padding: 4px 10px; border-radius: 6px; background: none; cursor: pointer; font: inherit;' +
        ' color: var(--mk-error, color-mix(in srgb, red 70%, CanvasText));' +
        ' border: 1px solid var(--mk-outline, color-mix(in srgb, CanvasText 22%, transparent)); }' +
        '.db-note { flex-basis: 100%; margin: 0; font-size: .75rem; opacity: .65; line-height: 1.35; }' +
        '.db-err { flex-basis: 100%; margin: 0; font-size: .8rem; color: var(--mk-error, color-mix(in srgb, red 70%, CanvasText)); }' +
        '__MK_EVAL_CSS__' +
        '</style>' +
        '<div class="wrap">' +
        '<button class="btn" id="toggle" aria-haspopup="menu">' +
        (namePos === 'before' && auth ? '<span class="name">' + esc(data.username) + '</span>' : '') +
        (auth && data.avatar
          ? '<img class="avatar" src="' + esc(data.avatar) + '" alt="">'
          : '<span class="avatar">' + esc(auth ? (data.initials || '?') : '-') + '</span>') +
        (namePos === 'after' && auth ? '<span class="name">' + esc(data.username) + '</span>' : '') +
        (notifHere && data.notifications.total
          ? '<span class="nb">' + (data.notifications.total > 99 ? '99+' : data.notifications.total) + '</span>' : '') +
        '</button>' +
        '<div class="menu" id="menu" role="menu">' + items.join('') + '__MK_EVAL__</div>' +
        '</div>';
      // The snackbars on screen outlive a redraw: the count that moved with
      // the same notification redraws the button a moment after one shows.
      if (this.snacks) this.snacks.attach(this.shadowRoot);

      const menu = this.shadowRoot.getElementById('menu');
      const closeSubs = () => {
        for (const o of this.shadowRoot.querySelectorAll('.has-sub.open')) o.classList.remove('open');
      };
      // Read at the moment of opening, so it is the page someone is looking
      // at - not the one this component was drawn on.
      const stampHere = () => {
        const head = this.shadowRoot.querySelector('a.head');
        if (!head) return;
        head.setAttribute('href', '/profile?from=' +
          encodeURIComponent(location.pathname + location.search + location.hash));
      };
      this.shadowRoot.getElementById('toggle').addEventListener('click', (e) => {
        e.stopPropagation();
        // A preview's menu is pinned open, so its own button does not shut it.
        if (this.getAttribute('open') !== null) return;
        closeSubs();
        menu.classList.toggle('open');
        if (menu.classList.contains('open')) stampHere();
      });
      // Open on arrival, when asked. A preview of the account menu with the
      // menu shut is a preview of a round button: the rows, their labels and
      // the submenus are the part a palette or a translation is judged on.
      // open="issue" opens the report form instead - a screen of its own, with
      // its own strings, and no way to reach it from a preview where clicking
      // does nothing.
      //
      // Either way it stays open: the click-away that shuts a real menu would
      // shut this one on the first click anywhere, and a preview one can empty
      // by accident is a preview with a trap in it.
      const openWith = this.getAttribute('open');
      if (openWith === 'issue') {
        openIssuePanel(this.shadowRoot, L, true);
        // The button itself has no business here. This instance exists to host
        // the panel - which is position: fixed, so it does not go with it - and
        // an avatar floating beside a report form is a second subject on a
        // screen that has one.
        const w = this.shadowRoot.querySelector('.wrap');
        if (w) w.style.display = 'none';
      } else if (openWith !== null) {
        menu.classList.add('open');
        stampHere();
        // open="apps" also unfolds the Applications submenu: the catalogue
        // editor previews THAT list, and a folded row is not a preview of it.
        const apps = openWith === 'apps' && this.shadowRoot.querySelector('.has-sub[data-sub="apps"]');
        if (apps) apps.classList.add('open');
      } else {
        document.addEventListener('click', () => { closeSubs(); menu.classList.remove('open'); });
      }
      menu.addEventListener('click', (e) => e.stopPropagation());
      if (data.notifications && !this.watchingNotifications && page() && page().onEvent) this.watchNotifications();
      this.syncNotifyWorker(data);

      // Flyout submenus: hover opens them (pure CSS); a click PINS them for
      // touch screens. Opening one - by hover or click - closes every other:
      // a single panel is ever visible.
      for (const box of this.shadowRoot.querySelectorAll('.has-sub')) {
        box.addEventListener('mouseenter', () => {
          for (const o of this.shadowRoot.querySelectorAll('.has-sub.open')) {
            if (o !== box) o.classList.remove('open');
          }
        });
        box.querySelector('.parent').addEventListener('click', () => {
          const was = box.classList.contains('open');
          closeSubs();
          if (!was) box.classList.add('open');
        });
      }

      // The notifications drawer, along the side of the page opposite the
      // button, which it leaves in sight with its count: the menu closes as
      // it opens.
      const nd = this.shadowRoot.querySelector('[data-notify-drawer]');
      if (nd) {
        nd.addEventListener('click', () => {
          closeSubs();
          menu.classList.remove('open');
          const dr = this.notifyDrawer || (this.notifyDrawer = document.createElement('meerkat-notify-drawer'));
          dr.open({
            labels: L, themeCss: data.themeCss, opener: this,
            place: align === 'left' ? { top: 0, bottom: 0, right: 0, side: 'r' } : { top: 0, bottom: 0, left: 0, side: 'l' },
            board: data.notifications.page, route: this.getAttribute('route') || '',
          });
        });
      }

      // Switching tenant may land on the group choice (exclusive mode):
      // follow wherever the gateway redirected instead of a blind reload.
      for (const b of this.shadowRoot.querySelectorAll('[data-tenant]')) {
        b.addEventListener('click', () => {
          const body = new URLSearchParams({ tenant: b.dataset.tenant, next: location.pathname + location.search });
          fetch('/select-tenant', { method: 'POST', body, credentials: 'same-origin' })
            .then((res) => { location.href = res.redirected ? res.url : location.href; })
            .catch(() => location.reload());
        });
      }
      for (const b of this.shadowRoot.querySelectorAll('[data-group]')) {
        b.addEventListener('click', () => {
          const body = new URLSearchParams({ group: b.dataset.group, next: location.pathname + location.search });
          fetch('/select-group', { method: 'POST', body, credentials: 'same-origin' })
            .then(() => location.reload());
        });
      }
      // The menu says WHO chose; what the page then does is the agent's.
      for (const b of this.shadowRoot.querySelectorAll('[data-lang]')) {
        b.addEventListener('click', () => { if (page()) page().pickLanguage(b.dataset.lang); });
      }
      // The scheme cycles IN PLACE - no re-render, the menu stays open.
      const cyc = this.shadowRoot.querySelector('[data-scheme-cycle]');
      if (cyc) cyc.addEventListener('click', () => {
        const v = cyc.dataset.schemeCycle;
        this.pickScheme(v);
        const step = this.schemeStep(v);
        cyc.innerHTML = schemeIcon(step.shown);
        cyc.dataset.schemeCycle = step.next;
      });
      this.paintSchemeSwitch();
      const out = this.shadowRoot.getElementById('logout');
      if (out) out.addEventListener('click', () => {
        // Tell the other pages of this browser before leaving: they lose the
        // session at the same instant, and without the message they would go
        // on looking signed in until their next call failed.
        fetch('/logout', { method: 'POST', credentials: 'same-origin' }).then(() => {
          if (page()) page().signedOut();
          location.href = '/login';
        });
      });
      // Open the issue panel: the menu closes, the panel floats free of it.
      //
      // Not in a preview. The row would shut the menu that was pinned open and
      // cover the bar with a form that has a screen of its own - two subjects
      // on one screen, and the pinned one gone. Drawn and inert, like Capture
      // and Send inside the panel itself.
      const iss = this.shadowRoot.getElementById('issue');
      if (iss && openWith === null) iss.addEventListener('click', () => {
        closeSubs();
        menu.classList.remove('open');
        openIssuePanel(this.shadowRoot, L);
      });
      // The developer bar (DEV-10): the menu entry opens it for editing; an
      // ALREADY running test shows it on every page load, frame included.
      const dt = this.shadowRoot.getElementById('devtools');
      if (dt) dt.addEventListener('click', () => {
        closeSubs();
        menu.classList.remove('open');
        openDevBar(this.shadowRoot, data, this.getAttribute('route'), sim, false);
      });
      if (sim && sim.active) openDevBar(this.shadowRoot, data, this.getAttribute('route'), sim, true);

      function parent(id, text) {
        return '<button class="item parent" data-sub="' + id + '"><span>' + esc(text) + '</span><span class="chev">›</span></button>';
      }
      function mark() { return '<span class="mark">✓</span>'; }
    }
  }

  // The desktop, when the browser lets this origin show on it: a secure
  // context and a permission the reader gave (asked on the notifications
  // page, from a click - never here, never on load).
  // Never asked yet, where it can be: the snackbar offers it.
  function deskAskable() {
    try {
      return window.isSecureContext && typeof Notification === 'function' && Notification.permission === 'default';
    } catch (e) { return false; }
  }

  // Asks the browser, from the click that called it. The callback form too:
  // an older Safari answers only through it.
  function askDesktop() {
    return new Promise((done) => {
      try {
        const asked = Notification.requestPermission(done);
        if (asked && asked.then) asked.then(done, done);
      } catch (e) { done(); }
    });
  }

  function desktopAllowed() {
    try {
      return window.isSecureContext && typeof Notification === 'function' && Notification.permission === 'granted';
    } catch (e) { return false; }
  }

  // One notification on the desktop. Tagged with its id, or with its group
  // for a message sent to every tenant: every tab of this reader hears the
  // same news, in whichever tenant, and the system shows it once. A click on it
  // opens the notifications page; its buttons are the detail (Open) and then
  // the actions, as many as the system shows - what does not fit stays on the
  // page. Buttons need the notification shown by a service worker (and a
  // phone accepts no other kind): the gateway's own, registered here the first
  // time. When it cannot be - a page whose policy refuses workers, a browser
  // without them, a private window - the page makes it itself, without
  // buttons; and the snackbar says it in any case once the tab is seen again.
  function showOnDesktop(it, go, lang, L, page) {
    return notifyWorker()
      .then((reg) => {
        // A deployment may have changed the worker: looked at once per page,
        // when it is used - never on load.
        if (!notifyChecked) { notifyChecked = true; reg.update().catch(() => {}); }
        const d = desktopData(it, L, page);
        const max = typeof Notification.maxActions === 'number' ? Notification.maxActions : 2;
        const buttons = [];
        // What the reader is asked to do first: acknowledge, or its actions
        // (never both), then Open when there is room left.
        if (d.ack && L.notifAck) buttons.push({ action: 'ack', title: L.notifAck });
        d.actions.forEach((a, i) => { if (buttons.length < max && a.label) buttons.push({ action: 'act' + i, title: a.label }); });
        if (d.detail && L.notifOpen && buttons.length < max) buttons.push({ action: 'open', title: L.notifOpen });
        return reg.showNotification(it.title, {
          body: it.body || '', tag: it.group || it.id, icon: '/meerkat/favicon', lang: lang || '', data: d, actions: buttons
        });
      })
      .then(() => true)
      .catch(() => pageNotification(it, go, lang));
  }

  // What the worker needs to answer a click, without reading the list: the
  // addresses made whole against this page, and the words of a result in the
  // reader's language.
  function desktopData(it, L, page) {
    const abs = (u) => { try { return new URL(u, location.href).href; } catch (e) { return ''; } };
    return {
      id: it.id, page: abs(page),
      done: L.notifDone || 'Done', failed: L.notifFailed || 'Failed', acked: L.notifAcked || 'Done',
      ack: !!(it.ack && !it.acknowledged),
      detail: it.detail ? { url: abs(it.detail.url), external: !!it.detail.external } : null,
      actions: (it.actions || []).map((a) => ({ label: a.label, url: abs(a.url), external: !!a.external, method: a.method || 'GET', body: a.body }))
    };
  }

  // The worker (ee/notify/worker.go): one registration for the origin, at a
  // scope that serves nothing - it controls no page and intercepts no
  // request. Asked once per page: the answer, refusal included, is kept.
  const NOTIFY_SW = '__MK_NOTIFY_SW__';
  const NOTIFY_SW_SCOPE = '__MK_NOTIFY_SW_SCOPE__';
  let notifyReg = null;
  let notifyChecked = false;
  function notifyWorker() {
    if (notifyReg) return notifyReg;
    notifyReg = new Promise((resolve, reject) => {
      const sw = navigator.serviceWorker;
      if (!sw || typeof sw.register !== 'function') { reject(new Error('no service worker')); return; }
      const scope = new URL(NOTIFY_SW_SCOPE, location.origin).href;
      sw.getRegistration(scope)
        .then((reg) => {
          // The application's own worker may answer for the scope (one at
          // "/" covers everything): only ours will do.
          if (reg && reg.scope === scope && reg.active) return reg;
          return sw.register(NOTIFY_SW, { scope: NOTIFY_SW_SCOPE });
        })
        .then(activeWorker)
        .then(resolve, reject);
    });
    notifyReg.catch(() => {});
    return notifyReg;
  }

  // Ours only, found by its scope: an application's own worker stays.
  function dropNotifyWorker() {
    notifyReg = null;
    const sw = navigator.serviceWorker;
    if (!sw || typeof sw.getRegistration !== 'function') return;
    const scope = new URL(NOTIFY_SW_SCOPE, location.origin).href;
    sw.getRegistration(scope)
      .then((reg) => (reg && reg.scope === scope ? reg.unregister() : false))
      .catch(() => {});
  }

  // A worker shows nothing before it is active: the first registration
  // waits for it to install.
  function activeWorker(reg) {
    if (reg.active) return reg;
    const w = reg.installing || reg.waiting;
    if (!w) return Promise.reject(new Error('no worker'));
    return new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error('worker not active')), 10000);
      w.addEventListener('statechange', () => {
        if (w.state === 'activated') { clearTimeout(t); resolve(reg); }
        else if (w.state === 'redundant') { clearTimeout(t); reject(new Error('worker discarded')); }
      });
    });
  }

  // A click on a notification the worker showed, when no window is on the
  // notifications page: the worker controls no page and so cannot move one.
  // It asks which pages carry this button (hello) and tells one to go
  // (open). Only our worker is heard, and only an address of this origin.
  function listenToNotifyWorker() {
    const sw = navigator.serviceWorker;
    if (!sw || window.__meerkatNotifyWorker) return;
    window.__meerkatNotifyWorker = true;
    sw.addEventListener('message', (e) => {
      const d = e.data || {};
      let ours = false;
      try { ours = !!e.source && new URL(e.source.scriptURL).pathname === NOTIFY_SW && e.origin === location.origin; } catch (err) {}
      if (!ours) return;
      if (d.meerkatNotify === 'hello' && e.ports && e.ports[0]) e.ports[0].postMessage('here');
      if (d.meerkatNotify === 'open') {
        try {
          const to = new URL(d.url, location.href);
          if (to.origin === location.origin) location.href = to.href;
        } catch (err) {}
      }
    });
    if (typeof sw.startMessages === 'function') sw.startMessages();
  }

  // The notification the page makes itself: no button, refused on a phone.
  // False when the browser refuses it, and the snackbar says it instead.
  function pageNotification(it, go, lang) {
    try {
      const n = new Notification(it.title, { body: it.body || '', tag: it.group || it.id, icon: '/meerkat/favicon', lang: lang || '' });
      n.onclick = (e) => {
        if (e && e.preventDefault) e.preventDefault();
        try { window.focus(); } catch (err) {}
        n.close();
        go();
      };
      return true;
    } catch (e) { return false; }
  }

  __MK_SNACKBAR__

  function esc(s) {
    return String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  // ---- Developer bar (DEV-10) ------------------------------------------

  // The UI test bar: browse THIS route as a simulated identity to SEE what a
  // role sees. A singleton in the shadow root; while a test runs it returns
  // on every page load - collapsed to a small DEV tab when the developer
  // tucked it away (remembered per tab) - with the amber frame around the
  // page. Apply pushes the simulation server-side then reloads: the very
  // page on screen is served as that identity.
  let devBar = null;
  function openDevBar(root, data, route, sim, fromLoad) {
    const L = data.labels || {};
    const active = !!(sim && sim.active);
    const lb = (k, d) => L[k] || d;
    let collapsed = false;
    try { collapsed = fromLoad && sessionStorage.getItem('mk-devbar-min') === '1'; } catch (e) { /* opaque storage */ }
    if (devBar && root.contains(devBar)) {
      devBar.classList.remove('min');
      try { sessionStorage.removeItem('mk-devbar-min'); } catch (e) { /* ditto */ }
      return;
    }
    if (active && !root.querySelector('.db-frame')) {
      const frame = document.createElement('div');
      frame.className = 'db-frame';
      root.appendChild(frame);
    }
    // Defaults: the developer THEMSELVES with their CURRENT roles checked -
    // the natural start is taking roles away one by one.
    const checked = new Set(active ? (sim.roles || []) : (data.roles || []));
    let catalogRoles = [];
    const bar = document.createElement('div');
    bar.className = 'db' + (collapsed ? ' min' : '');
    bar.innerHTML =
      '<button class="db-tab" title="' + esc(lb('devTools', 'UI test mode')) + '">' +
      '<span class="db-badge">DEV</span><span class="db-chev">' + (collapsed ? '▾' : '▴') + '</span></button>' +
      '<label><span>' + esc(lb('devUser', 'User')) + '</span>' +
      '<input class="db-user" list="db-users" value="' + esc(active ? sim.user : (data.username || '')) + '"></label>' +
      '<datalist id="db-users"></datalist>' +
      '<div class="db-dd"><button class="db-roles-btn"></button><div class="db-pop"></div></div>' +
      '<button class="db-apply">' + esc(lb('devApply', 'Apply')) + '</button>' +
      '<button class="db-exit">' + esc(active ? lb('devExit', 'Exit test') : lb('cancel', 'Cancel')) + '</button>' +
      '<p class="db-note">' + esc(lb('devNote', 'A developer lens, not a privilege: it needs the developer capability, applies only to your own session on this application, and every call is flagged as a test to the backend and logged under your real name.')) +
      '</p><p class="db-err" hidden></p>';
    root.appendChild(bar);
    devBar = bar;

    const q = (s) => bar.querySelector(s);
    const err = (text) => { const e = q('.db-err'); e.textContent = text; e.hidden = !text; };
    const rolesLabel = () => {
      q('.db-roles-btn').textContent = lb('devRoles', 'Roles') + ' (' + checked.size + ') ▾';
    };
    // The role checklist: the catalog first, plus any checked stragglers
    // (a role of the running test that left the catalog stays visible).
    const renderRoles = () => {
      const pop = q('.db-pop');
      pop.innerHTML = '';
      const all = catalogRoles.slice();
      for (const r of checked) if (!all.includes(r)) all.push(r);
      for (const r of all) {
        const opt = document.createElement('label');
        opt.className = 'db-opt';
        const c = document.createElement('input');
        c.type = 'checkbox';
        c.checked = checked.has(r);
        c.addEventListener('change', () => {
          if (c.checked) checked.add(r); else checked.delete(r);
          rolesLabel();
        });
        const name = document.createElement('span');
        name.textContent = r;
        opt.append(c, name);
        pop.append(opt);
      }
      rolesLabel();
    };
    renderRoles();
    // Candidates come from the SAME catalog the dev swagger forges from
    // (dev-gated, same exposure switch). Failing quietly keeps the bar
    // usable: the checked set is still editable.
    fetch('/meerkat/apidocs/catalog.json', { credentials: 'same-origin' })
      .then(r => (r.ok ? r.json() : null))
      .then(cat => {
        if (!cat) return;
        catalogRoles = cat.roles || [];
        const dl = q('#db-users');
        for (const u of (cat.users || [])) {
          const o = document.createElement('option');
          o.value = u.name;
          dl.append(o);
        }
        renderRoles();
      })
      .catch(() => {});
    q('.db-roles-btn').addEventListener('click', () => q('.db-pop').classList.toggle('open'));
    // Same shadow-retargeting dance as the menu: inner clicks stop here (a
    // click on the checklist must not close it), outside clicks close.
    bar.addEventListener('click', (e) => {
      e.stopPropagation();
      if (!e.target.closest('.db-dd')) q('.db-pop').classList.remove('open');
    });
    document.addEventListener('click', () => q('.db-pop').classList.remove('open'));
    // Where the bar sits, as a FRACTION of the viewport: a pixel offset saved
    // on a wide screen puts it off a narrow one. Clamped on every placement
    // rather than on save, so a window that shrinks keeps it reachable.
    let anchor = 0.5, dragged = false;
    const place = (fraction) => {
      const half = bar.getBoundingClientRect().width / 2;
      const lo = half + 8, hi = Math.max(lo, window.innerWidth - half - 8);
      anchor = Math.min(Math.max(fraction * window.innerWidth, lo), hi) / window.innerWidth;
      bar.style.setProperty('--db-x', (anchor * 100).toFixed(3) + '%');
    };
    try {
      const saved = parseFloat(localStorage.getItem('mk-devbar-x'));
      if (saved >= 0 && saved <= 1) anchor = saved;
    } catch (e) { /* opaque storage: it stays centred */ }
    place(anchor);
    window.addEventListener('resize', () => place(anchor));
    const tab = q('.db-tab');
    tab.addEventListener('click', () => {
      // The browser fires a click at the end of a drag; swallowing it is what
      // keeps moving the bar from also collapsing it.
      if (dragged) { dragged = false; return; }
      const min = bar.classList.toggle('min');
      q('.db-chev').textContent = min ? '▾' : '▴';
      try { sessionStorage.setItem('mk-devbar-min', min ? '1' : '0'); } catch (e) { /* opaque storage */ }
    });
    tab.addEventListener('pointerdown', (e) => {
      const start = e.clientX;
      const rect = bar.getBoundingClientRect();
      const grip = start - (rect.left + rect.width / 2);
      dragged = false;
      tab.setPointerCapture(e.pointerId);
      const move = (ev) => {
        // Under a few pixels it is a click: a handle that slides when someone
        // means to collapse it is a handle that fights back.
        if (!dragged && Math.abs(ev.clientX - start) < 4) return;
        dragged = true;
        place((ev.clientX - grip) / window.innerWidth);
      };
      const up = () => {
        tab.removeEventListener('pointermove', move);
        tab.removeEventListener('pointerup', up);
        if (dragged) {
          try { localStorage.setItem('mk-devbar-x', String(anchor)); } catch (e) { /* ditto */ }
        }
      };
      tab.addEventListener('pointermove', move);
      tab.addEventListener('pointerup', up);
    });
    const apply = () => {
      const user = q('.db-user').value.trim();
      const btn = q('.db-apply');
      btn.disabled = true;
      err('');
      fetch('/meerkat/dev-sim', {
        method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ route: route, user: user, roles: Array.from(checked) })
      }).then(r => {
        if (!r.ok) return r.json().then(b => { throw new Error(b && b.error || ''); });
        location.reload();
      }).catch(e => {
        btn.disabled = false;
        err((e && e.message) || 'Could not update the test mode.');
      });
    };
    q('.db-apply').addEventListener('click', apply);
    q('.db-user').addEventListener('keydown', e => { if (e.key === 'Enter') apply(); });
    q('.db-exit').addEventListener('click', () => {
      if (!active) {
        bar.remove();
        devBar = null;
        return;
      }
      fetch('/meerkat/dev-sim?route=' + encodeURIComponent(route), { method: 'DELETE', credentials: 'same-origin' })
        .then(() => location.reload());
    });
    // No autofocus: focusing a datalist input pops its suggestion list open
    // uninvited - the field is one click away when the dev wants it.
  }

  // ---- Issue reports (ISSUE-01) ----------------------------------------

  // The console ring buffer: installed only when the payload says the tracker
  // is on, so pages of a gateway with the feature off keep a pristine console.
  // The originals are always called - devtools output never changes - and the
  // hook itself may NEVER break the app (every push is fenced).
  let issueRing = null;
  function hookConsole() {
    if (issueRing) return;
    issueRing = [];
    const cut = (s) => String(s).slice(0, 500);
    const push = (level, text) => {
      issueRing.push({ level: level, at: new Date().toISOString(), text: cut(text) });
      if (issueRing.length > 150) issueRing.shift();
    };
    const fmt = (a) => {
      if (typeof a === 'string') return a;
      if (a instanceof Error) return (a.name || 'Error') + ': ' + a.message + (a.stack ? '\n' + cut(a.stack) : '');
      try { return JSON.stringify(a); } catch { try { return String(a); } catch { return '[unserializable]'; } }
    };
    for (const level of ['log', 'info', 'warn', 'error']) {
      const orig = console[level].bind(console);
      console[level] = (...args) => {
        try { push(level, args.map(fmt).join(' ')); } catch {}
        orig(...args);
      };
    }
    addEventListener('error', (e) => {
      push('error', (e.message || 'error') + ' @ ' + (e.filename || '?') + ':' + (e.lineno || 0));
    });
    addEventListener('unhandledrejection', (e) => { push('error', 'unhandledrejection: ' + fmt(e.reason)); });
  }

  // Byte budgets: the encoded screenshot, then the whole JSON body, must fit
  // under the gateway's 2 MiB cap with headroom.
  const ISSUE_MAX_SHOT = 1400000;
  const ISSUE_MAX_JSON = 1900000;

  // The floating report panel: a singleton card in the component's shadow
  // root. No backdrop - the page stays fully usable while it is open - and
  // the header drags it out of the way of the bug being reported.
  let issuePanel = null;
  // pinned: the panel cannot be shut. For a preview, where closing it leaves an
  // empty page and no way back but a reload - and where the cross is part of
  // what is being looked at, so it stays drawn and simply does nothing.
  function openIssuePanel(root, L, pinned) {
    const lb = (k, d) => L[k] || d;
    if (issuePanel) { issuePanel.querySelector('.ip-desc').focus(); return; }
    const canCapture = !!(navigator.mediaDevices && navigator.mediaDevices.getDisplayMedia);
    const p = document.createElement('div');
    p.className = 'ip';
    p.setAttribute('role', 'dialog');
    p.setAttribute('aria-label', lb('openIssue', 'Report an issue'));
    const xSvg = '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg>';
    p.innerHTML =
      '<div class="ip-head"><span>' + esc(lb('openIssue', 'Report an issue')) + '</span>' +
      '<button class="ip-x" title="' + esc(lb('cancel', 'Cancel')) + '">' + xSvg + '</button></div>' +
      '<div class="ip-body">' +
      '<textarea class="ip-desc" rows="4" placeholder="' + esc(lb('issueDescription', 'Describe the problem')) + '"></textarea>' +
      '<div class="ip-stage"></div>' +
      '<div class="ip-tools"></div>' +
      '<label class="ip-opt"><input type="checkbox" class="ip-console"><span>' +
      esc(lb('issueIncludeConsole', 'Attach recent console output')) + '</span></label>' +
      '<p class="ip-note">' + esc(lb('issueContextNote', 'The page address and browser details are attached to your report.')) + '</p>' +
      '<p class="ip-msg" hidden></p>' +
      '<div class="ip-actions"><button class="ip-send">' + esc(lb('issueSend', 'Send')) + '</button></div>' +
      '</div>';
    root.appendChild(p);
    issuePanel = p;
    p.style.left = Math.max(8, innerWidth - 356) + 'px';
    p.style.top = '72px';

    const q = (sel) => p.querySelector(sel);
    const desc = q('.ip-desc'), stage = q('.ip-stage'), tools = q('.ip-tools'),
      msgEl = q('.ip-msg'), send = q('.ip-send');
    const st = { full: null, shot: null, rect: null, busy: false };
    const msg = (text) => {
      msgEl.hidden = !text;
      msgEl.textContent = text || '';
    };
    const btn = (cls, label) => '<button class="' + cls + '">' + esc(label) + '</button>';
    const close = () => { p.remove(); issuePanel = null; };
    if (!pinned) {
      q('.ip-x').addEventListener('click', close);
      p.addEventListener('keydown', (e) => { if (e.key === 'Escape') close(); });
    }

    // Drag by the header (pointer capture keeps events flowing off-panel);
    // clamped so at least a grabbable corner always stays on screen.
    const head = q('.ip-head');
    head.addEventListener('pointerdown', (e) => {
      if (e.target.closest('button')) return;
      const r = p.getBoundingClientRect(), dx = e.clientX - r.left, dy = e.clientY - r.top;
      head.setPointerCapture(e.pointerId);
      const mv = (ev) => {
        p.style.left = Math.min(Math.max(ev.clientX - dx, 60 - r.width), innerWidth - 60) + 'px';
        p.style.top = Math.min(Math.max(ev.clientY - dy, 0), innerHeight - 40) + 'px';
      };
      const up = () => { head.removeEventListener('pointermove', mv); head.removeEventListener('pointerup', up); };
      head.addEventListener('pointermove', mv);
      head.addEventListener('pointerup', up);
    });

    // Wait for a frame that reflects the just-hidden panel: capture streams
    // emit on change, so two rVFC ticks; 300ms cap as universal fallback.
    const frameReady = (v) => new Promise((res) => {
      let done = false;
      const fin = () => { if (!done) { done = true; res(); } };
      if (v.requestVideoFrameCallback) v.requestVideoFrameCallback(() => v.requestVideoFrameCallback(fin));
      setTimeout(fin, 300);
    });

    // One-frame native capture. Called straight from a click (transient
    // activation required); Chrome-only dictionary members are ignored by the
    // other engines. NotAllowedError is a cancelled picker: benign silence.
    async function capture() {
      msg('');
      let stream;
      try {
        stream = await navigator.mediaDevices.getDisplayMedia(
          { video: true, audio: false, preferCurrentTab: true, selfBrowserSurface: 'include' });
      } catch (err) {
        if (!err || err.name !== 'NotAllowedError') msg(lb('issueCaptureFailed', 'Screen capture failed. Try again, or send the report without it.'));
        return;
      }
      try {
        const v = document.createElement('video');
        v.srcObject = stream; v.muted = true; v.playsInline = true;
        await v.play();
        p.style.visibility = 'hidden'; // keep the panel out of its own shot
        await frameReady(v);
        const k = Math.min(1, 1920 / Math.max(v.videoWidth || 1, v.videoHeight || 1));
        const c = document.createElement('canvas');
        c.width = Math.max(1, Math.round((v.videoWidth || 1) * k));
        c.height = Math.max(1, Math.round((v.videoHeight || 1) * k));
        c.getContext('2d').drawImage(v, 0, 0, c.width, c.height);
        st.full = st.shot = c; st.rect = null;
        renderPreview();
      } catch { msg(lb('issueCaptureFailed', 'Screen capture failed. Try again, or send the report without it.')); }
      finally {
        p.style.visibility = '';
        for (const t of stream.getTracks()) t.stop();
      }
    }

    const renderIdle = () => {
      st.full = st.shot = st.rect = null;
      stage.innerHTML = '';
      // ONE capture mode, the exact one: real pixels via
      // the native picker. A DOM re-render was tried and dropped - it can
      // erase the very glitch being reported. The hint under the button
      // reassures whoever shares a whole screen: nothing leaves the panel
      // before Send, and a crop step narrows the image first.
      tools.innerHTML = canCapture
        ? btn('ip-screen', lb('issueCaptureScreen', 'Capture the screen')) +
          '<p class="ip-note ip-cap-hint">' +
          esc(lb('issueCaptureHint', 'The capture stays in this panel until you send it; you can crop it to the relevant area first.')) +
          '</p>'
        : '';
      // Drawn but inert when pinned: Capture asks the browser to share a
      // screen, and a preview that opens a screen-sharing prompt at the person
      // tuning a palette is worse than useless. The button and its hint are
      // two of the strings being looked at, so they stay on the page.
      if (canCapture && !pinned) q('.ip-screen').addEventListener('click', capture);
    };

    const renderPreview = () => {
      stage.innerHTML = '';
      stage.appendChild(st.shot);
      tools.innerHTML = btn('ip-crop', lb('issueCrop', 'Crop')) +
        (st.shot !== st.full ? btn('ip-reset', lb('issueReset', 'Reset')) : '') +
        btn('ip-retake', lb('issueRecapture', 'Retake')) +
        btn('ip-remove', lb('issueRemove', 'Remove'));
      q('.ip-crop').addEventListener('click', renderCrop);
      const rs = q('.ip-reset');
      if (rs) rs.addEventListener('click', () => { st.shot = st.full; renderPreview(); });
      q('.ip-retake').addEventListener('click', capture);
      q('.ip-remove').addEventListener('click', renderIdle);
    };

    // Crop: drag a rectangle on the displayed canvas; width and height scale
    // by the SAME factor (aspect preserved), so one ratio maps the selection
    // back to full resolution. A sub-8px drag is an accidental click.
    const renderCrop = () => {
      st.rect = null;
      stage.innerHTML = '';
      stage.appendChild(st.shot);
      const ov = document.createElement('div'); ov.className = 'ip-ov';
      const sel = document.createElement('div'); sel.className = 'ip-sel';
      ov.appendChild(sel);
      stage.appendChild(ov);
      tools.innerHTML = btn('ip-apply', lb('issueApply', 'Apply')) + btn('ip-back', lb('cancel', 'Cancel'));
      const cl = (v, lo, hi) => Math.min(Math.max(v, lo), hi);
      ov.addEventListener('pointerdown', (e) => {
        const r = ov.getBoundingClientRect();
        const x0 = cl(e.clientX - r.left, 0, r.width), y0 = cl(e.clientY - r.top, 0, r.height);
        ov.setPointerCapture(e.pointerId);
        const mv = (ev) => {
          const x1 = cl(ev.clientX - r.left, 0, r.width), y1 = cl(ev.clientY - r.top, 0, r.height);
          st.rect = { x: Math.min(x0, x1), y: Math.min(y0, y1),
            w: Math.abs(x1 - x0), h: Math.abs(y1 - y0), dw: r.width };
          sel.style.cssText = 'display:block;left:' + st.rect.x + 'px;top:' + st.rect.y +
            'px;width:' + st.rect.w + 'px;height:' + st.rect.h + 'px;';
        };
        const up = () => {
          ov.removeEventListener('pointermove', mv);
          ov.removeEventListener('pointerup', up);
          if (st.rect && (st.rect.w < 8 || st.rect.h < 8)) { st.rect = null; sel.style.display = 'none'; }
        };
        ov.addEventListener('pointermove', mv);
        ov.addEventListener('pointerup', up);
      });
      q('.ip-apply').addEventListener('click', () => {
        if (st.rect) {
          const k = st.shot.width / st.rect.dw;
          const sx = Math.round(st.rect.x * k), sy = Math.round(st.rect.y * k);
          const sw = Math.max(1, Math.round(st.rect.w * k)), sh = Math.max(1, Math.round(st.rect.h * k));
          const c = document.createElement('canvas');
          c.width = sw; c.height = sh;
          c.getContext('2d').drawImage(st.shot, sx, sy, sw, sh, 0, 0, sw, sh);
          st.shot = c; // st.full untouched: Reset restores the original
        }
        renderPreview();
      });
      q('.ip-back').addEventListener('click', renderPreview);
    };

    // JPEG only (a PNG screen grab easily blows the cap), encoded once at
    // send time. Quality steps down, then the canvas shrinks: a safety net,
    // the 1920px grab cap makes the first attempt fit in practice.
    const encodeShot = () => {
      if (!st.shot) return '';
      let c = st.shot, qy = 0.85;
      for (let i = 0; i < 6; i++) {
        const uri = c.toDataURL('image/jpeg', qy);
        if (Math.ceil(uri.length * 3 / 4) <= ISSUE_MAX_SHOT) return uri;
        if (qy > 0.55) { qy -= 0.15; } else {
          const d = document.createElement('canvas');
          d.width = Math.max(1, Math.round(c.width * 0.7));
          d.height = Math.max(1, Math.round(c.height * 0.7));
          d.getContext('2d').drawImage(c, 0, 0, d.width, d.height);
          c = d; qy = 0.7;
        }
      }
      return null;
    };

    // Send is inert when pinned, for the same reason as Capture: nothing in a
    // preview should act. It would also strand the panel - the report goes out
    // by fetch, and a preview's fetch never comes back, so it would sit on
    // "Sending" for good.
    if (!pinned) send.addEventListener('click', () => {
      const text = desc.value.trim();
      if (!text) { msg(lb('issueDescriptionRequired', 'A description is required.')); desc.focus(); return; }
      if (st.busy) return;
      const shot = encodeShot();
      if (shot === null) { msg(lb('issueTooLarge', 'The screenshot is too large to send. Crop it, or remove it.')); return; }
      const body = {
        description: text,
        url: location.href,
        userAgent: navigator.userAgent,
        viewport: innerWidth + 'x' + innerHeight,
        screen: screen.width + 'x' + screen.height,
        dpr: devicePixelRatio || 1,
        language: navigator.language || '',
        console: q('.ip-console').checked ? (issueRing || []).slice() : []
      };
      if (shot) body.screenshot = shot;
      let json = JSON.stringify(body);
      while (json.length > ISSUE_MAX_JSON && body.console.length) {
        body.console.splice(0, Math.ceil(body.console.length / 2));
        json = JSON.stringify(body);
      }
      if (json.length > ISSUE_MAX_JSON) { msg(lb('issueTooLarge', 'The screenshot is too large to send. Crop it, or remove it.')); return; }
      st.busy = true;
      send.disabled = true;
      send.textContent = lb('issueSending', 'Sending...');
      fetch('/meerkat/issues', {
        method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' }, body: json
      }).then((res) => {
        if (!res.ok) throw new Error('http ' + res.status);
        // Send -> Sent -> close: once the report left there is nothing to
        // read here, the panel dismisses itself.
        send.textContent = lb('issueSent', 'Sent');
        setTimeout(close, 900);
      }).catch(() => {
        // Failure keeps everything: message, inputs, and a live Send button.
        msg(lb('issueFailed', 'Sending failed. Please try again.'));
        st.busy = false;
        send.disabled = false;
        send.textContent = lb('issueSend', 'Send');
      });
    });

    renderIdle();
    // A PREVIEW SHOWS EVERY WORD THIS PANEL CAN SAY, at once.
    //
    // Eleven of its nineteen strings cannot be seen in any one state: the four
    // red messages share a single line and replace each other, Sending and Sent
    // overwrite the Send button for a second, and the four crop tools appear
    // only once an image is in the panel and take the capture button's place.
    // A preview of one state is a screen where eleven wordings cannot be
    // judged - and judging a wording against a rendering is the whole reason
    // this screen exists.
    //
    // So it lays them all out, in their own place and their own style. The
    // layout is not a state the panel ever reaches, deliberately: this is the
    // same call as the sign-in page, which previews WITH its refusal showing
    // because a page that never fails teaches nothing about the one line on it
    // that is not the primary colour.
    if (pinned) {
      tools.innerHTML = (canCapture
        ? btn('ip-screen', lb('issueCaptureScreen', 'Capture the screen')) +
          '<p class="ip-note ip-cap-hint">' +
          esc(lb('issueCaptureHint', 'The capture stays in this panel until you send it; you can crop it to the relevant area first.')) +
          '</p>'
        : '') +
        btn('ip-crop', lb('issueCrop', 'Crop')) +
        btn('ip-reset', lb('issueReset', 'Reset')) +
        btn('ip-retake', lb('issueRecapture', 'Retake')) +
        btn('ip-remove', lb('issueRemove', 'Remove')) +
        btn('ip-apply', lb('issueApply', 'Apply'));
      q('.ip-actions').innerHTML =
        btn('ip-send', lb('issueSend', 'Send')) +
        btn('ip-send', lb('issueSending', 'Sending...')) +
        btn('ip-send', lb('issueSent', 'Sent'));
      msgEl.hidden = false;
      msgEl.innerHTML = [
        lb('issueDescriptionRequired', 'A description is required.'),
        lb('issueTooLarge', 'The screenshot is too large to send. Crop it, or remove it.'),
        lb('issueCaptureFailed', 'Screen capture failed. Try again, or send the report without it.'),
        lb('issueFailed', 'Sending failed. Please try again.')
      ].map(esc).join('<br>');
      return;
    }
    desc.focus();
  }

  customElements.define('meerkat-user-button', MeerkatUserButton);
})();
`

// classToken keeps role names usable as CSS classes/attribute values - a role
// with spaces or punctuation is silently left out of the page.
var classToken = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// servedNames is what the developer tunnel holds right now, in the shape a
// page needs. Filled BEFORE the session is resolved, and deliberately: an
// application may be public, and a visitor with no account is looking at the
// same overridden service as everybody else.
//
// Empty in the community image, always: nothing there writes to the registry,
// so every screen built on this shows nothing without a guard to get wrong.
func (h *Handler) servedNames() []servedName {
	if h.served == nil {
		return nil
	}
	live := h.served.List()
	if len(live) == 0 {
		return nil
	}
	out := make([]servedName, 0, len(live))
	for _, s := range live {
		out = append(out, servedName{Name: s.Name, Who: s.Who})
	}
	return out
}
