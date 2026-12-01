package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/softwarity/meerkat/internal/store"
)

// Registration is open, but not a table anyone may fill: one address gets a
// bounded number of registrations per window.
func TestAgentRegistrationIsThrottledPerAddress(t *testing.T) {
	srv, _, _ := setupAgentFlow(t)
	body := `{"client_name":"An agent","redirect_uris":["http://127.0.0.1:51713/callback"]}`
	for i := range oauthRegistrations {
		res, err := http.Post(srv.URL+"/oauth/register", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusCreated {
			t.Fatalf("registration %d: %d", i+1, res.StatusCode)
		}
	}
	res, err := http.Post(srv.URL+"/oauth/register", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("one over the allowance: %d, want 429", res.StatusCode)
	}
}

// A client name is cut by characters: cut by bytes, a name in Greek ended in
// half a character, shown as garbage on the consent page.
func TestAClientNameIsCutByCharacters(t *testing.T) {
	_, st, _ := setupAgentFlow(t)
	ctx := context.Background()
	name := strings.Repeat("α", 70) // two bytes each
	if err := st.SaveOAuthClient(ctx, store.OAuthClient{ID: "c1", Name: name, RedirectURIs: []string{"http://127.0.0.1:1/cb"}}); err != nil {
		t.Fatal(err)
	}
	c, err := st.GetOAuthClient(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(c.Name) || utf8.RuneCountInString(c.Name) != 60 {
		t.Fatalf("stored name: valid=%v runes=%d", utf8.ValidString(c.Name), utf8.RuneCountInString(c.Name))
	}
}

// What the database says stays in the log: the client is told what failed,
// and a refusal meant for it is said as it is.
func TestTheAgentEndpointNeverEchoesTheDatabase(t *testing.T) {
	rec := httptest.NewRecorder()
	oauthStoreFailure(rec, "invalid_grant", errors.New("store: take oauth code: database disk image is malformed"), "the authorisation code could not be read")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "malformed") ||
		!strings.Contains(rec.Body.String(), "server_error") {
		t.Fatalf("a database error: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	oauthStoreFailure(rec, "invalid_grant", store.OAuthRefusal("this authorisation code has expired"), "unused")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "has expired") {
		t.Fatalf("a refusal meant for the client: %d %s", rec.Code, rec.Body.String())
	}
}
