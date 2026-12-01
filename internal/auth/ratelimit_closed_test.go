package auth

import (
	"context"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// A count the database will not give is over every limit: answering 0 made
// any trouble with the counters an unlimited password guesser.
func TestAThrottleThatCannotCountRefuses(t *testing.T) {
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	l := newRateLimiter(st)
	_ = st.Close()
	if n := l.count(context.Background(), "login|x", time.Minute); n < 1000 {
		t.Fatalf("count on a closed store = %d, want more than any limit", n)
	}
	if l.allow(context.Background(), "reg|x", 5, time.Minute) {
		t.Fatal("allow let an attempt through without being able to count")
	}
}
