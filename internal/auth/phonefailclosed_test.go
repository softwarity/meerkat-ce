package auth

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
)

// Whether the account approves on a phone could not be read: the sign-in
// stops. It used to read as "no device", and a password alone went through
// for an account whose only second factor is its phone.
func TestAnUnreadablePhoneEnrolmentStopsTheSignIn(t *testing.T) {
	mux, _, _ := mfaSetup(t)
	phone := fakePhoneFor(t)
	phone.broken = errors.New("database unavailable")

	rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code=%d loc=%q, want an error page", rec.Code, rec.Header().Get("Location"))
	}
}

// The approval page finds no device, decides the step again, and the phone
// is owed after all (one paired in between): the answer is the approval page,
// never the end of the sign-in.
func TestDecidingAgainNeverFinishesASignInThePhoneIsOwed(t *testing.T) {
	mux, _, _ := mfaSetup(t)
	phone := fakePhoneFor(t)

	rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	if rec.Header().Get("Location") != "/"+stepPhone {
		t.Fatalf("login: %q", rec.Header().Get("Location"))
	}
	cookie := rec.Result().Cookies()[0]
	phone.mu.Lock()
	phone.then = []bool{false} // the page's check; the decision then sees the device
	phone.mu.Unlock()
	page := do(t, mux, "GET", "/"+stepPhone, nil, cookie)
	if page.Code != http.StatusSeeOther || page.Header().Get("Location") != "/"+stepPhone {
		t.Fatalf("code=%d loc=%q, want the approval page again", page.Code, page.Header().Get("Location"))
	}
	if rec := do(t, mux, "GET", "/profile", nil, cookie); rec.Header().Get("Location") != "/"+stepPhone {
		t.Fatalf("the session is not signed in: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

// Each request to the phone counts once against the account's allowance; it
// counted twice, and the page refused at half the limit.
func TestEachPhoneRequestCountsOnce(t *testing.T) {
	mux, _, _ := mfaSetup(t)
	fakePhoneFor(t)
	rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	cookie := rec.Result().Cookies()[0]
	for i := range phoneAsks {
		if page := do(t, mux, "GET", "/"+stepPhone, nil, cookie); page.Code != http.StatusOK {
			t.Fatalf("request %d of %d: code=%d", i+1, phoneAsks, page.Code)
		}
	}
	if page := do(t, mux, "GET", "/"+stepPhone, nil, cookie); page.Code != http.StatusTooManyRequests {
		t.Fatalf("one over the allowance: code=%d, want 429", page.Code)
	}
}
