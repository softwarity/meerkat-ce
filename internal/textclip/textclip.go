// Package textclip shortens text without cutting a character in half.
//
// A byte slice such as s[:60] lands in the middle of a multi-byte character
// whenever the text is not ASCII, and PostgreSQL refuses to store the result
// (SQLSTATE 22021, invalid byte sequence for encoding UTF8): a token named in
// Japanese, a relay answering in French, a service reporting in Greek, and the
// write fails. The text itself may not be valid either - a relay's reply, a
// service's body - and a NUL byte is refused for the same reason.
package textclip

import (
	"strings"
	"unicode/utf8"
)

// Clip returns s as valid UTF-8 without NUL bytes, cut to at most n bytes on
// a character boundary.
func Clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = strings.ToValidUTF8(s, "�")
	s = strings.ReplaceAll(s, "\x00", "")
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
