package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// The gateway's own cookies are in the list that keeps them from upstreams.
func TestTheGatewaysCookiesAreKeptFromApplications(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://app.example/", nil)
	for _, name := range []string{bypassCookie, uiSimCookie(r, "route-1"),
		session.CookieName, session.AdminCookieName, session.UntilCookieName} {
		if !session.IsGatewayCookie(name) {
			t.Errorf("%s would reach the applications: add it to session's list", name)
		}
	}
}

// What an upstream receives of the caller's credentials: its own cookies and
// its own Authorization, never Meerkat's.
func TestMeerkatsCredentialsNeverReachTheApplication(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	const secret = "mk_strip-token-0123456789abcdef"
	sum := sha256.Sum256([]byte(secret))
	if err := st.AddAPIToken(ctx, store.NewToken{ID: "t1", UserID: "u1", Name: "export",
		TokenHash: hex.EncodeToString(sum[:]), Prefix: secret[:10],
		Plane: store.PlaneData, Scope: store.ScopeFull}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var gotCookie, gotAuth string
	up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		gotCookie, gotAuth = r.Header.Get("Cookie"), r.Header.Get("Authorization")
	}))
	t.Cleanup(up.Close)
	open := pathRoute("r1", "open", 1, "/open/**", up.URL)
	guarded := pathRoute("r2", "guarded", 2, "/guarded/**", up.URL)
	guarded.Access = store.Access{Level: store.AccessAuth}
	for _, r := range []store.Route{open, guarded} {
		if err := st.SaveRoute(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	rt := New(st, session.NewManager(st))
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	call := func(path, cookie, auth string) (string, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		mu.Lock()
		defer mu.Unlock()
		return gotCookie, gotAuth
	}

	// Every cookie of Meerkat's flows goes; the application's and the
	// visitor's language stay.
	c, _ := call("/open/x", "app=1; MEERKAT_TRUST=t; MEERKAT_SIGNIN=s; MEERKAT_PASSKEY=p; "+
		"MEERKAT_UNTIL=9; meerkat_maintenance_bypass=b; __Host-MEERKAT_UISIM_0123456789ab=u; "+
		"MEERKAT_SESSION=x; MEERKAT_LANG=fr", "")
	if c != "app=1; MEERKAT_LANG=fr" {
		t.Errorf("upstream Cookie = %q, want only the application's and the language", c)
	}

	// The API token the gateway let the caller in with stays at the gateway.
	if _, a := call("/guarded/x", "", "Bearer "+secret); a != "" {
		t.Errorf("guarded route: upstream Authorization = %q, want none", a)
	}
	// Same token on a route open to all: still Meerkat's credential.
	if _, a := call("/open/x", "", "Bearer "+secret); a != "" {
		t.Errorf("open route: upstream Authorization = %q, want none", a)
	}
	// The application's own credentials go through untouched, including a
	// Bearer value Meerkat does not know.
	for _, own := range []string{"Bearer eyJhbGciOiJIUzI1NiJ9.e30.x", "Basic YTpi", "Bearer mk_not-a-meerkat-token"} {
		if _, a := call("/open/x", "", own); a != own {
			t.Errorf("upstream Authorization = %q, want the application's %q", a, own)
		}
	}
}
