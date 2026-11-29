package store

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// pushFixture is a notification pushed to two devices of bob and one of
// alice, in acme.
func pushFixture(t *testing.T) (*Store, context.Context) {
	t.Helper()
	st, ctx := openPairings(t), context.Background()
	for _, p := range []MobilePairing{
		{ID: "p1", UserID: "bob", TenantID: "acme", Platform: "ios", PushToken: "tok-bob-1", State: MobileActive},
		{ID: "p2", UserID: "bob", TenantID: "", Platform: "android", PushToken: "tok-bob-2", State: MobileActive},
		{ID: "p3", UserID: "alice", TenantID: "acme", Platform: "ios", PushToken: "tok-alice", State: MobileActive},
		// Not reachable: no token, pending, another tenant.
		{ID: "p4", UserID: "bob", TenantID: "acme", Platform: "ios", State: MobileActive},
		{ID: "p5", UserID: "bob", TenantID: "acme", Platform: "ios", PushToken: "tok-pending", State: MobilePending},
		{ID: "p6", UserID: "bob", TenantID: "other", Platform: "ios", PushToken: "tok-other", State: MobileActive},
	} {
		p.PublicKey = "pk"
		if err := st.CreateMobilePairing(ctx, p, bytes.Repeat([]byte{1}, 32)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := st.CreateNotification(ctx, Notification{ID: "n1", TenantID: "acme", Title: Localized{"": "Hi"},
		Channels: []string{ChannelWeb, ChannelMobile}, MobileURL: "/m/1", ExpiresAt: 9e9}, []string{"bob", "alice"}); err != nil {
		t.Fatal(err)
	}
	return st, ctx
}

func TestTheDevicesAPushReachesAreTheActiveOnesWithAToken(t *testing.T) {
	st, ctx := pushFixture(t)
	got, err := st.PushPairings(ctx, "acme", []string{"bob"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range got {
		ids = append(ids, p.ID)
	}
	if strings.Join(ids, ",") != "p1,p2" {
		t.Fatalf("bob's devices in acme: want p1,p2 (active, a token, acme or no tenant), got %v", ids)
	}
	n, err := st.GetNotification(ctx, "n1")
	if err != nil || !n.OnWeb() || !n.OnMobile() || n.MobileURL != "/m/1" {
		t.Fatalf("channels and mobile link stored: %+v %v", n, err)
	}
}

func TestAWebNotificationReadsAsBefore(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	if _, _, err := st.CreateNotification(ctx, Notification{ID: "w", TenantID: "acme", Title: Localized{"": "Hi"},
		ExpiresAt: 9e9}, []string{"bob"}); err != nil {
		t.Fatal(err)
	}
	var stored string
	_ = st.db.QueryRowContext(ctx, `SELECT channels FROM notifications WHERE id = 'w'`).Scan(&stored)
	n, _ := st.GetNotification(ctx, "w")
	if stored != "" || !n.OnWeb() || n.OnMobile() || len(n.Channels) != 1 {
		t.Fatalf("a web notification is stored as before (%q) and reads as the web: %v", stored, n.Channels)
	}
}

func TestThePushQueueClaimsOnceSettlesAndRecovers(t *testing.T) {
	st, ctx := pushFixture(t)
	targets := []PushTarget{{"p1", "bob"}, {"p2", "bob"}, {"p3", "alice"}}
	if err := st.QueuePushes(ctx, "n1", PushShow, targets, 100, 1000); err != nil {
		t.Fatal(err)
	}
	// Queued again: nothing doubles.
	if err := st.QueuePushes(ctx, "n1", PushShow, targets, 100, 1000); err != nil {
		t.Fatal(err)
	}
	got, err := st.ClaimPushes(ctx, "node-a", 100, 60, 2)
	if err != nil || len(got) != 2 {
		t.Fatalf("a batch is bounded by its limit: %v %v", got, err)
	}
	again, _ := st.ClaimPushes(ctx, "node-b", 100, 60, 10)
	if len(again) != 1 || again[0].PairingID != "p3" {
		t.Fatalf("what a node claimed is not claimed again: %+v", again)
	}
	if err := st.SettlePush(ctx, "node-a", got[0], PushAccepted, "", 0); err != nil {
		t.Fatal(err)
	}
	// Another node settles nothing it did not claim.
	_ = st.SettlePush(ctx, "node-b", got[1], PushAccepted, "", 0)
	if err := st.SettlePush(ctx, "node-a", got[1], PushPending, "retry", 200); err != nil {
		t.Fatal(err)
	}
	if done, _ := st.PushDone(ctx, "n1", 100); done {
		t.Fatal("not done while pushes are still to send")
	}
	// node-b stopped with p3: put back once its lease is past.
	if n, _ := st.RecoverLostPushes(ctx, 161); n != 1 {
		t.Fatalf("one lost push to put back, got %d", n)
	}
	due, _ := st.ClaimPushes(ctx, "node-a", 161, 60, 10)
	if len(due) != 1 || due[0].PairingID != "p3" {
		t.Fatalf("at 161 only p3 is due (p2 waits until 200): %+v", due)
	}
	_ = st.SettlePush(ctx, "node-a", due[0], PushGone, "gone", 0)
	due, _ = st.ClaimPushes(ctx, "node-a", 200, 60, 10)
	if len(due) != 1 || due[0].Attempts != 1 {
		t.Fatalf("p2 comes due again with its attempt counted: %+v", due)
	}
	_ = st.SettlePush(ctx, "node-a", due[0], PushFailed, "BadDeviceToken", 0)
	counts, err := st.PushCounts(ctx, []string{"n1"})
	if err != nil {
		t.Fatal(err)
	}
	if c := counts["n1"]; c[PushAccepted] != 1 || c[PushGone] != 1 || c[PushFailed] != 1 {
		t.Fatalf("counts by state: %v", c)
	}
	codes, _ := st.PushFailureCodes(ctx, "n1")
	if codes["BadDeviceToken"] != 1 {
		t.Fatalf("failure codes: %v", codes)
	}
	if done, _ := st.PushDone(ctx, "n1", 300); !done {
		t.Fatal("done once nothing is left to send")
	}
	if done, _ := st.PushDone(ctx, "n1", 301); done {
		t.Fatal("reported once only")
	}
}

func TestAWithdrawalCancelsWhatWaitsAndWithdrawsWhatShowed(t *testing.T) {
	st, ctx := pushFixture(t)
	_ = st.QueuePushes(ctx, "n1", PushShow, []PushTarget{{"p1", "bob"}, {"p3", "alice"}}, 100, 1000)
	got, _ := st.ClaimPushes(ctx, "node", 100, 60, 1)
	_ = st.SettlePush(ctx, "node", got[0], PushAccepted, "", 0)
	n, err := st.WithdrawPushes(ctx, "n1", 110, 1000)
	if err != nil || n != 1 {
		t.Fatalf("one device showed it: one withdrawal, got %d %v", n, err)
	}
	due, _ := st.ClaimPushes(ctx, "node", 110, 60, 10)
	if len(due) != 1 || due[0].Kind != PushWithdraw || due[0].PairingID != got[0].PairingID {
		t.Fatalf("the withdrawal goes to the device that showed it, nothing else is due: %+v", due)
	}
	counts, _ := st.PushCounts(ctx, []string{"n1"})
	if c := counts["n1"]; c[PushAccepted] != 1 || c[PushCancelled] != 1 || c[PushPending] != 0 {
		t.Fatalf("what waited is cancelled, and withdrawals are not counted as shown: %v", c)
	}
}

func TestADeadTokenIsDroppedOnlyIfStillTheOne(t *testing.T) {
	st, ctx := pushFixture(t)
	_ = st.SetMobilePushToken(ctx, "p1", "tok-fresh", "production")
	_ = st.DropPushToken(ctx, "p1", "tok-bob-1")
	if p, _ := st.GetMobilePairing(ctx, "p1"); p.PushToken != "tok-fresh" {
		t.Fatalf("a token renewed meanwhile is kept, got %q", p.PushToken)
	}
	_ = st.DropPushToken(ctx, "p1", "tok-fresh")
	if p, _ := st.GetMobilePairing(ctx, "p1"); p.PushToken != "" || p.Notifications {
		t.Fatalf("a dead token is forgotten: %+v", p)
	}
}

func TestThePushInstanceKeyIsMadeOnceAndSealed(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	k1, err := st.EnsurePushInstanceKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := st.EnsurePushInstanceKey(ctx)
	if err != nil || !bytes.Equal(k1, k2) {
		t.Fatalf("the instance key is made once: %v", err)
	}
	var stored string
	if err := st.GetSetting(ctx, SettingPushInstanceKey, &stored); err != nil || !strings.HasPrefix(stored, sealedSetting) {
		t.Fatalf("the instance key is stored sealed: %v %.20q", err, stored)
	}
}

func TestTheRelayAddressIsAnHTTPSOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"":                           "",
		" https://push.example.com/": "https://push.example.com",
		"https://push.example.com":   "https://push.example.com",
		"http://push.example.com":    "!",
		"https://push.example.com/x": "!",
		"push.example.com":           "!",
	} {
		got, err := cleanRelay(in)
		if want == "!" {
			if err == nil {
				t.Errorf("%q: refused, got %q", in, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q: want %q, got %q %v", in, want, got, err)
		}
	}
}

func TestAnEmptyRelayIsSoftwaritys(t *testing.T) {
	if got := (MobileConfig{}).RelayAddress(); got != "https://push.softwarity.io" {
		t.Fatalf("an empty setting pushes through Softwarity's relay, got %q", got)
	}
	if got := (MobileConfig{Relay: "https://relay.example.com"}).RelayAddress(); got != "https://relay.example.com" {
		t.Fatalf("the setting overrides it, got %q", got)
	}
}
