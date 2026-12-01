package store

import (
	"context"
	"testing"
)

// The indexes the store's frequent questions need, on both databases: without
// them a user's sessions, a broadcast's notifications or a token's refresh
// tokens are found by reading the whole table.
func TestTheLookupIndexesExist(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	query := `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`
	if st.db.dialect == dialectPostgres {
		query = `SELECT COUNT(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?`
	}
	for _, name := range []string{
		"idx_sessions_user",
		"idx_notifications_broadcast",
		"idx_notifications_tenant_created",
		"idx_config_points_digest",
		"idx_oauth_refresh_token",
	} {
		var n int
		if err := st.db.QueryRowContext(ctx, query, name).Scan(&n); err != nil {
			t.Fatalf("look for %s: %v", name, err)
		}
		if n != 1 {
			t.Errorf("index %s is missing", name)
		}
	}
}
