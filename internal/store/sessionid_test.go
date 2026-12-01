package store

import (
	"strings"
	"testing"
)

// A session id is matched exactly, never as a pattern: it used to go into
// LIKE id||'%', where "%" and "_" were wildcards, and an id of sixteen "_"
// named whichever session came first.
func TestASessionIDIsNeverAPattern(t *testing.T) {
	s, ctx := rbacStore(t)
	if err := s.CreateUser(ctx, User{ID: "u1", Username: "alice", PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	hash := "0123456789abcdef" + strings.Repeat("e", 48)
	if err := s.CreateSession(ctx, Session{TokenHash: hash, UserID: "u1", TenantID: "t1", Plane: "data", ExpiresAt: 4102444800}); err != nil {
		t.Fatal(err)
	}
	ref, err := s.SessionByID(ctx, "0123456789abcdef")
	if err != nil || ref.Hash != hash || ref.UserID != "u1" || ref.TenantID != "t1" || ref.Plane != "data" {
		t.Fatalf("the session by its id: %+v %v", ref, err)
	}
	for _, id := range []string{"________________", "%", "0123456789abcde%", "0123456789ABCDEF", "0123456789abcdef0", ""} {
		if _, err := s.SessionByID(ctx, id); err == nil {
			t.Errorf("id %q found a session", id)
		}
	}
}
