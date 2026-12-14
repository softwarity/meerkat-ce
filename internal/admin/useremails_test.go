package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// An administrator gives an account its other addresses (AUTH-26): read and
// replaced whole, refused when another account holds one of them.
func TestAnAccountsOtherAddressesAreReadAndReplaced(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if code, out := f.call(t, "GET", "/api/users/bob/emails", "", f.rootC); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
		t.Fatalf("no other address yet: %d %s", code, out)
	}
	code, out := f.call(t, "PUT", "/api/users/bob/emails", `["Bob@Home.example","bob@old.example"]`, f.rootC)
	if code != http.StatusOK || !strings.Contains(out, `"bob@home.example"`) || !strings.Contains(out, `"bob@old.example"`) {
		t.Fatalf("two addresses: %d %s", code, out)
	}
	if id, err := f.api.st.UserIDByAnyEmail(ctx, "bob@home.example"); err != nil || id != "bob" {
		t.Fatalf("the account is not known by its other address: %q %v", id, err)
	}
	// Another account cannot hold the same one.
	code, out = f.call(t, "PUT", "/api/users/root/emails", `["bob@home.example"]`, f.rootC)
	if code != http.StatusConflict || !strings.Contains(out, "bob@home.example") {
		t.Fatalf("an address held by another account: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/users/bob/emails", `["nope"]`, f.rootC); code != http.StatusUnprocessableEntity {
		t.Fatalf("not an address: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/users/nobody/emails", `[]`, f.rootC); code != http.StatusNotFound {
		t.Fatalf("an unknown account: %d %s", code, out)
	}
	if code, out := f.call(t, "PUT", "/api/users/bob/emails", `[]`, f.plainC); code != http.StatusForbidden {
		t.Fatalf("a plain account: %d %s", code, out)
	}
	// Emptied: the account is known by its own address alone again.
	if code, out := f.call(t, "PUT", "/api/users/bob/emails", `[]`, f.rootC); code != http.StatusOK || strings.TrimSpace(out) != "[]" {
		t.Fatalf("emptied: %d %s", code, out)
	}
}
