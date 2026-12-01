package store

import (
	"fmt"
	"testing"
)

// Deleting a tenant deletes, in the same transaction, the rows that carry its
// id with no foreign key to cascade them: sessions, tenant-scoped API tokens,
// schedules and their history, notifications and their readers, OIDC codes
// and refresh tokens. Another tenant's rows stay, and the sign-in history
// keeps its lines without the tenant's id.
func TestDeletingATenantTakesItsUnboundRows(t *testing.T) {
	st := openTemp(t)
	ctx := t.Context()
	if err := st.CreateUser(ctx, User{ID: "u1", Username: "alice", PasswordHash: "h", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t2"} {
		if err := st.SaveTenant(ctx, Tenant{ID: id, Name: "tenant-" + id, Enabled: true}); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			`INSERT INTO sessions (token_hash, user_id, tenant_id, expires_at) VALUES ('s-` + id + `', 'u1', '` + id + `', 9999999999)`,
			`INSERT INTO api_tokens (id, user_id, token_hash, tenant_id) VALUES ('k-` + id + `', 'u1', 'h-` + id + `', '` + id + `')`,
			`INSERT INTO schedules (id, route_id, tenant_id) VALUES ('sc-` + id + `', 'r1', '` + id + `')`,
			`INSERT INTO schedule_runs (id, schedule_id) VALUES ('run-` + id + `', 'sc-` + id + `')`,
			`INSERT INTO notifications (id, tenant_id) VALUES ('n-` + id + `', '` + id + `')`,
			`INSERT INTO notification_recipients (notification_id, user_id) VALUES ('n-` + id + `', 'u1')`,
			`INSERT INTO oidc_codes (code_hash, tenant_id) VALUES ('c-` + id + `', '` + id + `')`,
			`INSERT INTO oidc_refresh (token_hash, tenant_id) VALUES ('r-` + id + `', '` + id + `')`,
		} {
			if _, err := st.db.ExecContext(ctx, q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		if err := st.AddLoginEvent(ctx, LoginEvent{ID: "e-" + id, Method: "password", At: 1, TenantID: id}, "u1"); err != nil {
			t.Fatal(err)
		}
	}

	if gone, err := st.DeleteTenant(ctx, "t1"); err != nil || !gone {
		t.Fatalf("delete = %v, %v", gone, err)
	}

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := st.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	for _, table := range []string{"sessions", "api_tokens", "schedules", "notifications", "oidc_codes", "oidc_refresh"} {
		for tenant, want := range map[string]int{"t1": 0, "t2": 1} {
			if got := count(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE tenant_id = ?`, table), tenant); got != want {
				t.Errorf("%s of %s: %d rows, want %d", table, tenant, got, want)
			}
		}
	}
	for run, want := range map[string]int{"run-t1": 0, "run-t2": 1} {
		if got := count(`SELECT COUNT(*) FROM schedule_runs WHERE id = ?`, run); got != want {
			t.Errorf("schedule run %s: %d, want %d", run, got, want)
		}
	}
	for n, want := range map[string]int{"n-t1": 0, "n-t2": 1} {
		if got := count(`SELECT COUNT(*) FROM notification_recipients WHERE notification_id = ?`, n); got != want {
			t.Errorf("readers of %s: %d, want %d", n, got, want)
		}
	}
	events, err := st.ListLoginEvents(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	tenants := map[string]string{}
	for _, e := range events {
		tenants[e.ID] = e.TenantID
	}
	if len(events) != 2 || tenants["e-t1"] != "" || tenants["e-t2"] != "t2" {
		t.Fatalf("sign-in history after the delete: %+v", events)
	}
}
