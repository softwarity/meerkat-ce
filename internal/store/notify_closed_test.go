package store

import (
	"context"
	"testing"
	"time"
)

// Closing is the reader's one way to put a notification away. A row 1.27.0
// deleted for good (deleted_at) stays out of the Closed list, and is not
// reopened: that release gave its reader no way back.
func TestWhat127DeletedStaysClosed(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	now := time.Now().Unix()
	for _, id := range []string{"kept", "gone"} {
		if _, _, err := s.CreateNotification(ctx, Notification{ID: id, TenantID: DefaultTenantID, Sender: "svc",
			Title: Localized{"": id}, Level: "info", ExpiresAt: now + 3600}, []string{"u1"}); err != nil {
			t.Fatal(err)
		}
		if err := s.CloseReceived(ctx, "u1", id); err != nil {
			t.Fatalf("close %s: %v", id, err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE notification_recipients SET deleted_at = ? WHERE notification_id = ?`,
		now, "gone"); err != nil {
		t.Fatal(err)
	}
	closed, err := s.ReceivedNotifications(ctx, "u1", ReceivedFilter{Closed: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0].ID != "kept" {
		t.Fatalf("the Closed list holds %+v, want only kept", closed)
	}
	if err := s.ReopenReceived(ctx, "u1", "gone"); err != ErrNotificationNotFound {
		t.Fatalf("reopening what 1.27.0 deleted: %v, want not found", err)
	}
	if err := s.ReopenReceived(ctx, "u1", "kept"); err != nil {
		t.Fatalf("reopening what was closed: %v", err)
	}
}
