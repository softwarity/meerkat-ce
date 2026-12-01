package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
)

// An admin token of reduced perimeter (read-only, schedules, notifications)
// opens the admin API for that perimeter alone: posing an identity on the
// data plane or walking through maintenance is in none of them. Only a person
// signed in, or a token whose perimeter is full, may.
func TestAReducedAdminTokenNeitherSimulatesNorBypassesMaintenance(t *testing.T) {
	rt, st, _ := maintainable(t)
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "root", Username: "root", PasswordHash: "x", Enabled: true, Root: true}); err != nil {
		t.Fatal(err)
	}
	rt.AdminSessions = session.NewManager(st, session.ForAdminPlane())
	mint := func(scope string) string {
		plain := "mk_admin-" + scope
		sum := sha256.Sum256([]byte(plain))
		if err := st.AddAPIToken(ctx, store.NewToken{
			ID: "tok-" + scope, UserID: "root", Name: scope, TokenHash: hex.EncodeToString(sum[:]),
			Prefix: plain[:10], Plane: store.PlaneAdmin, Scope: scope,
		}); err != nil {
			t.Fatal(err)
		}
		return plain
	}
	for scope, want := range map[string]bool{
		store.ScopeFull:          true,
		store.ScopeReadOnly:      false,
		store.ScopeSchedules:     false,
		store.ScopeNotifications: false,
	} {
		tok := mint(scope)
		req := httptest.NewRequest("GET", "http://gw/x", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		if _, _, ok := rt.simulationActor(req); ok != want {
			t.Errorf("%s token: may simulate = %v, want %v", scope, ok, want)
		}
		if _, ok := rt.maintenanceActor(req); ok != want {
			t.Errorf("%s token: may bypass maintenance = %v, want %v", scope, ok, want)
		}
	}
}
