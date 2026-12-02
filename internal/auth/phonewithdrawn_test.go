package auth

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/mfa"
	"github.com/softwarity/meerkat/internal/store"
)

// approvalDevice pairs a phone that approves the account's sign-ins.
func approvalDevice(t *testing.T, st *store.Store, userID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().Unix()
	p := store.MobilePairing{ID: "mp_" + userID, UserID: userID, TenantID: store.DefaultTenantID, Platform: "ios",
		Format: "phone", Name: "iPhone", PublicKey: "pk", CodeHash: "c", CreatedAt: now, ExpiresAt: now + 300}
	if err := st.CreateMobilePairing(ctx, p, bytes.Repeat([]byte{7}, 32)); err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmMobilePairing(ctx, p.ID, "", now); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMobileApprovalKey(ctx, p.ID, "approval-key"); err != nil {
		t.Fatal(err)
	}
}

// An account whose only second factor was the phone, once the approval is
// off (here: no approver at all), is sent to set up an authenticator app at
// its next sign-in, though two-factor is not required. Another factor left
// is asked as before; no phone ever paired changes nothing.
func TestAWithdrawnPhoneSendsToTheAuthenticatorApp(t *testing.T) {
	mux, _, st := mfaSetup(t)
	signIn := func() string {
		rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("sign-in: %d", rec.Code)
		}
		return rec.Header().Get("Location")
	}
	if loc := signIn(); loc == "/"+stepTOTPEnroll {
		t.Fatal("an account that never paired a phone is sent to enrol")
	}
	approvalDevice(t, st, "u1")
	if loc := signIn(); loc != "/"+stepTOTPEnroll {
		t.Fatalf("the phone withdrawn: went to %q, want the enrolment", loc)
	}
	enrol(t, st)
	if loc := signIn(); loc != "/"+stepTOTP {
		t.Fatalf("with an authenticator app: went to %q, want its challenge", loc)
	}
}

// Turning the approval off mails the accounts it was the only factor of,
// once, in their language, wearing the theme; turning it on, or a change
// that leaves it as it was, mails nobody.
func TestTurningPhoneApprovalOffTellsWhoReliedOnIt(t *testing.T) {
	_, _, st := mfaSetup(t)
	ctx := context.Background()
	if err := st.SetSetting(ctx, store.SettingSMTP, mail.Config{Host: "smtp.example.com", Port: 587, From: "gw@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []store.User{
		{ID: "only", Username: "only", Email: "only@example.com", Locale: "fr", Enabled: true},
		{ID: "both", Username: "both", Email: "both@example.com", Enabled: true},
		{ID: "none", Username: "none", Enabled: true},
	} {
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
		approvalDevice(t, st, u.ID)
	}
	secret, _ := mfa.NewSecret()
	if err := st.EnableUserTOTP(ctx, "both", secret, nil); err != nil {
		t.Fatal(err)
	}
	set := func(on, phone bool) {
		t.Helper()
		if err := st.SetSetting(ctx, store.SettingMFAPhoneApproval, on); err != nil {
			t.Fatal(err)
		}
		if err := st.SetSetting(ctx, store.SettingMobile, store.MobileConfig{Phone: store.MobileFormat{Enabled: phone}}); err != nil {
			t.Fatal(err)
		}
	}
	sent := make(chan mail.Message, 8)
	send := func(_ context.Context, m mail.Message) error { sent <- m; return nil }
	change := func(on, phone bool) []mail.Message {
		t.Helper()
		done := PhoneApprovalWatch(ctx, st, send)
		set(on, phone)
		done()
		var got []mail.Message
		for {
			select {
			case m := <-sent:
				got = append(got, m)
			case <-time.After(300 * time.Millisecond):
				return got
			}
		}
	}
	set(false, true)
	if got := change(true, true); len(got) != 0 {
		t.Fatalf("turning it on mailed %d", len(got))
	}
	if got := change(true, true); len(got) != 0 {
		t.Fatalf("a change that leaves it on mailed %d", len(got))
	}
	got := change(false, true)
	if len(got) != 1 || strings.Join(got[0].To, ",") != "only@example.com" {
		t.Fatalf("turning it off: %+v", got)
	}
	if !strings.Contains(got[0].Subject, "téléphone") {
		t.Fatalf("the notice is not in the account's language: %q", got[0].Subject)
	}
	// The app's menus turned off (Enterprise) leave the approval alone: it
	// is the Security switch's, in every edition.
	set(true, true)
	if got := change(true, false); len(got) != 0 {
		t.Fatalf("the app turned off: %d mails, want none", len(got))
	}
	// No relay: nobody.
	set(true, true)
	if err := st.SetSetting(ctx, store.SettingSMTP, mail.Config{}); err != nil {
		t.Fatal(err)
	}
	if got := change(false, true); len(got) != 0 {
		t.Fatalf("without a relay: %d mails", len(got))
	}
}
