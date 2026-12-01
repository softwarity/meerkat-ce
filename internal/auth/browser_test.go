package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// addBearer records an API token for userID and returns the raw value a
// program would send.
func addBearer(t *testing.T, st *store.Store, userID, plane, scope string) string {
	t.Helper()
	raw := "mk_" + strings.Repeat(plane[:1], 40)
	sum := sha256.Sum256([]byte(raw))
	if err := st.AddAPIToken(context.Background(), store.NewToken{
		ID: "tk-" + plane, UserID: userID, Name: "ci", TokenHash: hex.EncodeToString(sum[:]),
		Prefix: raw[:8], Plane: plane, Scope: scope,
	}); err != nil {
		t.Fatal(err)
	}
	return raw
}

// An API token is a program: none of the pages that act for the person at a
// browser may take it for a session. A data token used to mint never-expiring
// tokens through /profile/tokens and start a passkey registration.
func TestAPITokenIsNotABrowserSessionOnTheDataPlane(t *testing.T) {
	mux, _, st := setupAll(t)
	raw := addBearer(t, st, "u1", store.PlaneData, "readonly")

	for _, c := range []struct{ method, path, body string }{
		{"GET", "/profile/tokens", ""},
		{"POST", "/profile/tokens", "action=create&name=x"},
		{"POST", "/profile/passkeys/register/start", ""},
		{"GET", "/profile", ""},
		{"GET", "/profile/mfa", ""},
		{"POST", "/profile/mfa", "step=start"},
		{"GET", "/profile/sessions", ""},
		{"POST", "/profile/sessions", "action=others"},
		{"POST", "/profile/timezone", "timezone=UTC"},
		{"POST", "/profile/password", "current=s3cret&password=n3w-passw0rd!&confirm=n3w-passw0rd!"},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer "+raw)
		if c.body != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		loc := rec.Header().Get("Location")
		refused := rec.Code == http.StatusUnauthorized ||
			(rec.Code == http.StatusSeeOther && strings.HasPrefix(loc, "/login"))
		if !refused {
			t.Errorf("%s %s with an API token: code=%d loc=%q, want a refusal", c.method, c.path, rec.Code, loc)
		}
	}
	toks, err := st.ListAPITokens(context.Background(), "u1", store.PlaneData)
	if err != nil || len(toks) != 1 {
		t.Fatalf("tokens after the attempts: %d %v, want only the one we made", len(toks), err)
	}
}

// A read-only control-plane token approving an agent's request for a FULL
// token was a way up to every power of the root account.
func TestAPITokenCannotApproveAnAgent(t *testing.T) {
	srv, st, _ := setupAgentFlow(t)
	raw := addBearer(t, st, "root", store.PlaneAdmin, "readonly")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	if err := st.SaveOAuthClient(context.Background(), store.OAuthClient{ID: "c1", Name: "An agent", RedirectURIs: []string{"http://127.0.0.1:1/cb"}}); err != nil {
		t.Fatal(err)
	}
	ask := "response_type=code&client_id=c1&code_challenge=x&code_challenge_method=S256"
	form := url.Values{"request": {ask}, "approve": {"yes"}, "scope": {store.ScopeFull}}
	req, _ := http.NewRequest("POST", srv.URL+"/oauth/authorize", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+raw)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(res.Header.Get("Location"), "/login") {
		t.Fatalf("code=%d loc=%q, want the sign-in page", res.StatusCode, res.Header.Get("Location"))
	}
	toks, _ := st.ListAPITokens(context.Background(), "root", store.PlaneAdmin)
	if len(toks) != 1 {
		t.Fatalf("%d control-plane tokens, want only the read-only one", len(toks))
	}
}

// A session still owing its second factor is not signed in: the three profile
// writes that forgot to ask let a stolen password close the owner's other
// sessions and rewrite their preferences before any factor was shown.
func TestProfileWritesRefuseASessionOwingAStep(t *testing.T) {
	mux, sm, st := setupAll(t)
	ctx := context.Background()
	rec := httptest.NewRecorder()
	if _, err := sm.IssueWith(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1", "", "", 0, stepTOTP, "", "password"); err != nil {
		t.Fatal(err)
	}
	cookie := rec.Result().Cookies()[0]
	for _, c := range []struct{ path, body string }{
		{"/profile/sessions", "action=others"},
		{"/profile/timezone", "timezone=Asia/Tokyo"},
		{"/profile/currency", "currency=JPY"},
		{"/plugged", "next=/"},
	} {
		req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(cookie)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Code != http.StatusSeeOther || out.Header().Get("Location") != "/"+stepTOTP {
			t.Errorf("POST %s with a step owed: code=%d loc=%q, want the step", c.path, out.Code, out.Header().Get("Location"))
		}
	}
	if u, _ := st.GetUserByID(ctx, "u1"); u.Timezone != "" || u.Currency != "" {
		t.Fatalf("a session owing a step wrote the profile: tz=%q currency=%q", u.Timezone, u.Currency)
	}
}
