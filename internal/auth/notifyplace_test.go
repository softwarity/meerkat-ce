package auth

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/softwarity/meerkat/internal/store"
)

// TestNotifyPlaceIsTheBuiltInPage: everything about the notifications leads
// to the page the gateway serves (NOTIF-05). A catalogue stored when the
// portal could name a page of the integrator's still reads, and leads there
// too.
func TestNotifyPlaceIsTheBuiltInPage(t *testing.T) {
	_, sm, st := mfaSetup(t)
	ctx := context.Background()
	h := New(st, sm)
	if err := st.SaveRoute(ctx, uiRoute("app", 1, true, "readers")); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingPortal, store.PortalConfig{Mode: store.PortalModePortal,
		RetiredNotifyPage: json.RawMessage(`{"routeId":"app","path":"/#/inbox"}`)}); err != nil {
		t.Fatal(err)
	}
	if p := h.NotifyPlace(ctx); p.Page != NotificationsPagePath {
		t.Fatalf("the built-in page, whatever was stored: %+v", p)
	}
	if got := st.Portal(ctx).RetiredNotifyPage; got != nil {
		t.Fatalf("the retired page is still read: %s", got)
	}
}
