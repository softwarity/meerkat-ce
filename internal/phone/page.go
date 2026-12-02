package phone

import (
	"net/http"
	"net/url"

	"github.com/softwarity/meerkat/internal/auth"
)

// The profile's page for the phones that approve sign-ins: the store links,
// one QR renewed when it expires (a clock, not a poll), the code field shown
// when the live channel says the app scanned, and the account's phones. The
// QR is drawn once the person proved it is them: the code is confirmed with
// that same proof.

const (
	playStoreURL = "https://play.google.com/store/apps/details?id=com.softwarity.meerkat"
	appStoreURL  = "https://apps.apple.com/app/id6840343232"
)

type profileData struct {
	auth.FlowChrome
	AppStore  string
	PlayStore string
	Base      string
	Proved    bool
	Possible  bool
	StepUp    string
}

var profileTemplate = auth.FlowPage("profile-phone", profileBody)

func (c *Core) profilePage(w http.ResponseWriter, r *http.Request) {
	sess, err := c.sm.Resolve(r.Context(), r)
	if err != nil || sess.TokenID != "" {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.String()), http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	if c.pages == nil || !c.offered(r.Context()) {
		http.NotFound(w, r)
		return
	}
	data := profileData{FlowChrome: c.pages.FlowData(r, "phoneProfileTitle"), AppStore: appStoreURL,
		PlayStore: playStoreURL, Base: ProfilePage, StepUp: auth.StepUpPath(auth.StepUpFactor, ProfilePage)}
	// A first second factor asks nothing more than the session, as a first
	// authenticator does; a phone added to an account that has one asks for
	// it (proofNeeded).
	if c.proofNeeded(r) {
		data.Proved, data.Possible = c.pages.StepUpProved(r, auth.StepUpFactor)
	} else {
		data.Proved, data.Possible = true, true
	}
	auth.WriteFlow(w, profileTemplate, data, http.StatusOK)
}

