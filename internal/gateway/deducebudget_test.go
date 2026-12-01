package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The deduced budget is spent first come, first served: made-up methods and
// paths the service answers 404 or 405 to used to fill it, and the real
// operations arriving next all landed in the overflow bucket.
func TestOnlyRealOperationsSpendTheDeducedBudget(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/wrong-method":
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(up.Close)
	rt, srv := deduceRouter(t, up.URL)
	send := func(method, path string) {
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
	}
	for i := 0; i < 5; i++ {
		send(fmt.Sprintf("MADEUP%d", i), fmt.Sprintf("/demo/made-up-%d", i))
	}
	send(http.MethodGet, "/demo/missing")
	send(http.MethodPost, "/demo/wrong-method")
	send(http.MethodGet, "/demo/orders/1")
	send(http.MethodHead, "/demo/orders/2")
	// A request is counted as its answer ends, which a client reading no body
	// (the HEAD above) may see before the gateway has: wait for the last one.
	waitCounted(t, rt, http.MethodHead, "/orders/{id}")

	for _, e := range rt.Metrics().Operations(time.Time{}) {
		if e.Path == "/missing" || e.Path == "/wrong-method" || strings.HasPrefix(e.Method, "MADEUP") {
			t.Errorf("%s %s spent the budget", e.Method, e.Path)
		}
	}
	if e := find(t, rt, http.MethodGet, "/orders/{id}"); e.Requests != 1 {
		t.Errorf("GET /orders/{id}: %d requests, want 1", e.Requests)
	}
	find(t, rt, http.MethodHead, "/orders/{id}")
}

func TestDeducible(t *testing.T) {
	for _, c := range []struct {
		method string
		status int
		want   bool
	}{
		{"GET", 200, true}, {"DELETE", 500, true}, {"OPTIONS", 204, true},
		{"GET", 404, false}, {"POST", 405, false},
		{"PROPFIND", 200, false}, {"get", 200, false},
	} {
		if got := deducible(c.method, c.status); got != c.want {
			t.Errorf("deducible(%s, %d) = %v, want %v", c.method, c.status, got, c.want)
		}
	}
}

// waitCounted waits, two seconds at most, for an operation's counters to
// appear.
func waitCounted(t *testing.T, rt *Router, method, path string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		for _, e := range rt.Metrics().Operations(time.Time{}) {
			if e.Method == method && e.Path == path {
				return
			}
		}
	}
}
