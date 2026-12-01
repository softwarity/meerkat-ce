package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The current password typed to change it is throttled like the one typed to
// change the address: five wrong in a row and the form refuses, even the
// right one, until the window passes. Nothing else changes: the session that
// asked stays signed in.
func TestThePasswordChangeThrottlesTheCurrentPassword(t *testing.T) {
	mux, _ := setupWithStore(t)
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	if sc == nil {
		t.Fatal("no session cookie")
	}
	change := func(current string) int {
		return do(t, mux, "POST", "/profile/password", url.Values{
			"current": {current}, "password": {"An0ther-long-passw0rd"}, "confirm": {"An0ther-long-passw0rd"},
		}, sc).Code
	}
	for i := range 5 {
		if code := change("wrong"); code != http.StatusUnprocessableEntity {
			t.Fatalf("wrong current password %d: %d, want 422", i+1, code)
		}
	}
	if code := change("s3cret"); code != http.StatusTooManyRequests {
		t.Fatalf("after five wrong ones the right one answered %d, want 429", code)
	}
	if code := do(t, mux, "GET", "/profile", nil, sc).Code; code != http.StatusOK {
		t.Fatalf("the session was ended: /profile answered %d", code)
	}
}

// The security page offers to change the password only to an account that has
// one: an account that signs in through an authority alone would land on a
// form asking for a current password it never had.
func TestThePasswordChangeIsOfferedOnlyWithAPassword(t *testing.T) {
	mux, st := setupWithStore(t)
	ctx := context.Background()
	sc := sessionCookieOf(postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}}))
	if sc == nil {
		t.Fatal("no session cookie")
	}
	if page := bodyString(do(t, mux, "GET", "/profile/security", nil, sc)); !strings.Contains(page, `href="/profile/password"`) {
		t.Fatalf("an account with a password is not offered to change it:\n%.600s", page)
	}

	u, err := st.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RehashUserPassword(ctx, u.ID, u.PasswordHash, ""); err != nil || !ok {
		t.Fatalf("clearing the password: %v %v", ok, err)
	}
	if page := bodyString(do(t, mux, "GET", "/profile/security", nil, sc)); strings.Contains(page, `href="/profile/password"`) {
		t.Fatal("an account without a password is offered to change it")
	}
}
