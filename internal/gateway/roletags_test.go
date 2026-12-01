package gateway

import (
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// The role tags were read from the database UNDER the router-wide lock, and
// the clock moved only on success: during an outage every request of every
// route queued on that lock for a read that failed, one after the other. The
// read now happens outside the lock, and a failure still moves the clock.
func TestRoleTagsSurviveADatabaseOutageWithoutQueueing(t *testing.T) {
	rt, st, _ := maintainable(t)
	req := httptest.NewRequest("GET", "http://gw/x", nil)
	_ = rt.roleTags(req) // a first, successful read

	held := map[string][]string{"ADMIN": {"BILLING"}}
	rt.tagsMu.Lock()
	rt.tagsCache, rt.tagsReadAt = held, time.Now().Add(-time.Minute)
	rt.tagsMu.Unlock()
	_ = st.Close() // the database goes away

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := rt.roleTags(req); len(got["ADMIN"]) != 1 {
				t.Errorf("the table in hand was lost: %v", got)
			}
		}()
	}
	wg.Wait()
	rt.tagsMu.Lock()
	since := time.Since(rt.tagsReadAt)
	rt.tagsMu.Unlock()
	if since > 5*time.Second {
		t.Errorf("a failed read left the clock %v behind: every request would try again", since)
	}
}
