package store

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A run's detail was cut at byte 500, in the middle of a character whenever
// the service answered in anything but ASCII, and PostgreSQL refused the row.
func TestRunDetailIsClippedOnACharacter(t *testing.T) {
	got := clip("x" + strings.Repeat("é", 300))
	if !utf8.ValidString(got) || len(got) > 500 {
		t.Fatalf("clip gave %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}
