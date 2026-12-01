package certs

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Two callers taking turns on one door used to be a relay to every node, and
// a goroutine to send it, on every request: a change of peer was told at
// once. Telling is now at most once per tellEvery per door.
func TestAlternatingPeersAreToldOncePerInterval(t *testing.T) {
	clock := time.Unix(1_800_000_000, 0)
	tr := NewTraffic()
	tr.now = func() time.Time { return clock }
	var relays atomic.Int32
	tr.Relay = func([]Seen) { relays.Add(1) }
	h := tr.Wrap(PlaneConsole, http.NotFoundHandler())
	call := func(peer string) {
		r := httptest.NewRequest("GET", "/api/me", nil)
		r.RemoteAddr = peer + ":5000"
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	for i := 0; i < 100; i++ {
		if i%2 == 0 {
			call("10.0.0.1")
		} else {
			call("10.0.0.2")
		}
	}
	waitRelays := func(want int32) {
		deadline := time.Now().Add(2 * time.Second)
		for relays.Load() < want && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(20 * time.Millisecond) // and nothing more arrives
	}
	waitRelays(1)
	if n := relays.Load(); n != 1 {
		t.Fatalf("100 requests from two peers in one instant: %d relays, want 1", n)
	}
	clock = clock.Add(tellEvery)
	call("10.0.0.2")
	waitRelays(2)
	if n := relays.Load(); n != 2 {
		t.Fatalf("after tellEvery: %d relays, want 2", n)
	}
	if peer, ok := tr.Receiving(PlaneConsole, "http"); !ok || peer != "10.0.0.2" {
		t.Fatalf("the last peer is %q (%v)", peer, ok)
	}
}
