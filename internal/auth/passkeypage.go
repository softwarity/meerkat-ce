package auth

import (
	"encoding/base64"
	"net/http"
)

var profilePasskeysPage = flowPage("profile-passkeys", profilePasskeysBody)

type profilePasskeysData struct {
	flowChrome
	Passkeys []passkeyView
	// UserHandle and CredentialIDs (base64url) are what the page hands the
	// browser so it forgets the passkeys of this account that are no longer
	// here (WebAuthn signalAllAcceptedCredentials).
	// Signal is false when the list could not be read: an empty list would
	// make the browser forget every passkey of the account.
	Signal        bool
	UserHandle    string
	CredentialIDs []string
	// Confirm is the passkey whose removal is being asked: the cross only
	// opens the question in its own row, the removal is the button there. A
	// passkey removed by a stray click is a device that no longer signs in.
	Confirm string
	// Error is a refusal the registration gave, written by the page's script
	// when it happens; set here only by the preview, so it has a screen.
	Error string
}

// The passkeys, on their own page. They were a section of Security, under the
// links, where a list that grows with every browser someone signs in from read
// as an afterthought - and the button to add one sat below the fold.
const profilePasskeysBody = `    <style>
      .pk-name { flex: 1; font-size: .88rem; text-align: start; }
      .pk-date { font-family: var(--mk-mono); font-size: .68rem; color: var(--mk-on-surface-variant); }
      .pk-this {
        font-family: var(--mk-mono); font-size: .58rem; letter-spacing: .12em;
        text-transform: uppercase; color: var(--mk-on-tertiary-container);
        padding: 2px 8px; border-radius: 999px;
        background: var(--mk-tertiary-container);
      }
      /* small round button, same family as the scheme switch pills */
      .pk-x {
        margin: 0; padding: 0; width: 28px; height: 28px;
        border: 1px solid transparent; border-radius: 50%;
        background: none; box-shadow: none; color: var(--mk-on-surface-variant);
        cursor: pointer; display: grid; place-items: center;
      }
      .pk-x svg { display: block; }
      .pk-x:hover {
        color: var(--mk-error); border-color: var(--mk-outline);
        background: var(--mk-surface-container); filter: none; box-shadow: none;
      }
      .pk-x:active { transform: none; }
      .hint-line { margin: 0; font-size: .74rem; color: var(--mk-on-surface-variant); }
      a.pk-x { text-decoration: none; }
      /* Inside the card's rows, which run out to its edges: set back in by
         the card's own padding, and specific enough to win over the rule
         that strips a form inside a card. */
      .panel .rows form.pk-ask {
        display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px;
        margin: 0 24px 10px; padding: 10px 12px; width: auto; border-radius: 10px;
        background: color-mix(in srgb, var(--mk-error) 8%, transparent);
        border: 1px solid color-mix(in srgb, var(--mk-error) 35%, transparent);
      }
      .pk-ask .hint-line { flex: 1 1 100%; font-size: .82rem; color: var(--mk-on-surface); }
      .pk-yes {
        margin: 0; width: auto; padding: 6px 14px;
        background: var(--mk-error); color: var(--mk-on-error);
        border: 0; border-radius: 999px; box-shadow: none; font-size: .82rem;
      }
      .pk-no { font-size: .82rem; color: var(--mk-primary); }
      /* One action under the list, at its own width: the card is wide. */
      .panel > .pk-add { justify-self: start; width: auto; padding-inline: 22px; }
    </style>
    <div class="panel">
      <h2>{{.T.passkeys}}</h2>
      <div class="rows">
      {{range .Passkeys}}
      <div class="row">
        <span class="pk-name">{{.Label}}</span>
        {{if .Current}}<span class="pk-this">{{$.T.thisBrowser}}</span>{{end}}
        <span class="pk-date">{{.Created.HTML}}</span>
        {{if ne .ID $.Confirm}}<a class="pk-x" href="/profile/passkeys?remove={{.ID}}" title="{{$.T.passkeyRemove}}" aria-label="{{$.T.passkeyRemove}}"><svg viewBox="0 -960 960 960" width="15" height="15" fill="currentColor" aria-hidden="true"><path d="m256-200-56-56 224-224-224-224 56-56 224 224 224-224 56 56-224 224 224 224-56 56-224-224-224 224Z"/></svg></a>{{end}}
      </div>
      {{if eq .ID $.Confirm}}<form class="pk-ask" method="post" action="/profile/passkeys/delete">
        <input type="hidden" name="id" value="{{.ID}}">
        <p class="hint-line">{{$.T.passkeyRemoveAsk}}</p>
        <button class="pk-yes" type="submit" autofocus>{{$.T.passkeyRemove}}</button>
        <a class="pk-no" href="/profile/passkeys">{{$.T.cancel}}</a>
      </form>{{end}}
      {{end}}
      </div>
      <button type="button" class="choice pk-add" id="pk-add">{{.T.addPasskey}}</button>
      <p class="hint-line" id="pk-msg"{{if not .Error}} hidden{{end}}>{{.Error}}</p>
    </div>
    <script>
    (() => {
      const b64d = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
      const b64e = (b) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/[+]/g, '-').replace(/[/]/g, '_').replace(/=+$/, '');
      const btn = document.getElementById('pk-add');
      const msg = document.getElementById('pk-msg');
      // The passkeys this account holds here, told to the browser: one
      // removed from this list is forgotten by the device too, instead of
      // being offered at the next sign-in and refused.
      if ({{.Signal}} && window.PublicKeyCredential && PublicKeyCredential.signalAllAcceptedCredentials) {
        PublicKeyCredential.signalAllAcceptedCredentials({
          rpId: location.hostname, userId: {{.UserHandle}}, allAcceptedCredentialIds: {{.CredentialIDs}},
        }).catch(() => {});
      }
      if (!btn) return;
      if (!window.PublicKeyCredential) { btn.disabled = true; return; }
      btn.addEventListener('click', async () => {
        msg.hidden = true;
        try {
          const start = await fetch('/profile/passkeys/register/start', { method: 'POST' }).then((r) => r.json());
          const pk = start.options.publicKey;
          pk.challenge = b64d(pk.challenge);
          pk.user.id = b64d(pk.user.id);
          (pk.excludeCredentials || []).forEach((c) => { c.id = b64d(c.id); });
          const cred = await navigator.credentials.create({ publicKey: pk });
          const body = {
            id: cred.id, rawId: b64e(cred.rawId), type: cred.type,
            response: {
              attestationObject: b64e(cred.response.attestationObject),
              clientDataJSON: b64e(cred.response.clientDataJSON),
            },
          };
          const fin = await fetch('/profile/passkeys/register/finish?challenge=' + start.challenge, {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
          });
          if (!fin.ok) throw new Error(await fin.text());
          location.reload();
        } catch (e) {
          msg.textContent = String((e && e.message) || e);
          msg.hidden = false;
        }
      });
    })();
    </script>
    <p class="back"><a href="/profile/security">{{.T.back}}</a></p>
`

