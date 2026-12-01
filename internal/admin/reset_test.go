package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// Only root hands out a temporary password. An app admin's reset, and a
// tenant administrator's, IS the mailed link: no password is chosen nor
// returned, the current one keeps working, and without a relay the reset is
// refused with the reason rather than falling back to a password.
func TestOnlyRootResetsToATemporaryPassword(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var sent []mail.Message
	f.api.Mailer = func(_ context.Context, m mail.Message) error {
		sent = append(sent, m)
		return nil
	}
	for _, u := range []store.User{
		{ID: "apa", Username: "apa", PasswordHash: "x", AppAdmin: true, Enabled: true},
		{ID: "carol", Username: "carol", PasswordHash: "x", Email: "carol@example.com", Enabled: true},
		{ID: "dan", Username: "dan", PasswordHash: "x", Enabled: true},
	} {
		if err := f.api.st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.st.SaveTenant(ctx, store.Tenant{ID: "t1", Name: "acme", Enabled: true, OwnerID: "bob",
		BusinessAccess: store.BusinessAccess{Inherited: true}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"carol", "dan"} {
		if err := f.api.st.SaveMembership(ctx, store.Membership{UserID: id, TenantID: "t1", Type: store.MemberUser, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	appC := issue(t, f.api.sm, "apa")
	bobC := issue(t, f.api.sm, "bob")
	calls := []struct {
		path string
		c    *http.Cookie
	}{
		{"/api/users/carol/reset-password", appC},
		{"/api/users/carol/reset-password?send=show", appC},
		{"/api/tenants/t1/members/carol/reset-password", bobC},
	}

	// No relay: refused, and nothing changed.
	for _, c := range calls {
		code, out := f.call(t, "POST", c.path, "", c.c)
		if code != http.StatusUnprocessableEntity || !strings.Contains(out, "mail relay") || !strings.Contains(out, "only root") {
			t.Errorf("no relay, %s: %d %s", c.path, code, out)
		}
	}
	if got, _ := f.api.st.GetUserByID(ctx, "carol"); got.PasswordHash != "x" || got.MustChangePassword {
		t.Fatal("a refused reset changed the password")
	}

	if err := f.api.st.SetSetting(ctx, store.SettingSMTP, mail.Config{From: "gw@example.com", Host: "smtp.example.com", Port: 25}); err != nil {
		t.Fatal(err)
	}
	if code, out := f.call(t, "PUT", "/api/settings/tls/doors/app", `{"proxied":true,"names":["shop.example.org"],"proxyAddresses":["203.0.113.10"]}`, f.rootC); code != http.StatusOK {
		t.Fatalf("door: %d %s", code, out)
	}
	for _, c := range calls {
		before := len(sent)
		code, out := f.call(t, "POST", c.path, "", c.c)
		if code != http.StatusOK || strings.Contains(out, `"password"`) || !strings.Contains(out, `"sent":true`) {
			t.Errorf("%s: %d %s, want a mailed link and no password", c.path, code, out)
		}
		if len(sent) != before+1 || sent[len(sent)-1].To[0] != "carol@example.com" {
			t.Errorf("%s: no reset link mailed to the member", c.path)
		}
	}
	if got, _ := f.api.st.GetUserByID(ctx, "carol"); got.PasswordHash != "x" || got.MustChangePassword {
		t.Fatal("a mailed reset changed the password")
	}
	// No address: nothing can reach the person.
	if code, out := f.call(t, "POST", "/api/tenants/t1/members/dan/reset-password", "", bobC); code != http.StatusUnprocessableEntity || !strings.Contains(out, "no e-mail address") {
		t.Fatalf("no address: %d %s", code, out)
	}

	// Root still chooses, and still gets the temporary password.
	code, out := f.call(t, "POST", "/api/users/dan/reset-password", "", f.rootC)
	if code != http.StatusOK || !strings.Contains(out, `"password"`) {
		t.Fatalf("root's reset: %d %s", code, out)
	}

	// The agent's save_user follows the same rule: an app admin's token asking
	// for a temporary password on an existing account mails the link instead.
	appCtx := context.WithValue(ctx, mcpActorKey{}, store.User{ID: "apa", Username: "apa", AppAdmin: true, Enabled: true})
	before := len(sent)
	res, err := f.api.toolSaveUser(appCtx, json.RawMessage(`{"username":"carol","password":"temporary"}`))
	if err != nil {
		t.Fatalf("save_user as an app admin: %v", err)
	}
	m := res.(map[string]any)
	if _, shown := m["password"]; shown || m["mailed"] != true || len(sent) != before+1 {
		t.Fatalf("save_user as an app admin returned a password or mailed nothing: %+v", m)
	}
	if _, err := f.api.toolSaveUser(appCtx, json.RawMessage(`{"username":"dan","fullname":"Dan","password":"temporary"}`)); err == nil ||
		!strings.Contains(err.Error(), "no e-mail address") {
		t.Fatalf("save_user without an address: %v", err)
	}
	if got, _ := f.api.st.GetUserByID(ctx, "dan"); got.Fullname == "Dan" {
		t.Fatal("the refused save_user saved the account all the same")
	}
	if got, _ := f.api.st.GetUserByID(ctx, "carol"); got.PasswordHash != "x" {
		t.Fatal("save_user as an app admin changed the password")
	}
}
