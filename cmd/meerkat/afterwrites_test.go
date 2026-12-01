package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/oidcprovider"
)

// signedIn stands for the plane's session manager: a request carrying the
// test cookie is somebody signed in.
func signedIn(r *http.Request) bool {
	c, err := r.Cookie("test-session")
	return err == nil && c.Value != ""
}

func signed(r *http.Request) *http.Request {
	r.AddCookie(&http.Cookie{Name: "test-session", Value: "s"})
	return r
}

// The identity the router remembers is forgotten after a write served by the
// gateway's own pages and API, and ONLY then: not after a read, and not after a
// POST proxied to an application - the one kind of write that arrives by the
// thousand, and none of this cache's business.
func TestAfterWritesForgetsOnTheGatewaysOwnWritesOnly(t *testing.T) {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	mux.HandleFunc("POST /login", ok)
	mux.HandleFunc("GET /profile", ok)
	mux.HandleFunc("/", ok) // the router

	forgotten := 0
	h := afterWrites(mux, "/", func() { forgotten++ }, signedIn)
	serve := func(method, path string) int {
		before := forgotten
		h.ServeHTTP(httptest.NewRecorder(), signed(httptest.NewRequest(method, path, nil)))
		return forgotten - before
	}

	if n := serve(http.MethodPost, "/login"); n != 1 {
		t.Errorf("a sign-in wrote and forgot %d times, want 1", n)
	}
	if n := serve(http.MethodGet, "/profile"); n != 0 {
		t.Errorf("a read forgot %d times, want 0", n)
	}
	if n := serve(http.MethodPost, "/orders"); n != 0 {
		t.Errorf("a POST proxied to an application forgot %d times, want 0", n)
	}

	// The control plane names no proxied pattern: every write there forgets.
	admin := afterWrites(mux, "", func() { forgotten++ }, signedIn)
	before := forgotten
	admin.ServeHTTP(httptest.NewRecorder(), signed(httptest.NewRequest(http.MethodPut, "/api/groups/g1", nil)))
	if forgotten-before != 1 {
		t.Errorf("an admin write did not forget")
	}
}

// The OpenID provider's token calls are an application refreshing its tokens:
// traffic, and none of this cache's business either.
func TestAfterWritesLeavesTheProvidersTokenCallsAlone(t *testing.T) {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	mux.HandleFunc("POST /meerkat/oidc/token", ok)
	mux.HandleFunc("POST /logout", ok)
	mux.HandleFunc("/", ok)

	forgotten := 0
	h := afterWrites(mux, "/", func() { forgotten++ }, signedIn, oidcprovider.PathPrefix)
	h.ServeHTTP(httptest.NewRecorder(), signed(httptest.NewRequest(http.MethodPost, oidcprovider.TokenPath, nil)))
	if forgotten != 0 {
		t.Fatalf("a token call forgot every identity")
	}
	h.ServeHTTP(httptest.NewRecorder(), signed(httptest.NewRequest(http.MethodPost, "/logout", nil)))
	if forgotten != 1 {
		t.Fatalf("a sign-out no longer forgets")
	}
}

// An anonymous write, or one turned away, changes nobody's identity: it used
// to empty the identity cache on every node all the same, so anybody POSTing
// once a second kept the cache from ever holding.
func TestAfterWritesIgnoresAnonymousAndRefusedWrites(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusSeeOther) })
	mux.HandleFunc("POST /refused", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	mux.HandleFunc("POST /written", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("/", func(http.ResponseWriter, *http.Request) {})

	forgotten := 0
	h := afterWrites(mux, "/", func() { forgotten++ }, signedIn)
	for _, c := range []struct {
		req  *http.Request
		want int
	}{
		{httptest.NewRequest(http.MethodPost, "/login", nil), 0},
		{httptest.NewRequest(http.MethodPost, "/written", nil), 0},
		{signed(httptest.NewRequest(http.MethodPost, "/refused", nil)), 0},
		{signed(httptest.NewRequest(http.MethodPost, "/written", nil)), 1},
		{signed(httptest.NewRequest(http.MethodPost, "/login", nil)), 1},
	} {
		before := forgotten
		h.ServeHTTP(httptest.NewRecorder(), c.req)
		if got := forgotten - before; got != c.want {
			t.Errorf("%s %s (signed in %v): forgot %d times, want %d", c.req.Method, c.req.URL.Path, signedIn(c.req), got, c.want)
		}
	}
}

// The status wrapper keeps a streamed answer streaming.
func TestAfterWritesKeepsFlushing(t *testing.T) {
	mux := http.NewServeMux()
	flushed := false
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, _ *http.Request) {
		_, flushed = w.(http.Flusher)
	})
	afterWrites(mux, "", func() {}, signedIn).ServeHTTP(httptest.NewRecorder(), signed(httptest.NewRequest(http.MethodPost, "/mcp", nil)))
	if !flushed {
		t.Fatal("a handler behind afterWrites can no longer flush")
	}
}
