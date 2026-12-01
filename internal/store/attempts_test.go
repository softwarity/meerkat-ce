package store

import (
	"context"
	"testing"
	"time"
)

// The addresses an account was tried from are the keys under its prefix, and
// only those: a key that merely shares the first characters ("h10" after
// "h1"), or sorts right after the range, is somebody else's.
func TestTheKeysUnderAPrefixAreExactlyThoseThatStartWithIt(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	mine := []string{"acctip|h1|1.2.3.4", "acctip|h1|5.6.7.8", "acctip|h1|5.6.7.8", "acctip|h1|", "acctip|h1|~~"}
	others := []string{"acctip|h10|9.9.9.9", "acctip|h1}x", "acctip|h1", "acctip|h0|1.1.1.1", "acctip|h2|1.1.1.1", "x|acctip|h1|"}
	for _, k := range append(append([]string{}, mine...), others...) {
		if err := st.RecordAttempt(ctx, k); err != nil {
			t.Fatalf("record %q: %v", k, err)
		}
	}
	since := time.Now().Add(-time.Hour)
	n, err := st.CountAttemptKeys(ctx, "acctip|h1|", since)
	if err != nil || n != 4 {
		t.Fatalf("keys under the prefix = %d (%v), want the 4 distinct ones", n, err)
	}
	if err := st.ClearAttemptsPrefix(ctx, "acctip|h1|"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if n, err := st.CountAttemptKeys(ctx, "acctip|h1|", since); err != nil || n != 0 {
		t.Fatalf("keys under the prefix after clearing = %d (%v), want 0", n, err)
	}
	for _, k := range others {
		if c, err := st.CountAttempts(ctx, k, since); err != nil || c != 1 {
			t.Errorf("%q after clearing another prefix = %d (%v), want its 1 attempt kept", k, c, err)
		}
	}
}

func TestAPrefixSuccessorIsThePrefixWithItsLastByteIncremented(t *testing.T) {
	for prefix, want := range map[string]string{"acctip|x|": "acctip|x}", "a": "b", "a~": "a\x7f"} {
		if got, ok := prefixSuccessor(prefix); !ok || got != want {
			t.Errorf("prefixSuccessor(%q) = %q, %v; want %q", prefix, got, ok, want)
		}
	}
	for _, prefix := range []string{"", "café"} {
		if _, ok := prefixSuccessor(prefix); ok {
			t.Errorf("prefixSuccessor(%q) gave a successor: past ASCII it falls back to substr", prefix)
		}
	}
}
