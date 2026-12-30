package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/devtunnel"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
	"golang.org/x/crypto/bcrypt"
)

// Over https, every cookie a sign-in sets says Secure, so that a browser never
// sends it back over plain http: the session's did, the language, the scheme
// and the halt still owed did not. Over plain http (a gateway on a laptop)
// they cannot, and a browser would refuse them if they did.
func TestTheCookiesOfASignInOverHTTPSAreSecure(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	hash, _ := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	if err := st.CreateUser(ctx, store.User{ID: "u", Username: "alice", PasswordHash: string(hash), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserLocale(ctx, "u", "fr"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserScheme(ctx, "u", "dark"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h := New(st, session.NewManager(st))
	h.Register(mux)
	// Something served, so that the halt has something to show.
	reg := devtunnel.NewRegistry(h.Events())
	h.WatchServed(reg)
	reg.Set(devtunnel.Served{Name: "checkout", Who: "alice"})
	if err := st.SaveRoute(ctx, store.Route{ID: "checkout", Name: "checkout", Enabled: true,
		Upstream:   "http://checkout.shop.svc.cluster.local:8080",
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/checkout/**"}}}},
		Access:     store.Access{Level: "auth"},
	}); err != nil {
		t.Fatal(err)
	}

	secure := func(step string, cookies []*http.Cookie, want ...string) {
		t.Helper()
		seen := map[string]bool{}
		for _, c := range cookies {
			seen[c.Name] = true
			if !c.Secure {
				t.Errorf("%s over https: cookie %s is not Secure", step, c.Name)
			}
		}
		for _, name := range want {
			if !seen[name] {
				t.Errorf("%s: cookie %s was not set, the test proves nothing about it", step, name)
			}
		}
	}

	form := url.Values{"username": {"alice"}, "password": {"s3cret"}}
	req := httptest.NewRequest(http.MethodPost, "https://gw.example/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("the sign-in answered %d", rec.Code)
	}
	secure("the sign-in", rec.Result().Cookies(), langCookie, schemeCookie)

	// The halt owed by a sign-in that still has a tenant or a group to choose,
	// and dropped where that sign-in ends.
	rec = httptest.NewRecorder()
	h.oweHalt(rec, httptest.NewRequest(http.MethodPost, "https://gw.example/login", nil))
	secure("owing the halt", rec.Result().Cookies(), haltCookie)
	req = httptest.NewRequest(http.MethodGet, "https://gw.example/select-tenant", nil)
	req.AddCookie(&http.Cookie{Name: haltCookie, Value: "1"})
	rec = httptest.NewRecorder()
	h.arrive(rec, req, "/")
	secure("dropping the halt", rec.Result().Cookies(), haltCookie)

	// A paired phone's session wears the account's language and scheme too.
	rec = httptest.NewRecorder()
	if _, err := h.IssueDeviceSession(rec, httptest.NewRequest(http.MethodGet, "https://gw.example/m/session", nil),
		"pairing", "u", "", ""); err != nil {
		t.Fatal(err)
	}
	secure("a device session", rec.Result().Cookies(), langCookie, schemeCookie)
}
