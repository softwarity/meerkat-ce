package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// Saving the settings with phone approval turned off tells, by mail, the
// accounts whose only second factor it was.
func TestSavingPhoneApprovalOffMailsWhoReliedOnIt(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	st := f.api.st
	for _, s := range []struct {
		key string
		v   any
	}{
		{store.SettingSMTP, mail.Config{Host: "smtp.example.com", Port: 587, From: "gw@example.com"}},
		{store.SettingMFAPhoneApproval, true},
		{store.SettingMobile, store.MobileConfig{Phone: store.MobileFormat{Enabled: true}}},
	} {
		if err := st.SetSetting(ctx, s.key, s.v); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateUser(ctx, store.User{ID: "carol", Username: "carol", Email: "carol@example.com", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	p := store.MobilePairing{ID: "mp_carol", UserID: "carol", TenantID: store.DefaultTenantID, Platform: "ios",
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
	sent := make(chan mail.Message, 4)
	f.api.Mailer = func(_ context.Context, m mail.Message) error { sent <- m; return nil }

	_, body := f.call(t, "GET", "/api/settings", "", f.rootC)
	var s map[string]any
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	s["mfaPhoneApproval"] = false
	out, _ := json.Marshal(s)
	if code, res := f.call(t, "PUT", "/api/settings", string(out), f.rootC); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, res)
	}
	select {
	case m := <-sent:
		if strings.Join(m.To, ",") != "carol@example.com" {
			t.Fatalf("mailed %v", m.To)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nobody was told the phone approval was turned off")
	}
}
