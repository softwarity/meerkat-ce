package store

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func TestOneRefSentTwiceAtOnceIsOneNotification(t *testing.T) {
	st, ctx := openPairings(t), t.Context()
	var created atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			_, existed, err := st.CreateNotification(ctx, Notification{ID: fmt.Sprintf("n%d", i), TenantID: "acme",
				Sender: "svc", Ref: "order-7", Title: Localized{"": "Hi"}, ExpiresAt: 9e9}, []string{"bob"})
			if err != nil {
				t.Error(err)
				return
			}
			if !existed {
				created.Add(1)
			}
		})
	}
	wg.Wait()
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE sender = 'svc' AND ref = 'order-7'`).
		Scan(&n); err != nil || n != 1 || created.Load() != 1 {
		t.Fatalf("one notification for one ref: %d stored, %d created (%v)", n, created.Load(), err)
	}
}

// Hundreds of readers are written a few hundred at a time, each row its own.
func TestHundredsOfReadersAreQueuedInBatches(t *testing.T) {
	st, ctx := openPairings(t), t.Context()
	var users []string
	for i := range 450 {
		users = append(users, fmt.Sprintf("u%03d", i))
	}
	if _, _, err := st.CreateNotification(ctx, Notification{ID: "n1", TenantID: "acme", Title: Localized{"": "Hi"},
		ExpiresAt: 9e9}, users); err != nil {
		t.Fatal(err)
	}
	if err := st.QueueMails(ctx, "n1", users[:449], 100, 200, func(u string) string { return "m." + u }); err != nil {
		t.Fatal(err)
	}
	rows, err := st.db.QueryContext(ctx, `SELECT user_id, mail_state, mail_id, mail_next_at, mail_deadline
		FROM notification_recipients WHERE notification_id = 'n1' ORDER BY user_id`)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for rows.Next() {
		var u, state, id string
		var next, deadline int64
		if err := rows.Scan(&u, &state, &id, &next, &deadline); err != nil {
			t.Fatal(err)
		}
		switch {
		case u == "u449" && state == "":
		case u != "u449" && state == MailPending && id == "m."+u && next == 100 && deadline == 200:
		default:
			t.Fatalf("%s: %q %q %d %d", u, state, id, next, deadline)
		}
		seen++
	}
	_ = rows.Close()
	if seen != 450 {
		t.Fatalf("450 readers, got %d", seen)
	}
	// Queued again, a mail already queued is left as it is.
	if err := st.QueueMails(ctx, "n1", users[:1], 300, 400, func(string) string { return "other" }); err != nil {
		t.Fatal(err)
	}
	var id string
	_ = st.db.QueryRowContext(ctx, `SELECT mail_id FROM notification_recipients WHERE user_id = 'u000'`).Scan(&id)
	if id != "m.u000" {
		t.Fatalf("a mail queued is kept: %q", id)
	}

	var targets []PushTarget
	for _, u := range users {
		targets = append(targets, PushTarget{PairingID: "p-" + u, UserID: u})
	}
	if err := st.QueuePushes(ctx, "n1", PushShow, targets, 100, 200); err != nil {
		t.Fatal(err)
	}
	if err := st.QueuePushes(ctx, "n1", PushShow, targets[:250], 300, 400); err != nil {
		t.Fatal(err)
	}
	var pushes, first int
	_ = st.db.QueryRowContext(ctx, `SELECT COUNT(*), SUM(CASE WHEN next_at = 100 THEN 1 ELSE 0 END)
		FROM notification_pushes WHERE notification_id = 'n1'`).Scan(&pushes, &first)
	if pushes != 450 || first != 450 {
		t.Fatalf("one push per device, the first kept: %d rows, %d as first queued", pushes, first)
	}
}

func TestADigestIsQueuedWholeAndSettledWhole(t *testing.T) {
	st, ctx := openPairings(t), t.Context()
	var ids []string
	for i := range 5 {
		id := fmt.Sprintf("n%d", i)
		ids = append(ids, id)
		if _, _, err := st.CreateNotification(ctx, Notification{ID: id, TenantID: "acme", Title: Localized{"": "Hi"},
			ExpiresAt: 9e9}, []string{"bob"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.QueueDigest(ctx, "bob", ids, "d1", "msg", 100, 200); err != nil {
		t.Fatal(err)
	}
	got, err := st.DigestRows(ctx, "bob", "d1")
	if err != nil || len(got) != 5 || got[0] != "n0" {
		t.Fatalf("the row that sends first, then the four inside: %v %v", got, err)
	}
	state := func(id string) (s string, code int, reply string) {
		_ = st.db.QueryRowContext(ctx, `SELECT mail_state, mail_code, mail_error FROM notification_recipients
			WHERE notification_id = ? AND user_id = 'bob'`, id).Scan(&s, &code, &reply)
		return s, code, reply
	}
	if s, _, _ := state("n0"); s != MailPending {
		t.Fatalf("n0 sends the digest: %s", s)
	}
	if s, _, _ := state("n3"); s != MailDigest {
		t.Fatalf("n3 waits inside it: %s", s)
	}
	// n0 sends; n1 and n2 were in the mail, n3 and n4 had ended meanwhile.
	if err := st.SettleDigest(ctx, "bob", "d1", []string{"n1", "n2"}, MailAccepted, 250, "ok"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"n0": MailPending, "n1": MailAccepted, "n2": MailAccepted,
		"n3": MailCancelled, "n4": MailCancelled} {
		s, code, reply := state(id)
		if s != want || (want == MailAccepted && (code != 250 || reply != "ok")) || (want == MailCancelled && (code != 0 || reply != "")) {
			t.Fatalf("%s: want %s, got %s %d %q", id, want, s, code, reply)
		}
	}
}
