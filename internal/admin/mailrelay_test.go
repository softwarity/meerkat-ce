package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/vault"
)

// TestMailRelayTestDoesNotSave is the point of splitting Test from Save: the
// test tries the relay ON SCREEN, so an admin can check a host before
// committing to it - and a failed attempt leaves the stored relay untouched.
// The sender ADDRESS is part of that relay (a provider only accepts the account
// it authenticated), so it is tried from the payload too; only the display NAME
// comes from the application.
func TestMailRelayTestDoesNotSave(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	if err := f.api.st.SetSetting(ctx, store.SettingSMTP, mail.Config{
		From: "saved@example.com", FromName: "Acme", Host: "saved.example.com", Port: 25,
	}); err != nil {
		t.Fatal(err)
	}

	var used mail.Config
	f.api.MailerWith = func(_ context.Context, cfg mail.Config, _ mail.Message) error {
		used = cfg
		return nil
	}

	body := `{"host":"tried.example.com","port":2525,"security":"tls","username":"u",` +
		`"password":"","from":"tried@example.com","to":"probe@example.com"}`
	if code, out := f.call(t, "POST", "/api/settings/mail-relay/test", body, f.rootC); code != http.StatusOK {
		t.Fatalf("test: %d %s", code, out)
	}
	// It tried the PAYLOAD's relay, address included.
	if used.Host != "tried.example.com" || used.Port != 2525 || used.Security != "tls" {
		t.Fatalf("the test did not use the payload relay: %+v", used)
	}
	if used.From != "tried@example.com" {
		t.Fatalf("the test must try the address on screen, got %+v", used)
	}
	// The display name is the application's NAME, from Branding - not a second
	// name typed next to the relay. A test send wears the same identity as a
	// real one, or it is not a test of anything.
	var brand store.Branding
	if err := f.api.st.GetSetting(ctx, store.SettingBranding, &brand); err != nil {
		t.Fatal(err)
	}
	if want := `"` + brand.AppName + `" <tried@example.com>`; used.Sender() != want {
		t.Fatalf("sender header: %q, want %q", used.Sender(), want)
	}
	// And it saved NOTHING.
	if stored := f.api.st.GetSMTP(ctx); stored.Host != "saved.example.com" || stored.From != "saved@example.com" {
		t.Fatalf("testing must not persist the relay, got %+v", stored)
	}

	// Only an infra admin may fire it.
	if code, _ := f.call(t, "POST", "/api/settings/mail-relay/test", body, f.plainC); code != http.StatusForbidden {
		t.Fatalf("relay test authz: %d, want 403", code)
	}

	// Saving persists the address with the transport, and keeps the app's name.
	save := `{"host":"kept.example.com","port":465,"security":"tls","username":"u",` +
		`"password":"p","from":"kept@example.com"}`
	if code, out := f.call(t, "PUT", "/api/settings/mail-relay", save, f.rootC); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, out)
	}
	stored := f.api.st.GetSMTP(ctx)
	if stored.Host != "kept.example.com" || stored.From != "kept@example.com" {
		t.Fatalf("save lost the address: %+v", stored)
	}
	// The display name still comes from Branding, whatever the relay screen
	// did: it is the application's name, not a field of the transport.
	if stored.FromName != brand.AppName {
		t.Fatalf("display name = %q, want the application's %q", stored.FromName, brand.AppName)
	}
	// The relay view never returns the password.
	if _, out := f.call(t, "GET", "/api/settings/mail-relay", "", f.rootC); strings.Contains(out, `"p"`) {
		t.Fatalf("the relay view leaked the password: %s", out)
	}
}

// TestMailRelayAddressDefaultsToTheAccount: most providers refuse a sender that
// is not the authenticated account, so leaving the address empty means "send as
// the account" whenever the account is itself an address - no second field to
// keep in sync, and no silent failure at the provider.
func TestMailRelayAddressDefaultsToTheAccount(t *testing.T) {
	f := setup(t)
	var used mail.Config
	f.api.MailerWith = func(_ context.Context, cfg mail.Config, _ mail.Message) error {
		used = cfg
		return nil
	}
	body := `{"host":"smtp.example.com","port":587,"security":"starttls",` +
		`"username":"robot@example.com","password":"x","from":"","to":"probe@example.com"}`
	if code, out := f.call(t, "POST", "/api/settings/mail-relay/test", body, f.rootC); code != http.StatusOK {
		t.Fatalf("test: %d %s", code, out)
	}
	if used.Address() != "robot@example.com" {
		t.Fatalf("an empty address must fall back to the account, got %q", used.Address())
	}

	// A relay account that is NOT an address leaves nothing to send as: say so
	// rather than letting the provider reject the message later.
	nonAddr := `{"host":"smtp.example.com","port":587,"security":"starttls",` +
		`"username":"robot","password":"x","from":"","to":"probe@example.com"}`
	code, out := f.call(t, "POST", "/api/settings/mail-relay/test", nonAddr, f.rootC)
	if code != http.StatusUnprocessableEntity || !strings.Contains(out, "sender address") {
		t.Fatalf("missing sender: %d %s", code, out)
	}
}

