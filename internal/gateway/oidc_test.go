package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// The oidc mechanism validates the client, and the names the Identity
// section sends as the provider can write them; the client's existence is the
// admin API's to check, where there is a store.
func TestValidateOIDCIdentity(t *testing.T) {
	mk := func(client, usernameAs string, fixed ...store.FixedValue) store.Route {
		return store.Route{Upstream: "http://up", Identity: &store.IdentityForward{
			Mechanism: store.IdentityOIDC, Client: client,
			Attributes: []store.IdentityAttr{{Field: "username", As: usernameAs},
				{Field: "roles", As: "groups", Expr: `{{.Roles | join ","}}`}},
			Fixed: fixed,
		}}
	}
	// A fixed subject is a legitimate wish: one shared identity for an application.
	ok := mk("app", "preferred_username", store.FixedValue{Name: "sub", Value: "shared-operator"})
	if err := Validate(ok); err != nil {
		t.Fatalf("a valid oidc identity was refused: %v", err)
	}
	for _, c := range []struct {
		name  string
		route store.Route
		want  string
	}{
		{"no client", mk("", ""), "needs an OIDC client on this route's upstream"},
		{"bad claim name", mk("app", "", store.FixedValue{Name: "a b", Value: "x"}), "letters, digits"},
		{"bad as", mk("app", "a b"), "letters, digits"},
		{"twice", mk("app", "", store.FixedValue{Name: "x", Value: "1"}, store.FixedValue{Name: "x", Value: "2"}), "set twice"},
		{"a fact's name", mk("app", "", store.FixedValue{Name: "groups", Value: "admin"}), "set twice"},
		{"empty", mk("app", "", store.FixedValue{Name: "x"}), "says nothing"},
		{"no name", mk("app", "", store.FixedValue{Value: "x"}), "needs a name"},
		{"reserved as", mk("app", "iss"), `identity claim "iss" for username is not allowed`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := Validate(c.route); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want a refusal saying %q", err, c.want)
			}
		})
	}
	// Every reserved claim is refused BY NAME, and the refusal lists them.
	for _, name := range store.OIDCReservedClaims {
		err := Validate(mk("app", "", store.FixedValue{Name: name, Value: "x"}))
		if err == nil || !strings.Contains(err.Error(), `identity claim "`+name+`" for a fixed value is not allowed`) ||
			!strings.Contains(err.Error(), "Reserved claims are iss, aud") {
			t.Errorf("reserved claim %q: %v", name, err)
		}
	}
	// A JWT route has a client too - the one told when a session ends -
	// headers have none, and an unknown mechanism names the four there are.
	jwt := store.Route{Upstream: "http://up", Identity: &store.IdentityForward{Mechanism: "jwt", Client: "app"}}
	if err := Validate(jwt); err != nil {
		t.Errorf("a jwt route with a client: %v", err)
	}
	headers := store.Route{Upstream: "http://up", Identity: &store.IdentityForward{Mechanism: "headers", Client: "app"}}
	if err := Validate(headers); err == nil || !strings.Contains(err.Error(), "takes no client") {
		t.Errorf("a headers route with a client: %v", err)
	}
	pigeon := store.Route{Upstream: "http://up", Identity: &store.IdentityForward{Mechanism: "pigeon"}}
	if err := Validate(pigeon); err == nil || !strings.Contains(err.Error(), "headers, jwt, signed-jwt, oidc") {
		t.Errorf("unknown mechanism: %v", err)
	}
	// The former list of claims is folded where a route is read, never here.
	old := mk("app", "")
	old.Identity.Claims = []store.OIDCClaim{{Name: "x", Value: "1"}}
	if err := Validate(old); err == nil || !strings.Contains(err.Error(), "no longer a list of their own") {
		t.Errorf("claims left unfolded: %v", err)
	}
}

