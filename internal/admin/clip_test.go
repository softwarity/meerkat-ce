package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/softwarity/meerkat/internal/store"
)

// A token's name was cut at byte 60, in the middle of a character whenever
// it was not ASCII, and PostgreSQL refused the row.
func TestATokenNameIsClippedOnACharacter(t *testing.T) {
	f := setup(t)
	name := strings.Repeat("a", 59) + "é"
	code, out := f.call(t, "POST", "/api/admin-tokens", `{"name":"`+name+`","scope":"readonly"}`, f.rootC)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("mint: %d %s", code, out)
	}
	var tok struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal([]byte(out), &tok)
	if !utf8.ValidString(tok.Name) || tok.Name != strings.Repeat("a", 59) {
		t.Fatalf("the name was not cut on a character: %q (%s)", tok.Name, out)
	}
	if got := issueLabel(store.Issue{Description: strings.Repeat("a", 59) + "日本"}); !utf8.ValidString(got) {
		t.Fatalf("an issue's label was cut inside a character: %q", got)
	}
}
