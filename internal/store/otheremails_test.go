package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// An account's other addresses recognise it, and only it (AUTH-26): found by
// any of them, refused when another account holds the address either way.
func TestAnAccountIsKnownByItsOtherAddresses(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	for _, u := range []User{
		{ID: "u1", Username: "ada", PasswordHash: "x", Email: "ada@work.example", Enabled: true},
		{ID: "u2", Username: "bob", PasswordHash: "x", Email: "bob@work.example", Enabled: true},
	} {
		if err := s.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := s.SetUserOtherEmails(ctx, "u1", []string{" Ada@Home.example ", "ada@home.example", ""})
	if err != nil || len(saved) != 1 || saved[0] != "ada@home.example" {
		t.Fatalf("one address, lower-cased, once: %v %v", saved, err)
	}
	if id, err := s.UserIDByAnyEmail(ctx, "ADA@home.example"); err != nil || id != "u1" {
		t.Fatalf("found by its other address: %q %v", id, err)
	}
	if id, err := s.UserIDByAnyEmail(ctx, "ada@work.example"); err != nil || id != "u1" {
		t.Fatalf("found by its own address: %q %v", id, err)
	}
	// Mail does not go to an other address: the lookup a reset uses ignores it.
	if _, err := s.UserIDByEmail(ctx, "ada@home.example"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("an other address must not answer for the account's own: %v", err)
	}

	for name, give := range map[string]string{
		"another account's own address":   "ada@work.example",
		"another account's other address": "ada@home.example",
	} {
		if _, err := s.SetUserOtherEmails(ctx, "u2", []string{give}); !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := s.SetUserOtherEmails(ctx, "u2", []string{"bob@work.example"}); err == nil || !strings.Contains(err.Error(), "own address") {
		t.Fatalf("its own address as an other one: %v", err)
	}
	if _, err := s.SetUserOtherEmails(ctx, "u2", []string{"not an address"}); err == nil {
		t.Fatal("something that is not an address was accepted")
	}
	// A refusal changes nothing.
	if got, _ := s.UserOtherEmails(ctx, "u2"); len(got) != 0 {
		t.Fatalf("a refused list left rows: %v", got)
	}

	// An other address that becomes the account's own is no longer an other one.
	if err := s.SetUserEmail(ctx, "u1", "ada@home.example"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UserOtherEmails(ctx, "u1"); len(got) != 0 {
		t.Fatalf("the new own address is still listed as another: %v", got)
	}
	// And they go with the account.
	if _, err := s.SetUserOtherEmails(ctx, "u1", []string{"ada@old.example"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteUser(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserIDByAnyEmail(ctx, "ada@old.example"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a deleted account still answers for an address: %v", err)
	}
}