// TestMailRelayTestResolvesVaultRefs: the form may hold "${smtp-password}"
// rather than the secret itself, so the test must resolve it before connecting
// - otherwise it would authenticate with the literal text and fail for the
// wrong reason. Every relay field, the sender address included, resolves in the
// INFRA scope: an app admin cannot decide what the relay authenticates with.
func TestMailRelayTestResolvesVaultRefs(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	// Same name in both planes: only the infra one must answer.
	for _, e := range []vault.Entry{
		{Name: "smtp-password", Kind: vault.KindSecret, Scope: vault.ScopeInfra, Value: "real-secret"},
		{Name: "smtp-password", Kind: vault.KindSecret, Scope: vault.ScopeApp, Value: "wrong-plane"},
		{Name: "smtp-host", Kind: vault.KindValue, Scope: vault.ScopeInfra, Value: "relay.example.com"},
		{Name: "smtp-from", Kind: vault.KindValue, Scope: vault.ScopeInfra, Value: "no-reply@example.com"},
	} {
		if err := f.api.st.SaveVaultEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	// The references resolve toward the SAVED relay only: what the vault
	// holds is not handed to a host nobody saved.
	if err := f.api.st.SetSetting(ctx, store.SettingSMTP, mail.Config{
		Host: "${smtp-host}", Port: 587, Security: "starttls", Username: "u",
		Password: "${smtp-password}", From: "${smtp-from}",
	}); err != nil {
		t.Fatal(err)
	}

	var used mail.Config
	f.api.MailerWith = func(_ context.Context, cfg mail.Config, _ mail.Message) error {
		used = cfg
		return nil
	}
	body := `{"host":"${smtp-host}","port":587,"security":"starttls","username":"u",` +
		`"password":"${smtp-password}","from":"${smtp-from}","to":"probe@example.com"}`
	if code, out := f.call(t, "POST", "/api/settings/mail-relay/test", body, f.rootC); code != http.StatusOK {
		t.Fatalf("test: %d %s", code, out)
	}
	if used.Password != "real-secret" {
		t.Fatalf("the password reference was not resolved in the infra scope: %q", used.Password)
	}
	if used.Host != "relay.example.com" {
		t.Fatalf("the host reference was not resolved: %q", used.Host)
	}
	if used.From != "no-reply@example.com" {
		t.Fatalf("the sender reference was not resolved: %q", used.From)
	}
}

// The daily notice rides with the relay (MODEL-02), and a save that does not
// carry it leaves it alone: a form saving a host must not silently stop a
// message it never displayed.
func TestSavingARelayDoesNotSilenceTheDigest(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	// It ships on, so a GET says so before anybody has saved anything.
	code, out := f.call(t, "GET", "/api/settings/mail-relay", "", f.rootC)
	if code != http.StatusOK {
		t.Fatalf("get: %d %s", code, out)
	}
	if !strings.Contains(out, `"enabled":true`) {
		t.Fatalf("the digest is not reported as on: %s", out)
	}
	// The hour is the GATEWAY's, so the page can say which clock it means.
	if !strings.Contains(out, `"serverZone"`) {
		t.Fatalf("the server's own time is missing: %s", out)
	}

	relay := `{"host":"smtp.example.com","port":587,"security":"tls","username":"u","password":"","from":"g@example.com"}`
	if code, out := f.call(t, "PUT", "/api/settings/mail-relay", relay, f.rootC); code != http.StatusOK {
		t.Fatalf("put: %d %s", code, out)
	}
	if got := f.api.st.GetExpiryDigest(ctx); !got.Enabled {
		t.Fatalf("saving a relay switched the digest off: %+v", got)
	}

	// Sent explicitly, it is stored - and refused when it names an hour that
	// is not one, with a sentence saying what is allowed.
	withDigest := `{"host":"smtp.example.com","port":587,"security":"tls","username":"u","password":"",` +
		`"from":"g@example.com","digest":{"enabled":true,"hour":6,"days":14}}`
	if code, out := f.call(t, "PUT", "/api/settings/mail-relay", withDigest, f.rootC); code != http.StatusOK {
		t.Fatalf("put digest: %d %s", code, out)
	}
	if got := f.api.st.GetExpiryDigest(ctx); got.Hour != 6 || got.Days != 14 {
		t.Fatalf("the digest was not stored: %+v", got)
	}
	bad := `{"host":"smtp.example.com","port":587,"security":"tls","username":"u","password":"",` +
		`"from":"g@example.com","digest":{"enabled":true,"hour":25,"days":7}}`
	code, out = f.call(t, "PUT", "/api/settings/mail-relay", bad, f.rootC)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("an impossible hour was accepted: %d %s", code, out)
	}
	if !strings.Contains(out, "0 to 23") {
		t.Errorf("the refusal does not name what is allowed: %s", out)
	}
}

