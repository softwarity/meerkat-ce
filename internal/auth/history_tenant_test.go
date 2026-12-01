package auth

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// The sign-in history names the tenant a session entered, which is what a
// tenant's administrators read: chosen right after the sign-in, the tenant is
// written on the sign-in's own line; a switch later in the session is a line
// of its own, method "tenant"; the person's own history page lists sign-ins
// only.
func TestTheHistoryNamesTheTenantEntered(t *testing.T) {
	mux, _, st := groupSetup(t)
	ctx := context.Background()

	login := do(t, mux, "POST", "/login", url.Values{"username": {"admin"}, "password": {"s3cret"}}, nil)
	if login.Header().Get("Location") != "/select-tenant" {
		t.Fatalf("login went to %q", login.Header().Get("Location"))
	}
	c := sessionCookieOf(login)
	do(t, mux, "POST", "/select-tenant", url.Values{"tenant": {"t2"}}, c)

	all, err := st.ListLoginEvents(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].TenantID != "t2" || all[0].Method == store.LoginMethodTenant {
		t.Fatalf("the sign-in, then the choice: %+v", all)
	}

	// The same tenant chosen again is nothing new; another one is a switch.
	do(t, mux, "POST", "/select-tenant", url.Values{"tenant": {"t2"}}, c)
	do(t, mux, "POST", "/select-tenant", url.Values{"tenant": {"t1"}}, c)
	all, err = st.ListLoginEvents(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	// Both lines may carry the same second: found by what they are, not by
	// their order.
	var signIn, switched store.LoginEvent
	for _, e := range all {
		if e.Method == store.LoginMethodTenant {
			switched = e
		} else {
			signIn = e
		}
	}
	if len(all) != 2 || switched.TenantID != "t1" || signIn.TenantID != "t2" {
		t.Fatalf("after a switch: %+v", all)
	}

	for tenant, want := range map[string]int{"t1": 1, "t2": 1, "t3": 0} {
		got, err := st.ListTenantLoginEvents(ctx, "u1", tenant)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != want {
			t.Errorf("tenant %s reads %d lines, want %d: %+v", tenant, len(got), want, got)
		}
	}

	// The person's own page: the sign-in, not the switch.
	page := bodyString(do(t, mux, "GET", "/profile/history", nil, c))
	if strings.Count(page, `class="lh-method"`) != 1 {
		t.Fatalf("the profile history lists the switch as a sign-in:\n%s", page)
	}
}
