package scheduler

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The summary of a body was cut at byte 200, in the middle of a character
// whenever the service answered in anything but ASCII.
func TestSummaryIsClippedOnACharacter(t *testing.T) {
	got := summarize("text/plain", "x"+strings.Repeat("日", 100))
	if !utf8.ValidString(got) || len(got) > 200 {
		t.Fatalf("summarize gave %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}
