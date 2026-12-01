package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// PUT /api/settings is partial: a field the body does not name keeps its
// stored value, a nested object named is decoded over the stored one, and a
// list named is replaced whole - never merged element by element.
func TestASettingsSaveKeepsWhatTheBodyDoesNotName(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.api.st.SetSetting(ctx, store.SettingMFARequired, true); err != nil {
		t.Fatal(err)
	}
	rl := f.api.st.GetRateLimitPolicy(ctx)
	rl.AccountAttempts = 7
	if err := f.api.st.SetSetting(ctx, store.SettingRateLimit, rl); err != nil {
		t.Fatal(err)
	}
	if err := f.api.st.SetSetting(ctx, store.SettingPasswordPolicy, store.PasswordPolicy{MinLength: 14}); err != nil {
		t.Fatal(err)
	}

	if code, out := f.call(t, "PUT", "/api/settings", `{"sessionTTL":"PT2H"}`, f.rootC); code != http.StatusOK {
		t.Fatalf("one field: %d %s", code, out)
	}
	var ttl string
	_ = f.api.st.GetSetting(ctx, store.SettingSessionTTL, &ttl)
	var mfa bool
	_ = f.api.st.GetSetting(ctx, store.SettingMFARequired, &mfa)
	if ttl != "PT2H" || !mfa || f.api.st.GetPasswordPolicy(ctx).MinLength != 14 {
		t.Fatalf("after naming one field: ttl %q, mfa %v, password policy %+v", ttl, mfa, f.api.st.GetPasswordPolicy(ctx))
	}

	// A nested object named in part: the rest of it stays.
	if code, out := f.call(t, "PUT", "/api/settings", `{"rateLimit":{"loginAttempts":9}}`, f.rootC); code != http.StatusOK {
		t.Fatalf("part of the rate limits: %d %s", code, out)
	}
	if got := f.api.st.GetRateLimitPolicy(ctx); got.LoginAttempts != 9 || got.AccountAttempts != 7 {
		t.Fatalf("rate limits after a partial body: %+v", got)
	}
	// False said out loud still applies.
	if code, out := f.call(t, "PUT", "/api/settings", `{"mfaRequired":false}`, f.rootC); code != http.StatusOK {
		t.Fatalf("mfa off: %d %s", code, out)
	}
	_ = f.api.st.GetSetting(ctx, store.SettingMFARequired, &mfa)
	if mfa {
		t.Fatal("mfaRequired false was not applied")
	}
	// An unknown field is still refused.
	if code, _ := f.call(t, "PUT", "/api/settings", `{"sessionTtl2":"PT1H"}`, f.rootC); code != http.StatusBadRequest {
		t.Fatalf("an unknown field: %d, want 400", code)
	}
}

// A list inside a stored value is replaced whole: the decoder that keeps
// unnamed fields must not keep an element's fields the body left out.
func TestDecodeOverReplacesListsWhole(t *testing.T) {
	type item struct {
		A string `json:"a"`
		B string `json:"b,omitempty"`
	}
	type inner struct {
		X     int               `json:"x"`
		Y     int               `json:"y"`
		Items []item            `json:"items"`
		Tags  map[string]string `json:"tags"`
	}
	type payload struct {
		Inner inner  `json:"inner"`
		Name  string `json:"name"`
	}
	stored := payload{Name: "kept", Inner: inner{X: 1, Y: 2,
		Items: []item{{A: "a1", B: "b1"}, {A: "a2", B: "b2"}}, Tags: map[string]string{"old": "1"}}}
	r, _ := http.NewRequest("PUT", "/", strings.NewReader(`{"inner":{"x":5,"items":[{"a":"n1"}],"tags":{"new":"2"}}}`))
	if err := decodeOver(r, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Name != "kept" || stored.Inner.X != 5 || stored.Inner.Y != 2 {
		t.Fatalf("fields: %+v", stored)
	}
	if len(stored.Inner.Items) != 1 || stored.Inner.Items[0] != (item{A: "n1"}) {
		t.Fatalf("the list was merged rather than replaced: %+v", stored.Inner.Items)
	}
	if len(stored.Inner.Tags) != 1 || stored.Inner.Tags["new"] != "2" {
		t.Fatalf("the map was merged rather than replaced: %+v", stored.Inner.Tags)
	}
}
