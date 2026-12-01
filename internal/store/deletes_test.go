package store

import (
	"testing"
)

// A delete of several statements is all or nothing: when what hangs on the row
// cannot be removed, the row stays. Simulated by taking away the table the
// second statement writes to.
func TestATenantWhoseDevicesCannotBeForgottenIsNotDeleted(t *testing.T) {
	st := openTemp(t)
	ctx := t.Context()
	if err := st.SaveTenant(ctx, Tenant{ID: "t1", Name: "acme", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TABLE mobile_pairing_tokens`); err != nil {
		t.Fatal(err)
	}
	if gone, err := st.DeleteTenant(ctx, "t1"); err == nil || gone {
		t.Fatalf("delete = %v, %v; want a failure", gone, err)
	}
	if _, err := st.GetTenant(ctx, "t1"); err != nil {
		t.Fatalf("the tenant went without its devices: %v", err)
	}
}

func TestAUserWhoseDevicesCannotBeForgottenIsNotDeleted(t *testing.T) {
	st := openTemp(t)
	ctx := t.Context()
	if err := st.CreateUser(ctx, User{ID: "u1", Username: "alice", PasswordHash: "h", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TABLE mobile_pairing_tokens`); err != nil {
		t.Fatal(err)
	}
	if gone, err := st.DeleteUser(ctx, "u1"); err == nil || gone {
		t.Fatalf("delete = %v, %v; want a failure", gone, err)
	}
	if _, err := st.GetUserByID(ctx, "u1"); err != nil {
		t.Fatalf("the user went without their devices: %v", err)
	}
}

func TestAScheduleWhoseHistoryCannotBeDroppedIsNotDeleted(t *testing.T) {
	st, ctx := scheduleStore(t)
	if err := st.CreateSchedule(ctx, aSchedule("s1")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TABLE schedule_runs`); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteSchedule(ctx, "s1"); err == nil {
		t.Fatal("the delete succeeded without its history")
	}
	if _, err := st.GetSchedule(ctx, "s1"); err != nil {
		t.Fatalf("the schedule went without its history: %v", err)
	}
}

// And the ordinary case: everything goes.
func TestDeletesStillDelete(t *testing.T) {
	st := openTemp(t)
	ctx := t.Context()
	if err := st.SaveTenant(ctx, Tenant{ID: "t1", Name: "acme", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, User{ID: "u1", Username: "alice", PasswordHash: "h", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveMembership(ctx, Membership{UserID: "u1", TenantID: "t1", Type: MemberUser, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if gone, err := st.DeleteMembership(ctx, "u1", "t1"); err != nil || !gone {
		t.Fatalf("delete membership = %v, %v", gone, err)
	}
	if gone, err := st.DeleteMembership(ctx, "u1", "t1"); err != nil || gone {
		t.Fatalf("delete membership again = %v, %v; want false, nil", gone, err)
	}
	if gone, err := st.DeleteTenant(ctx, "t1"); err != nil || !gone {
		t.Fatalf("delete tenant = %v, %v", gone, err)
	}
	if gone, err := st.DeleteUser(ctx, "u1"); err != nil || !gone {
		t.Fatalf("delete user = %v, %v", gone, err)
	}
	if gone, err := st.DeleteUser(ctx, "u1"); err != nil || gone {
		t.Fatalf("delete user again = %v, %v; want false, nil", gone, err)
	}
}