const profileBody = `    <style>
      .ph-left { display: grid; gap: 24px; }
      .cols > .ph-scan { flex: 0 0 240px; margin-inline: auto; display: grid; justify-items: center; }
      .ph-step { margin: 0 0 8px; font-size: .9rem; font-weight: 500; }
      .ph-stores { display: flex; gap: 8px; flex-wrap: wrap; }
      .ph-store { padding: 8px 14px; border-radius: 999px; border: 1px solid var(--mk-outline);
        color: var(--mk-on-surface); text-decoration: none; font-size: .85rem; }
      .ph-qr { display: flex; justify-content: center; padding: 4px 0 8px; }
      .ph-qr img { width: 216px; height: 216px; image-rendering: pixelated; border-radius: 8px; background: #fff; }
      .ph-scan .hint-line { text-align: center; }
      .ph-warn { color: var(--mk-error); font-size: .8rem; margin: 0 0 8px; text-align: center; }
      .ph-center { text-align: center; }
      .ph-prove { display: block; text-align: center; padding: 11px 18px; margin: 6px 0 0; border-radius: 999px;
        background: var(--mk-primary); color: var(--mk-on-primary); text-decoration: none; font-weight: 500; }
      #ph-pair[hidden], #ph-provebox[hidden], #ph-codebox[hidden] { display: none; }
      .ph-code { display: grid; gap: 12px; justify-items: center; margin: 0; padding: 0; width: auto; background: none; border: 0; box-shadow: none; }
      .ph-code::before { display: none; }
      .ph-digits { display: flex; gap: 6px; direction: ltr; }
      .ph-digits input { width: 34px; height: 44px; padding: 0; margin: 0; text-align: center;
        font-family: var(--mk-mono); font-size: 1.3rem; font-weight: 600;
        border-radius: var(--mk-radius-small); caret-color: var(--mk-primary); }
      .ph-digits input:nth-child(3) { margin-inline-end: 8px; }
      .ph-code button { width: 100%; margin: 0; }
      .ph-msg { min-height: 1.2em; margin: 6px 0 0; font-size: .8rem; text-align: center; }
      .ph-msg.err { color: var(--mk-error); }
      .ph-list { display: grid; }
      .ph-row { display: flex; align-items: center; gap: 12px; padding: 9px 0; }
      .ph-row + .ph-row { border-top: 1px solid color-mix(in srgb, var(--mk-outline) 45%, transparent); }
      .ph-lines { flex: 1; min-width: 7.5rem; display: grid; gap: 3px; text-align: start; }
      .ph-name { font-size: .88rem; }
      .ph-meta { font-size: .7rem; color: var(--mk-on-surface-variant); }
      .ph-out { margin: 0; padding: 2px 0; border: 0; background: none; box-shadow: none; color: var(--mk-error); font-size: .78rem; cursor: pointer; }
      .ph-out:hover { filter: none; box-shadow: none; transform: none; text-decoration: underline; }
      .hint-line { margin: 0; padding: 4px 0 8px; font-size: .74rem; color: var(--mk-on-surface-variant); }
      .back { margin: 6px 0 0; text-align: center; font-size: .8rem; }
      .back a { color: var(--mk-primary); text-decoration: none; }
    </style>
    <div class="panel" id="ph" data-base="{{.Base}}" data-proved="{{if .Proved}}1{{end}}" data-wrong="{{.T.mobileWrongCode}}"
      data-cancelled="{{.T.mobileCancelled}}" data-added="{{.T.mobileAdded}}" data-remove="{{.T.mobileRemove}}"
      data-waiting="{{.T.mobileWaiting}}" data-kind-app="{{.T.phoneKindApp}}" data-kind-approval="{{.T.phoneKindApproval}}">
      <h2>{{.T.phoneProfileTitle}}</h2>
      <p class="hint-line">{{.T.phoneProfileIntro}}</p>
      <div class="cols">
        <div class="ph-left">
          <div>
            <p class="ph-step">{{.T.mobileStepInstall}}</p>
            <div class="ph-stores">
              <a class="ph-store" href="{{.AppStore}}" target="_blank" rel="noopener">App Store</a>
              <a class="ph-store" href="{{.PlayStore}}" target="_blank" rel="noopener">Google Play</a>
            </div>
          </div>
          <div>
            <p class="ph-step">{{.T.mobileDevices}}</p>
            <div class="ph-list" id="ph-list"></div>
            <p class="hint-line" id="ph-none" hidden>{{.T.phoneProfileNone}}</p>
            <p class="hint-line">{{.T.phoneRecovery}}</p>
          </div>
        </div>
        <div class="ph-scan">
          <p class="ph-step">{{.T.phoneProfileScan}}</p>
          {{if .Possible}}<div id="ph-provebox"{{if .Proved}} hidden{{end}}>
          <p class="hint-line ph-center">{{.T.mobileProveFirst}}</p>
          <a class="ph-prove" href="{{.StepUp}}">{{.T.stepUpLead}}</a>
          </div>{{else}}
          <p class="ph-warn">{{.T.mobileNoProof}}</p>
          {{end}}
          <div id="ph-pair"{{if not .Proved}} hidden{{end}}>
          <div class="ph-qr"><img id="ph-qr" alt="{{.T.phoneProfileScan}}"></div>
          <p class="hint-line">{{.T.mobileQRHint}}</p>
          <div id="ph-codebox" hidden>
            <p class="ph-step">{{.T.mobileStepCode}}</p>
            <p class="hint-line" id="ph-device"></p>
            <form class="ph-code" id="ph-code">
              {{/* Not a one-time-code field to a password manager: the code is
                   the phone's, no vault has it. */}}
              <div class="ph-digits" id="ph-digits" role="group" aria-label="{{.T.mobileStepCode}}">
                <input inputmode="numeric" pattern="[0-9]" maxlength="1" autocomplete="off" data-bwignore data-1p-ignore data-lpignore data-form-type="other">
                <input inputmode="numeric" pattern="[0-9]" maxlength="1" autocomplete="off" data-bwignore data-1p-ignore data-lpignore data-form-type="other">
                <input inputmode="numeric" pattern="[0-9]" maxlength="1" autocomplete="off" data-bwignore data-1p-ignore data-lpignore data-form-type="other">
                <input inputmode="numeric" pattern="[0-9]" maxlength="1" autocomplete="off" data-bwignore data-1p-ignore data-lpignore data-form-type="other">
                <input inputmode="numeric" pattern="[0-9]" maxlength="1" autocomplete="off" data-bwignore data-1p-ignore data-lpignore data-form-type="other">
                <input inputmode="numeric" pattern="[0-9]" maxlength="1" autocomplete="off" data-bwignore data-1p-ignore data-lpignore data-form-type="other">
              </div>
              <button type="submit">{{.T.mobileConfirm}}</button>
            </form>
          </div>
          </div>
          <p class="ph-msg" id="ph-msg" role="status"></p>
        </div>
      </div>
    </div>
    <p class="back"><a href="/profile/security">{{.T.back}}</a></p>
    <script>
    (function () {
      var root = document.getElementById('ph');
      var L = root.dataset;
      var img = document.getElementById('ph-qr');
      var box = document.getElementById('ph-codebox');
      var form = document.getElementById('ph-code');
      var digits = Array.prototype.slice.call(document.querySelectorAll('#ph-digits input'));
      function code() { return digits.map(function (d) { return d.value; }).join(''); }
      function clear() { digits.forEach(function (d) { d.value = ''; }); }
      function first() { digits[0].focus(); }
      function fill(from, text) {
        var only = (text || '').replace(/[^0-9]/g, '');
        var i = from;
        for (var k = 0; k < only.length && i < digits.length; k++, i++) digits[i].value = only[k];
        if (i < digits.length) digits[i].focus(); else digits[digits.length - 1].blur();
        if (code().length === digits.length) form.requestSubmit();
      }
      digits.forEach(function (d, i) {
        d.addEventListener('input', function () { var v = d.value; d.value = ''; fill(i, v); });
        d.addEventListener('paste', function (e) { e.preventDefault(); fill(i, (e.clipboardData || window.clipboardData).getData('text')); });
        d.addEventListener('keydown', function (e) {
          if (e.key === 'Backspace' && !d.value && i > 0) { digits[i - 1].value = ''; digits[i - 1].focus(); e.preventDefault(); }
          else if (e.key === 'ArrowLeft' && i > 0) { digits[i - 1].focus(); e.preventDefault(); }
          else if (e.key === 'ArrowRight' && i < digits.length - 1) { digits[i + 1].focus(); e.preventDefault(); }
        });
        d.addEventListener('focus', function () { d.select(); });
      });
      var msg = document.getElementById('ph-msg');
      var device = document.getElementById('ph-device');
      var list = document.getElementById('ph-list');
      var none = document.getElementById('ph-none');
      var pending = '';
      var renew = null;
      function call(method, path, body) {
        var o = { method: method, credentials: 'same-origin', headers: {} };
        if (body) { o.headers['Content-Type'] = 'application/json'; o.body = JSON.stringify(body); }
        return fetch(L.base + path, o);
      }
      function say(text, err) { msg.textContent = text || ''; msg.className = 'ph-msg' + (err ? ' err' : ''); }
      // A clock, not a poll: the code is drawn again when it expires.
      function qr() {
        call('POST', '/qr').then(function (r) { return r.ok ? r.json() : null; }).then(function (t) {
          if (!t) return;
          img.src = t.qr;
          clearTimeout(renew);
          renew = setTimeout(qr, Math.max(10, t.expiresIn - 5) * 1000);
        });
      }
      function devices() {
        call('GET', '/devices').then(function (r) { return r.ok ? r.json() : { devices: [] }; }).then(function (d) {
          list.textContent = '';
          var rows = (d.devices || []).filter(function (p) { return p.state === 'active'; });
          none.hidden = rows.length > 0;
          rows.forEach(function (p) {
            var row = document.createElement('div'); row.className = 'ph-row';
            var lines = document.createElement('div'); lines.className = 'ph-lines';
            var name = document.createElement('span'); name.className = 'ph-name'; name.textContent = p.name || p.model || p.platform;
            var meta = document.createElement('span'); meta.className = 'ph-meta';
            meta.textContent = (p.kind === 'approval' ? L.kindApproval : L.kindApp) + ' - ' +
              new Date(p.createdAt).toLocaleDateString(document.documentElement.lang || undefined);
            lines.appendChild(name); lines.appendChild(meta);
            row.appendChild(lines);
            var out = document.createElement('button'); out.type = 'button'; out.className = 'ph-out'; out.textContent = L.remove;
            out.onclick = function () { call('DELETE', '/devices/' + encodeURIComponent(p.id)).then(devices); };
            row.appendChild(out);
            list.appendChild(row);
          });
        });
      }
      form.onsubmit = function (e) {
        e.preventDefault();
        if (!pending) return;
        call('POST', '/devices/' + encodeURIComponent(pending) + '/confirm', { code: code() }).then(function (r) {
          if (r.status === 204) {
            box.hidden = true; pending = ''; clear(); say(L.added); devices(); clearTimeout(renew);
            document.getElementById('ph-pair').hidden = true;
            document.getElementById('ph-provebox').hidden = false;
            return;
          }
          if (r.status === 410) { box.hidden = true; pending = ''; clear(); say(L.cancelled, true); qr(); devices(); return; }
          if (r.status === 403) {
            r.json().then(function (j) { if (j && j.stepUp) location.href = j.stepUp; else say(j && j.error, true); });
            return;
          }
          say(L.wrong, true); clear(); first();
        });
      };
      function live() {
        var s;
        try { s = new WebSocket((location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/meerkat/events'); } catch (e) { return; }
        s.onmessage = function (e) {
          var m; try { m = JSON.parse(e.data); } catch (x) { return; }
          if (!m || m.type !== 'mobile-pairing' || !m.data) return;
          var d = m.data;
          if (d.state === 'scanned') {
            // The phone that scanned, named before its code is typed: a QR
            // photographed and scanned by someone else shows here.
            pending = d.id; say('');
            device.textContent = (d.name || '') + (d.model ? ' (' + d.model + ')' : '');
            box.hidden = false; clear(); first();
          } else if (d.id === pending && d.state !== 'added') {
            box.hidden = true; pending = '';
          }
          devices();
        };
        s.onclose = function () { setTimeout(live, 3000); };
      }
      if (L.proved === '1') qr();
      devices(); live();
    })();
    </script>
`
