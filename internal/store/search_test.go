package store

import (
	"slices"
	"testing"
)

// A search is for the characters typed: "_" and "%" are not wildcards to the
// person typing them, and a backslash is a backslash.
func TestASearchTakesLikeWildcardsLiterally(t *testing.T) {
	st := openTemp(t)
	ctx := t.Context()
	if err := st.CreateUser(ctx, User{ID: "u1", Username: "owner", PasswordHash: "h", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"ci_deploy", "cixdeploy", "100% sure", "1000 sure", `back\slash`, "backxslash"} {
		id := string(rune('a' + i))
		if err := st.AddAPIToken(ctx, NewToken{ID: id, UserID: "u1", Name: name, TokenHash: "h" + id, Prefix: "mk_" + id}); err != nil {
			t.Fatal(err)
		}
	}
	for search, want := range map[string][]string{
		"ci_":    {"ci_deploy"},
		"0%":     {"100% sure"},
		`k\s`:    {`back\slash`},
		"deploy": {"ci_deploy", "cixdeploy"},
	} {
		found, err := st.ListDataTokens(ctx, search)
		if err != nil {
			t.Fatalf("search %q: %v", search, err)
		}
		var names []string
		for _, tk := range found {
			names = append(names, tk.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Errorf("search %q = %v, want %v", search, names, want)
		}
	}
}

func TestLikeContainsEscapesItsWildcards(t *testing.T) {
	for in, want := range map[string]string{"a": "%a%", "a_b": `%a\_b%`, "50%": `%50\%%`, `a\b`: `%a\\b%`} {
		if got := likeContains(in); got != want {
			t.Errorf("likeContains(%q) = %q, want %q", in, got, want)
		}
	}
}
