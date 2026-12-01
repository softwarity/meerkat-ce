package store

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// A write that returns rows (... RETURNING) is still a write: while the
// gateway is paused it is refused, and nothing moves - a code is not spent, a
// version is not bumped.
func TestTheWritesThatReturnRowsAreRefusedWhilePaused(t *testing.T) {
	st := openTemp(t)
	ctx := t.Context()
	if err := st.CreateUser(ctx, User{ID: "u1", Username: "alice", PasswordHash: "h", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	code := OAuthCode{Hash: "c1", ClientID: "cl", UserID: "u1", RedirectURI: "http://localhost/cb",
		Challenge: "x", Scope: ScopeFull, ExpiresAt: time.Now().Add(time.Minute).Unix()}
	if err := st.SaveOAuthCode(ctx, code); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAPIToken(ctx, NewToken{ID: "t1", UserID: "u1", Name: "a", TokenHash: "h1", Prefix: "mk_a"}); err != nil {
		t.Fatal(err)
	}

	st.Pause(true)
	if _, err := st.MarkChanged(ctx, TopicRouting); !errors.Is(err, ErrPaused) {
		t.Errorf("MarkChanged while paused: %v, want ErrPaused", err)
	}
	if _, err := st.TakeOAuthCode(ctx, "c1"); !errors.Is(err, ErrPaused) {
		t.Errorf("TakeOAuthCode while paused: %v, want ErrPaused", err)
	}
	if _, err := st.TakeRefreshToken(ctx, "r1", 0); !errors.Is(err, ErrPaused) {
		t.Errorf("TakeRefreshToken while paused: %v, want ErrPaused", err)
	}
	if _, err := st.TakeOIDCCode(ctx, "c1"); !errors.Is(err, ErrPaused) {
		t.Errorf("TakeOIDCCode while paused: %v, want ErrPaused", err)
	}
	if _, err := st.TakeOIDCRefresh(ctx, "r1"); !errors.Is(err, ErrPaused) {
		t.Errorf("TakeOIDCRefresh while paused: %v, want ErrPaused", err)
	}
	if _, err := st.RevokeAllAPITokens(ctx, "u1"); !errors.Is(err, ErrPaused) {
		t.Errorf("RevokeAllAPITokens while paused: %v, want ErrPaused", err)
	}
	st.Pause(false)

	if marks, err := st.ChangeMarks(ctx); err != nil || marks[TopicRouting] != 0 {
		t.Errorf("a version moved while paused: %v %v", marks, err)
	}
	if got, err := st.TakeOAuthCode(ctx, "c1"); err != nil || got.UserID != "u1" {
		t.Errorf("the code was spent while paused: %+v %v", got, err)
	}
	ids, err := st.RevokeAllAPITokens(ctx, "u1")
	if err != nil || !slices.Equal(ids, []string{"t1"}) {
		t.Errorf("revoked after resuming = %v (%v), want [t1]", ids, err)
	}
}

// Every token of the account goes, and the ids returned are the ones that
// went - the caller drops exactly those from its caches.
func TestRevokingEveryTokenReturnsWhatWasRevoked(t *testing.T) {
	st := openTemp(t)
	ctx := t.Context()
	for _, u := range []string{"u1", "u2"} {
		if err := st.CreateUser(ctx, User{ID: u, Username: u, PasswordHash: "h", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tk := range []NewToken{
		{ID: "a", UserID: "u1", Name: "a", TokenHash: "ha", Prefix: "mk_a"},
		{ID: "b", UserID: "u1", Name: "b", TokenHash: "hb", Prefix: "mk_b", Plane: PlaneAdmin},
		{ID: "c", UserID: "u2", Name: "c", TokenHash: "hc", Prefix: "mk_c"},
	} {
		if err := st.AddAPIToken(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := st.RevokeAllAPITokens(ctx, "u1")
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{"a", "b"}) {
		t.Fatalf("revoked = %v (%v), want [a b]", ids, err)
	}
	if ids, err := st.RevokeAllAPITokens(ctx, "u1"); err != nil || len(ids) != 0 {
		t.Fatalf("revoked again = %v (%v), want none", ids, err)
	}
	if ids, err := st.RevokeAllAPITokens(ctx, "u2"); err != nil || !slices.Equal(ids, []string{"c"}) {
		t.Fatalf("the other account's tokens = %v (%v), want [c]", ids, err)
	}
}
