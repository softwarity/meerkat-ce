package textclip

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClipNeverCutsACharacter(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"short", 60, "short"},
		{"abcdef", 3, "abc"},
		// "é" is two bytes: cutting at 2 would keep half of it.
		{"aéb", 2, "a"},
		{"aéb", 3, "aé"},
		// Three bytes per character.
		{"日本語", 4, "日"},
		{"日本語", 6, "日本"},
		{"", 5, ""},
		{"abc", 0, ""},
		// Invalid input comes out valid, NUL bytes gone.
		{"a\xffb", 10, "a�b"},
		{"a\x00b", 10, "ab"},
	} {
		got := Clip(tc.in, tc.n)
		if got != tc.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
		if !utf8.ValidString(got) || len(got) > tc.n {
			t.Errorf("Clip(%q, %d) = %q: invalid or too long", tc.in, tc.n, got)
		}
	}
	long := strings.Repeat("é", 400)
	for n := 1; n < 30; n++ {
		if got := Clip(long, n); !utf8.ValidString(got) || len(got) > n {
			t.Fatalf("Clip at %d: %q", n, got)
		}
	}
}
