package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// The server-side page stamp edits the served HTML directly. These cover the
// fragile string-editing helpers: class merge, attribute set, meta insert.

func TestStampClass(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"bare body", `<html><body>x</body>`, `<html><body class="admin ops">x</body>`},
		{"existing class merges", `<body class="app">x</body>`, `<body class="app admin ops">x</body>`},
		{"dup token skipped", `<body class="admin">x</body>`, `<body class="admin ops">x</body>`},
		{"other attrs kept", `<body id="main" data-x="1">x</body>`, `<body id="main" data-x="1" class="admin ops">x</body>`},
		{"case-insensitive tag, first match", `<BODY>x</BODY>`, `<BODY class="admin ops">x</BODY>`},
	}
	for _, c := range cases {
		got := string(stampClass([]byte(c.in), "body", []string{"admin", "ops"}))
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// No target tag: body is returned unchanged.
	if got := string(stampClass([]byte(`<p>x</p>`), "body", []string{"admin"})); got != `<p>x</p>` {
		t.Errorf("missing tag: got %q", got)
	}
	// A custom tag is targeted like body.
	if got := string(stampClass([]byte(`<main>x</main>`), "main", []string{"r"})); got != `<main class="r">x</main>` {
		t.Errorf("custom tag: got %q", got)
	}
}

func TestStampAttr(t *testing.T) {
	// Add when absent, replace when present, escape the value.
	if got := string(stampAttr([]byte(`<body>x</body>`), "body", "data-user", "alice")); got != `<body data-user="alice">x</body>` {
		t.Errorf("add: got %q", got)
	}
	if got := string(stampAttr([]byte(`<body data-user="old">x</body>`), "body", "data-user", "new")); got != `<body data-user="new">x</body>` {
		t.Errorf("replace: got %q", got)
	}
	if got := string(stampAttr([]byte(`<body>x</body>`), "body", "data-name", `a"&<b`)); got != `<body data-name="a&#34;&amp;&lt;b">x</body>` {
		t.Errorf("escape: got %q", got)
	}
}

func TestMetaAndInsertAfterHead(t *testing.T) {
	if got := string(metaTag("meerkat-roles", "admin ops")); got != `<meta name="meerkat-roles" content="admin ops">` {
		t.Errorf("metaTag: got %q", got)
	}
	got := string(insertAfterHead([]byte(`<html><head><title>t</title></head>`), []byte(`<meta name="m" content="v">`)))
	want := `<html><head><meta name="m" content="v"><title>t</title></head>`
	if got != want {
		t.Errorf("insertAfterHead: got %q, want %q", got, want)
	}
	// No head: prepend.
	if got := string(insertAfterHead([]byte(`<p>x</p>`), []byte(`<meta>`))); got != `<meta><p>x</p>` {
		t.Errorf("no head: got %q", got)
	}
}

// End to end: a UI route stamps the signed-in user's identity onto the served
// HTML SERVER-SIDE (in the raw bytes, no client script); anonymous is untouched.
func TestPageStampServerSide(t *testing.T) {
	upstream := htmlUpstream(t, "/page")
	route := pathRoute("r1", "demo", 1, "/demo/**", upstream.URL,
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	route.IsUI = true
	route.UI = &store.RouteUI{
		UserInfo: &store.UserInfoConfig{Enabled: true},
	}
	route.Identity = &store.IdentityForward{Attributes: []store.IdentityAttr{{Field: "username"}}}

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "alice", PasswordHash: "x", Enabled: true}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatalf("SaveRoute: %v", err)
	}
	sm := session.NewManager(st)
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	// Anonymous: served untouched (the gate skips before any rewrite).
	res, err := http.Get(srv.URL + "/demo/page")
	if err != nil {
		t.Fatal(err)
	}
	anon, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if strings.Contains(string(anon), "username=") {
		t.Fatalf("anonymous page must not be stamped: %s", anon)
	}

	// Signed in: the username lands on <body> in the RAW bytes, no <script>.
	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/demo/page", nil)
	req.Header.Set("Accept", "text/html")
	req.AddCookie(rec.Result().Cookies()[0])
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !strings.Contains(string(body), `<body username="alice">`) {
		t.Fatalf("body must be stamped server-side: %s", body)
	}
	if strings.Contains(string(body), "<script>") {
		t.Fatalf("no client script expected in a server-side stamp: %s", body)
	}
}

// A stamped page carries somebody's name, so it must not be stored by anything
// - whatever the application says about caching it. An application serving its
// index.html as "public, max-age=300" is the normal case, not the exotic one:
// it is what every static file server does.
func TestAStampedPageIsNeverCacheable(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("Expires", "Wed, 21 Oct 2099 07:28:00 GMT")
		w.Header().Set("Last-Modified", "Wed, 21 Oct 2015 07:28:00 GMT")
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, `<html><head></head><body>ok</body></html>`)
	}))
	t.Cleanup(upstream.Close)

	route := pathRoute("r1", "demo", 1, "/demo/**", upstream.URL,
		routing.Spec{Type: "strip-prefix", Args: map[string]any{"parts": 1}})
	route.IsUI = true
	route.UI = &store.RouteUI{
		UserInfo: &store.UserInfoConfig{Enabled: true},
	}
	route.Identity = &store.IdentityForward{Attributes: []store.IdentityAttr{{Field: "username"}}}

	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "alice", PasswordHash: "x", Enabled: true}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := st.SaveRoute(ctx, route); err != nil {
		t.Fatalf("SaveRoute: %v", err)
	}
	sm := session.NewManager(st)
	rt := New(st, sm)
	if err := rt.Reload(ctx); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)

	// Anonymous: nobody's name was written in, so the page is not PERSONAL.
	// It is still rewritten, though - a UI route carries the page agent, and
	// that fragment names the locales this route offers and how the
	// application takes light and dark. Those are settings, and a page kept
	// for ten minutes under the application's own max-age is ten minutes of
	// the PREVIOUS ones.
	//
	// So it must be revalidated, not stored away: no-cache, which still lets
	// the browser keep the copy and keeps the back/forward cache working.
	// no-store is reserved for the stamped page below, where the bytes belong
	// to one person.
	res, err := http.Get(srv.URL + "/demo/page")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if got := res.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("a rewritten page kept the application's caching: %q", got)
	}

	// Signed in: the page now names somebody.
	rec := httptest.NewRecorder()
	if _, err := sm.Issue(ctx, rec, httptest.NewRequest("POST", "/login", nil), "u1"); err != nil {
		t.Fatalf("Issue: %v", err)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/demo/page", nil)
	req.Header.Set("Accept", "text/html")
	req.AddCookie(rec.Result().Cookies()[0])
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !strings.Contains(string(body), `username="alice"`) {
		t.Fatalf("the page was not stamped, so this proves nothing: %s", body)
	}
	if got := res.Header.Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("a page carrying a name is cacheable: Cache-Control %q", got)
	}
	// The headers that could say the opposite in an old intermediary, and the
	// validators that describe bytes we changed.
	for _, h := range []string{"Expires", "Pragma", "Last-Modified", "ETag"} {
		if got := res.Header.Get(h); got != "" {
			t.Errorf("%s survived on a personalised page: %q", h, got)
		}
	}
}
