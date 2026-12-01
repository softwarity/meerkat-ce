package cron

import (
	"testing"
	"time"
)

// The repeated hour of autumn: */15 in Paris at 02:10 summer time went to
// 02:15 WINTER time, sixty-five minutes later, while Next promises the first
// of the two moments. Every step through the night is now a quarter of an
// hour until the first pass of the hour ends.
func TestTheRepeatedHourTakesItsFirstPass(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no tzdata")
	}
	s, err := Parse("*/15 * * * *")
	if err != nil {
		t.Fatal(err)
	}
	// 25 October 2026, 00:10 UTC is 02:10 summer time (CEST, +2).
	from := time.Date(2026, 10, 25, 0, 10, 0, 0, time.UTC).In(paris)
	next, ok := s.Next(from)
	if !ok {
		t.Fatal("no occurrence")
	}
	if gap := next.Sub(from); gap != 5*time.Minute {
		t.Fatalf("02:10 CEST -> %s: %v later, want 5 minutes", next, gap)
	}
	if _, offset := next.Zone(); offset != 2*3600 {
		t.Fatalf("02:15 should be the summer-time one: %s", next)
	}
	// Walk the night: every step strictly forward, never more than 75
	// minutes (the second pass of the hour is the one skipped), and the
	// clock comes out the other side.
	at := next
	for i := 0; i < 12; i++ {
		n, ok := s.Next(at)
		if !ok {
			t.Fatal("no occurrence")
		}
		if !n.After(at) || n.Sub(at) > 75*time.Minute {
			t.Fatalf("step %d: %s -> %s", i, at, n)
		}
		at = n
	}

	// Inside the SECOND pass of the hour (02:20 winter time, 01:20 UTC), the
	// next quarter is 02:30 winter time: the first one is already behind.
	second := time.Date(2026, 10, 25, 1, 20, 0, 0, time.UTC).In(paris)
	n, ok := s.Next(second)
	if !ok {
		t.Fatal("no occurrence")
	}
	if gap := n.Sub(second); gap != 10*time.Minute {
		t.Fatalf("02:20 CET -> %s: %v later, want 10 minutes", n, gap)
	}
}
