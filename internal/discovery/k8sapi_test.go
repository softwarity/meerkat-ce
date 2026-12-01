package discovery

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// The kubelet rotates a projected service account token; the watcher, the
// cert-manager client and the caller resolver read it once at start, and were
// refused from the rotation on. The token is now read again every minute, and
// at once after a 401, which is retried once with it.
func TestTheServiceAccountTokenIsReadAgainAndA401Retried(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	write := func(v string) {
		if err := os.WriteFile(file, []byte(v+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("old")
	src, err := newTokenSource(file)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_000_000, 0)
	src.now = func() time.Time { return now }
	src.readAt = now

	var valid atomic.Value
	valid.Store("old")
	var calls atomic.Int32
	var gotBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+valid.Load().(string) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		gotBody.Store(string(b))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	api := &k8sAPI{client: srv.Client(), base: srv.URL + "/api/v1/namespaces/shop", ns: "shop", src: src}

	status := func() int {
		res, err := api.do(context.Background(), http.MethodPost, api.base+"/x", "application/json", []byte(`{"a":1}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if status() != http.StatusOK {
		t.Fatal("the token in hand was refused")
	}

	// Rotated: the API server now wants the new one, and the file holds it.
	write("new")
	valid.Store("new")
	calls.Store(0)
	if got := status(); got != http.StatusOK {
		t.Fatalf("after a rotation: %d, want a 401 retried with the token read again", got)
	}
	if calls.Load() != 2 {
		t.Errorf("%d calls, want 2 (the refusal, then the retry)", calls.Load())
	}
	if gotBody.Load() != `{"a":1}` {
		t.Errorf("the retry sent the body %q", gotBody.Load())
	}

	// A token the server refuses and the file still holds is not retried.
	valid.Store("other")
	calls.Store(0)
	if got := status(); got != http.StatusUnauthorized || calls.Load() != 1 {
		t.Errorf("same token: status %d after %d calls, want 401 after 1", got, calls.Load())
	}

	// Without any refusal, the file is read again once the minute is over.
	write("later")
	if src.get() != "new" {
		t.Error("read again before the minute was over")
	}
	now = now.Add(tokenRefresh)
	if src.get() != "later" {
		t.Error("not read again after a minute")
	}
}

// A fixed token (no file) is what it is.
func TestAFixedTokenIsPresented(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
	}))
	defer srv.Close()
	api := &k8sAPI{client: srv.Client(), base: srv.URL, token: "t"}
	res, err := api.get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if auth != "Bearer t" {
		t.Errorf("Authorization %q", auth)
	}
}