// showPasskeys renders the passkey page, reached from Security. Closed when
// the gateway-wide policy is off, exactly as the ceremonies are.
func (h *Handler) showPasskeys(w http.ResponseWriter, r *http.Request) {
	sess, err := h.browserSession(r)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return
	}
	if !h.passkeysOffered(r.Context()) {
		http.NotFound(w, r)
		return
	}
	data := profilePasskeysData{flowChrome: listChrome(h.flowData(r, "titlePasskeys")), Confirm: r.URL.Query().Get("remove")}
	current := ""
	if c, err := r.Cookie(passkeyCookie); err == nil {
		current = c.Value
	}
	if keys, err := h.st.ListPasskeys(r.Context(), sess.UserID); err == nil {
		loc := h.readerZone(r.Context(), sess.UserID)
		for _, k := range keys {
			data.Passkeys = append(data.Passkeys, passkeyView{
				ID: k.ID, Label: k.Label,
				Created: dayOf(k.CreatedAt, loc),
				Current: k.ID == current,
			})
		}
	}
	data.UserHandle = base64.RawURLEncoding.EncodeToString([]byte(sess.UserID))
	data.CredentialIDs = []string{}
	if creds, err := h.passkeyCredentials(r, sess.UserID); err == nil {
		data.Signal = true
		for _, c := range creds {
			data.CredentialIDs = append(data.CredentialIDs, base64.RawURLEncoding.EncodeToString(c.ID))
		}
	}
	writeFlow(w, profilePasskeysPage, data, http.StatusOK)
}
