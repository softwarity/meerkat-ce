package session

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// The session memory is keyed by whatever cookie a request carries, and an
// unknown one is remembered too: a fresh random cookie per request grew it
// without end.
func TestTheSessionMemoryIsBounded(t *testing.T) {
	m, _ := setup(t)
	m.maxSessions = 20
	for i := range 200 {
		req := httptest.NewRequest("GET", "/", nil)
		req.AddCookie(&http.Cookie{Name: CookieName, Value: fmt.Sprintf("forged-%d", i)})
		if _, err := m.Resolve(context.Background(), req); err == nil {
			t.Fatal("a forged cookie resolved")
		}
	}
	m.mu.Lock()
	n := len(m.cache)
	m.mu.Unlock()
	if n > 20 {
		t.Fatalf("%d sessions remembered, the bound is 20", n)
	}
	// A real session still resolves, and is remembered, at the bound.
	c := issue(t, m)
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(c)
	if s, err := m.Resolve(context.Background(), req); err != nil || s.UserID != "u1" {
		t.Fatalf("a real session at the bound: %+v %v", s, err)
	}
}

// A read that was in flight when a session was dropped is not put back in
// memory: it may be the very state the drop meant to end, and it would be
// served for the rest of the cache window.
func TestADropWinsOverAReadInFlight(t *testing.T) {
	m, _ := setup(t)
	m.mu.Lock()
	epoch := m.sessionsDropped
	m.mu.Unlock()
	m.Forget("some-hash") // a revocation lands while the database answers
	m.rememberFrom(epoch, "th", cacheEntry{sess: store.Session{UserID: "u1"}})
	m.mu.Lock()
	_, kept := m.cache["th"]
	m.mu.Unlock()
	if kept {
		t.Fatal("a read from before the drop was remembered")
	}
}
