package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A Docker event stream has no keepalive: a connection dropped without a word
// read as a quiet daemon for ever, and the services list stopped moving. A
// stream silent for eventSilence is now opened again, and the inventory read.
func TestASilentDockerEventStreamIsReopened(t *testing.T) {
	old := eventSilence
	eventSilence = 100 * time.Millisecond
	t.Cleanup(func() { eventSilence = old })

	var opened atomic.Int32
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opened.Add(1)
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done() // a stream that says nothing, until hung up on
	}))
	t.Cleanup(daemon.Close)

	ctx, cancel := context.WithCancel(context.Background())
	var pokes atomic.Int32
	done := make(chan struct{})
	go func() {
		(&Watcher{}).dockerEvents(ctx, daemon.Client(), daemon.URL, func() { pokes.Add(1) })
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for opened.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	if opened.Load() < 2 {
		t.Fatalf("the silent stream was opened %d times, want it reopened", opened.Load())
	}
	if pokes.Load() < 1 {
		t.Error("reopening did not ask for the inventory again")
	}
}