// A fixed value rides with every mechanism: a header, or a claim.
func TestFixedValuesTravelWithEveryMechanism(t *testing.T) {
	d := identityData{UserID: "u1", Username: "jdoe"}
	cfg := store.IdentityForward{Mechanism: "headers",
		Attributes: []store.IdentityAttr{{Field: "username", As: "X-User"}},
		Fixed:      []store.FixedValue{{Name: "X-Tier", Value: "gold"}}}
	if err := Validate(store.Route{Upstream: "http://up", Identity: &cfg}); err != nil {
		t.Fatalf("a fixed header was refused: %v", err)
	}
	found := false
	for _, h := range identityHeaderPairs(cfg, d) {
		found = found || (h.Name == "X-Tier" && h.Value == "gold")
	}
	if !found {
		t.Errorf("headers: X-Tier is missing from %v", identityHeaderPairs(cfg, d))
	}
	// One header whatever its case: a fixed value cannot take a fact's name.
	clash := cfg
	clash.Fixed = []store.FixedValue{{Name: "x-user", Value: "root"}}
	if err := Validate(store.Route{Upstream: "http://up", Identity: &clash}); err == nil || !strings.Contains(err.Error(), "set twice") {
		t.Errorf("a fixed header over a fact's: %v", err)
	}
	jwt := store.IdentityForward{Mechanism: "jwt", Attributes: []store.IdentityAttr{{Field: "username"}},
		Fixed: []store.FixedValue{{Name: "tier", Value: "gold"}}}
	if c := identityClaims(jwt, "orders", "iss", d); c["tier"] != "gold" || c["username"] != "jdoe" {
		t.Errorf("jwt: %v", c)
	}
	// A token's own claims stay the gateway's, whatever a route says.
	jwt.Fixed = []store.FixedValue{{Name: "sub", Value: "root"}}
	if err := Validate(store.Route{Upstream: "http://up", Identity: &jwt}); err == nil || !strings.Contains(err.Error(), "written by the gateway itself") {
		t.Errorf("a fixed subject on a jwt route: %v", err)
	}
}

// The oidc mechanism used to carry a mapping of its own: read once more, into
// the Identity section. A fact sent under two names keeps the first.
func TestFoldMovesTheFormerClaimsIntoIdentity(t *testing.T) {
	id := &store.IdentityForward{Mechanism: store.IdentityOIDC, Client: "app",
		Attributes: []store.IdentityAttr{{Field: "username"}, {Field: "fullname"}, {Field: "email", As: "mail"}},
		Claims: []store.OIDCClaim{
			{Name: "preferred_username", Field: "username"},
			{Name: "name", Field: "fullname"},
			{Name: "login", Field: "username"},
			{Name: "groups", Value: "admin"},
		}}
	id.Fold()
	want := &store.IdentityForward{Mechanism: store.IdentityOIDC, Client: "app",
		Attributes: []store.IdentityAttr{{Field: "username", As: "preferred_username"}, {Field: "fullname", As: "name"}, {Field: "email", As: "mail"}},
		Fixed:      []store.FixedValue{{Name: "groups", Value: "admin"}}}
	if !reflect.DeepEqual(id, want) {
		t.Fatalf("got %+v, want %+v", id, want)
	}
	if err := Validate(store.Route{Upstream: "http://up", Identity: id}); err != nil {
		t.Fatalf("the folded identity was refused: %v", err)
	}
}

// An oidc route adds nothing to the request and takes nothing away: the
// Authorization header is the application's own access token, sent by its
// browser code to its server, and purging it would sign everybody out of the
// application on every call.
func TestOIDCRouteLeavesAuthorizationAlone(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "neo", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "auth="+r.Header.Get("Authorization")+";user="+r.Header.Get("username")+
			";remote="+r.Header.Get(RemoteUserHeader))
	}))
	t.Cleanup(upstream.Close)
	route := store.Route{ID: "r", Name: "app", Enabled: true, Upstream: upstream.URL,
		Predicates: []routing.Spec{{Type: "path", Args: map[string]any{"patterns": []any{"/**"}}}},
		Identity: &store.IdentityForward{Mechanism: store.IdentityOIDC, Client: "app",
			Attributes: []store.IdentityAttr{{Field: "username"}},
		}}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatal(err)
	}
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/things", nil)
	req.Header.Set("Authorization", "Bearer the-application-token")
	req.AddCookie(rec.Result().Cookies()[0])
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if got := string(body); got != "auth=Bearer the-application-token;user=;remote=" {
		t.Fatalf("an oidc route touched the request: %q", got)
	}
	// And the keys its tokens are signed with exist from the first reload.
	if _, ok, err := st.GetSigningSet(ctx); err != nil || !ok {
		t.Errorf("no signing keys for an oidc route: %v", err)
	}
}