// A test send can render any supported message TYPE in a chosen language, so an
// admin sees the real thing before an account triggers it. The message that
// leaves carries the type's subject and wears the branding.
func TestMailRelayTestRendersASample(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.api.st.SetSetting(ctx, store.SettingSMTP, mail.Config{
		From: "gw@example.com", Host: "smtp.example.com", Port: 587,
	}); err != nil {
		t.Fatal(err)
	}
	var brand store.Branding
	_ = f.api.st.GetSetting(ctx, store.SettingBranding, &brand)

	var got mail.Message
	f.api.MailerWith = func(_ context.Context, _ mail.Config, m mail.Message) error {
		got = m
		return nil
	}

	// A themed sample of the sign-in code, in English.
	body := `{"host":"smtp.example.com","port":587,"security":"tls","from":"gw@example.com",` +
		`"to":"probe@example.com","kind":"otp","locale":"en"}`
	if code, out := f.call(t, "POST", "/api/settings/mail-relay/test", body, f.rootC); code != http.StatusOK {
		t.Fatalf("sample test: %d %s", code, out)
	}
	if got.To[0] != "probe@example.com" {
		t.Fatalf("wrong recipient: %v", got.To)
	}
	if !strings.Contains(got.Subject, brand.AppName) || !strings.Contains(strings.ToLower(got.Subject), "sign-in code") {
		t.Fatalf("the sample is not the sign-in code: %q", got.Subject)
	}
	if !strings.Contains(got.HTML, "123456") {
		t.Fatalf("the sign-in sample carries no code:\n%s", got.HTML)
	}

	// An unknown kind is refused, not silently sent as something else.
	bad := `{"host":"smtp.example.com","port":587,"security":"tls","from":"gw@example.com","to":"x@example.com","kind":"nope"}`
	if code, _ := f.call(t, "POST", "/api/settings/mail-relay/test", bad, f.rootC); code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown kind: %d, want 422", code)
	}
}

// A relay switched to another way of signing in lets go of the old way's
// credentials: a blank secret means "keep the stored one", and kept, the
// password of a relay that no longer signs in would still count as a use of
// its vault entry.
func TestSwitchingTheRelaysModeDropsTheOtherModesCredentials(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	withPassword := `{"host":"smtp.example.com","port":587,"security":"starttls","auth":"password",` +
		`"username":"u@example.com","password":"${SMTP-PWD}","from":"g@example.com"}`
	if code, out := f.call(t, "PUT", "/api/settings/mail-relay", withPassword, f.rootC); code != http.StatusOK {
		t.Fatalf("put: %d %s", code, out)
	}
	if got := f.api.st.RawSMTP(ctx); got.Password != "${SMTP-PWD}" {
		t.Fatalf("the reference was not stored: %+v", got)
	}

	noLogin := `{"host":"smtp.example.com","port":587,"security":"starttls","auth":"none",` +
		`"username":"","password":"","from":"g@example.com"}`
	if code, out := f.call(t, "PUT", "/api/settings/mail-relay", noLogin, f.rootC); code != http.StatusOK {
		t.Fatalf("put without a login: %d %s", code, out)
	}
	got := f.api.st.RawSMTP(ctx)
	if got.Password != "" || got.Username != "" {
		t.Fatalf("a relay that does not sign in still carries an account: %+v", got)
	}
	if got.From != "g@example.com" || got.Host != "smtp.example.com" {
		t.Fatalf("the rest of the relay was lost: %+v", got)
	}
}
