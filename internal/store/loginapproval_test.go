package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
)

func TestASignInApprovalIsAnsweredOnceAndSpentOnceByItsSession(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	a := LoginApproval{ID: "la1", UserID: "bob", SessionID: "s1", Number: "42", Browser: "Chrome, macOS",
		IP: "203.0.113.7", ExpiresAt: 220}
	if closed, err := st.OpenLoginApproval(ctx, a, 100); err != nil || len(closed) != 0 {
		t.Fatalf("open: %v %v", closed, err)
	}
	got, err := st.PendingLoginApproval(ctx, "bob", 110)
	if err != nil || got.ID != "la1" || got.Number != "42" || got.State != ApprovalPending {
		t.Fatalf("pending: %+v %v", got, err)
	}
	if ok, _ := st.SpendLoginApproval(ctx, "la1", "s1", 120); ok {
		t.Fatal("a request not approved is not spent")
	}
	if err := st.AnswerLoginApproval(ctx, "la1", ApprovalApproved, "mp1", 130); err != nil {
		t.Fatal(err)
	}
	if err := st.AnswerLoginApproval(ctx, "la1", ApprovalDenied, "mp2", 131); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("the first answer wins, got %v", err)
	}
	if ok, _ := st.SpendLoginApproval(ctx, "la1", "s2", 140); ok {
		t.Fatal("another session does not spend it")
	}
	if ok, _ := st.SpendLoginApproval(ctx, "la1", "s1", 140); !ok {
		t.Fatal("its session spends it")
	}
	if ok, _ := st.SpendLoginApproval(ctx, "la1", "s1", 141); ok {
		t.Fatal("once")
	}
	got, _ = st.GetLoginApproval(ctx, "la1")
	if got.State != ApprovalUsed || got.PairingID != "mp1" {
		t.Fatalf("used, by the device that answered: %+v", got)
	}
}

func TestANewSignInReplacesTheOneWaitingAndNothingIsAnsweredLate(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	_, _ = st.OpenLoginApproval(ctx, LoginApproval{ID: "la1", UserID: "bob", SessionID: "s1", Number: "11", ExpiresAt: 220}, 100)
	closed, err := st.OpenLoginApproval(ctx, LoginApproval{ID: "la2", UserID: "bob", SessionID: "s2", Number: "22", ExpiresAt: 330}, 210)
	if err != nil || !slices.Equal(closed, []string{"la1"}) {
		t.Fatalf("the one waiting is closed: %v %v", closed, err)
	}
	if got, _ := st.GetLoginApproval(ctx, "la1"); got.State != ApprovalReplaced {
		t.Fatalf("replaced: %s", got.State)
	}
	if err := st.AnswerLoginApproval(ctx, "la1", ApprovalApproved, "mp1", 215); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("a replaced request takes no answer, got %v", err)
	}
	if err := st.AnswerLoginApproval(ctx, "la2", ApprovalApproved, "mp1", 331); !errors.Is(err, ErrApprovalNotPending) {
		t.Fatalf("nor one past its time, got %v", err)
	}
	if _, err := st.PendingLoginApproval(ctx, "bob", 331); err == nil {
		t.Fatal("past its time, nothing is waiting")
	}
	if ok, _ := st.CloseLoginApproval(ctx, "la2", "s2", ApprovalExpired, 331); !ok {
		t.Fatal("expired once")
	}
	if ok, _ := st.CloseLoginApproval(ctx, "la2", "s2", ApprovalExpired, 332); ok {
		t.Fatal("and only once")
	}
	// A day later the upkeep sweeps the old ones.
	_, _ = st.OpenLoginApproval(ctx, LoginApproval{ID: "la3", UserID: "bob", SessionID: "s3", Number: "33", ExpiresAt: 100000}, 99000)
	if _, err := st.GetLoginApproval(ctx, "la1"); err != nil {
		t.Fatal("a new request sweeps nothing: the upkeep does")
	}
	if n, err := st.PurgeLoginApprovals(ctx, 99000); err != nil || n != 2 {
		t.Fatalf("the two of a day ago are swept: %d %v", n, err)
	}
	if _, err := st.GetLoginApproval(ctx, "la1"); err == nil {
		t.Fatal("a day later, a closed request is gone")
	}
	if _, err := st.GetLoginApproval(ctx, "la3"); err != nil {
		t.Fatal("the latest stays")
	}
}

func TestSignInsAtOnceLeaveOneRequestPending(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if _, err := st.OpenLoginApproval(ctx, LoginApproval{ID: fmt.Sprintf("la%d", i), UserID: "bob",
				SessionID: "s", Number: "10", ExpiresAt: 1000}, 100); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM login_approvals WHERE user_id = 'bob' AND state = ?`,
		ApprovalPending).Scan(&n); err != nil || n != 1 {
		t.Fatalf("one request pending, got %d (%v)", n, err)
	}
}

func TestRefusalsInARowAreCountedUntilAnApproval(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	answer := func(id, state string, at int64) {
		t.Helper()
		if _, err := st.OpenLoginApproval(ctx, LoginApproval{ID: id, UserID: "bob", SessionID: "s", Number: "10", ExpiresAt: at + 100}, at); err != nil {
			t.Fatal(err)
		}
		if err := st.AnswerLoginApproval(ctx, id, state, "mp1", at+1); err != nil {
			t.Fatal(err)
		}
	}
	answer("a1", ApprovalDenied, 100)
	answer("a2", ApprovalApproved, 200)
	answer("a3", ApprovalWrong, 300)
	answer("a4", ApprovalDenied, 400)
	n, last, err := st.LoginApprovalStrikes(ctx, "bob", 3)
	if err != nil || n != 2 || last != 401 {
		t.Fatalf("two in a row since the approval, the latest at 401: %d %d %v", n, last, err)
	}
	answer("a5", ApprovalWrong, 500)
	if n, last, _ := st.LoginApprovalStrikes(ctx, "bob", 3); n != 3 || last != 501 {
		t.Fatalf("three: %d %d", n, last)
	}
	// Replaced and withdrawn requests are no refusals.
	_, _ = st.OpenLoginApproval(ctx, LoginApproval{ID: "a6", UserID: "bob", SessionID: "s", Number: "10", ExpiresAt: 700}, 600)
	_, _ = st.OpenLoginApproval(ctx, LoginApproval{ID: "a7", UserID: "bob", SessionID: "s", Number: "10", ExpiresAt: 800}, 650)
	if ok, _ := st.CloseLoginApproval(ctx, "a7", "s", ApprovalWithdrawn, 660); !ok {
		t.Fatal("withdrawn by its browser")
	}
	if n, _, _ := st.LoginApprovalStrikes(ctx, "bob", 3); n != 3 {
		t.Fatalf("still three: %d", n)
	}
}

func TestOnlyTheDevicesWithAnApprovalKeyApprove(t *testing.T) {
	st, ctx := openPairings(t), context.Background()
	for _, id := range []string{"mp1", "mp2"} {
		if err := st.CreateMobilePairing(ctx, MobilePairing{ID: id, UserID: "bob", TenantID: "t1", Platform: "ios",
			Format: "phone", PublicKey: "k", State: MobileActive, CreatedAt: 1}, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateMobilePairing(ctx, MobilePairing{ID: "mp3", UserID: "bob", PublicKey: "k", State: MobilePending,
		ExpiresAt: 99}, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMobileApprovalKey(ctx, "mp3", "a"); err == nil {
		t.Fatal("a pending pairing takes no approval key")
	}
	if err := st.SetMobileApprovalKey(ctx, "mp2", "approval"); err != nil {
		t.Fatal(err)
	}
	list, err := st.ApprovalPairings(ctx, "bob")
	if err != nil || len(list) != 1 || list[0].ID != "mp2" || !list[0].Approves || list[0].ApprovalKey != "approval" {
		t.Fatalf("mp2 alone approves: %+v %v", list, err)
	}
	_ = st.SetMobileApprovalKey(ctx, "mp2", "")
	if list, _ := st.ApprovalPairings(ctx, "bob"); len(list) != 0 {
		t.Fatalf("turned off: %+v", list)
	}
}
