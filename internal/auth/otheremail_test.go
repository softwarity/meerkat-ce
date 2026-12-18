package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/softwarity/meerkat/internal/idp"
	"github.com/softwarity/meerkat/internal/store"
)

var confirmAddressLink = regexp.MustCompile(`/confirm-address\?token=[A-Za-z0-9_-]+`)

func twoAccounts(t *testing.T, st *store.Store) {
	t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("pass-1234-x"), bcrypt.MinCost)
	for _, u := range []store.User{
		{ID: "alice", Username: "alice", PasswordHash: string(hash), Email: "alice@work.example", Enabled: true, EmailVerified: true},
		{ID: "bob", Username: "bob", PasswordHash: string(hash), Email: "bob@work.example", Enabled: true, EmailVerified: true},
	} {
		if err := st.CreateUser(context.Background(), u); err != nil {
			t.Fatal(err)
		}
	}
}

// The person adds an address from their profile (AUTH-26): the password is
// asked, nothing is held until a link mailed TO the address comes back, the
// account's own address is told, and the link only works signed in to the
// account that asked.
func TestAnAddressAddedFromTheProfileIsProvedFirst(t *testing.T) {
	mux, _, st, box := registerSetupTLS(t)
	ctx := context.Background()
	twoAccounts(t, st)
	alice := sessionCookieOf(do(t, mux, "POST", "/login", url.Values{"username": {"alice"}, "password": {"pass-1234-x"}}, nil))
	bob := sessionCookieOf(do(t, mux, "POST", "/login", url.Values{"username": {"bob"}, "password": {"pass-1234-x"}}, nil))

	// Without the password, nothing.
	res := do(t, mux, "POST", "/profile/emails", url.Values{"email": {"alice@home.example"}, "current": {"wrong"}}, alice)
	if res.Code != http.StatusUnprocessableEntity || len(box.forRecipient("alice@home.example")) != 0 {
		t.Fatalf("a wrong password: %d, %d mail(s)", res.Code, len(box.forRecipient("alice@home.example")))
	}

	res = do(t, mux, "POST", "/profile/emails", url.Values{"email": {"Alice@Home.example"}, "current": {"pass-1234-x"}}, alice)
	if res.Code != http.StatusOK || !strings.Contains(bodyString(res), "alice@home.example") {
		t.Fatalf("the request does not say where the confirmation went: %d", res.Code)
	}
	if _, _, _, err := st.EmailHolder(ctx, "alice@home.example"); err == nil {
		t.Fatal("the address was held before being proved")
	}
	if n := len(box.forRecipient("alice@work.example")); n != 1 {
		t.Fatalf("the account's own address was told %d time(s)", n)
	}
	sent := box.forRecipient("alice@home.example")
	if len(sent) != 1 {
		t.Fatalf("mails to the new address: %d", len(sent))
	}
	link := confirmAddressLink.FindString(sent[0].Text)
	if link == "" {
		t.Fatalf("no confirmation link in %q", sent[0].Text)
	}

	// Nobody signed in: sign in first, and come back.
	if r := do(t, mux, "GET", link, nil, nil); r.Code != http.StatusSeeOther || !strings.HasPrefix(r.Header().Get("Location"), "/login?next=") {
		t.Fatalf("the link without a session: %d %q", r.Code, r.Header().Get("Location"))
	}
	// Another account: not theirs, and the link is left for its owner.
	if r := do(t, mux, "GET", link, nil, bob); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("the link opened by another account: %d", r.Code)
	}
	if _, _, _, err := st.EmailHolder(ctx, "alice@home.example"); err == nil {
		t.Fatal("another account confirmed the address")
	}
	done := do(t, mux, "GET", link, nil, alice)
	if done.Code != http.StatusSeeOther || done.Header().Get("Location") != "/profile?email=confirmed" {
		t.Fatalf("confirm: %d %q", done.Code, done.Header().Get("Location"))
	}
	uid, own, confirmed, err := st.EmailHolder(ctx, "alice@home.example")
	if err != nil || uid != "alice" || own || !confirmed {
		t.Fatalf("after confirmation: %q own=%v confirmed=%v %v", uid, own, confirmed, err)
	}
	if again := do(t, mux, "GET", link, nil, alice); again.Code != http.StatusUnprocessableEntity {
		t.Fatalf("replayed link: %d", again.Code)
	}
	// The profile shows it, and no mail of the account goes to it.
	if page := bodyString(do(t, mux, "GET", "/profile", nil, alice)); !strings.Contains(page, "alice@home.example") {
		t.Error("the profile does not show the address")
	}
	if _, err := st.UserIDByEmail(ctx, "alice@home.example"); err == nil {
		t.Error("the address answers for the account's own: a reset would go to it")
	}

	// Removed with the password, and the account's own address is told.
	if r := do(t, mux, "POST", "/profile/emails/remove", url.Values{"email": {"alice@home.example"}, "current": {"wrong"}}, alice); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("removing with a wrong password: %d", r.Code)
	}
	if r := do(t, mux, "POST", "/profile/emails/remove", url.Values{"email": {"alice@home.example"}, "current": {"pass-1234-x"}}, alice); r.Code != http.StatusSeeOther {
		t.Fatalf("removing: %d", r.Code)
	}
	if _, _, _, err := st.EmailHolder(ctx, "alice@home.example"); err == nil {
		t.Fatal("the address is still held after its removal")
	}
	if n := len(box.forRecipient("alice@work.example")); n != 2 {
		t.Fatalf("the account's own address was told %d time(s) in all, want the addition and the removal", n)
	}
}

// Asking for an address somebody else holds answers like any other, and
// sends nothing: the answer does not say who has an account.
func TestAddingATakenAddressAnswersTheSame(t *testing.T) {
	mux, _, st, box := registerSetupTLS(t)
	twoAccounts(t, st)
	alice := sessionCookieOf(do(t, mux, "POST", "/login", url.Values{"username": {"alice"}, "password": {"pass-1234-x"}}, nil))
	free := do(t, mux, "POST", "/profile/emails", url.Values{"email": {"nobody@else.example"}, "current": {"pass-1234-x"}}, alice)
	// The profile lists what waits: the first is taken back, so the second
	// page is compared on the same account.
	if ok, err := st.DropUserEmailAsk(context.Background(), "alice", "nobody@else.example"); err != nil || !ok {
		t.Fatalf("the free address was not noted as waiting: %v %v", ok, err)
	}
	taken := do(t, mux, "POST", "/profile/emails", url.Values{"email": {"bob@work.example"}, "current": {"pass-1234-x"}}, alice)
	if free.Code != taken.Code {
		t.Fatalf("a free address answers %d, a taken one %d", free.Code, taken.Code)
	}
	a := strings.ReplaceAll(bodyString(free), "nobody@else.example", "X")
	b := strings.ReplaceAll(bodyString(taken), "bob@work.example", "X")
	if a != b {
		t.Error("the page differs between a free address and a taken one")
	}
	if n := len(box.forRecipient("bob@work.example")); n != 0 {
		t.Fatalf("%d mail(s) went to an address another account holds", n)
	}
}

// What was asked for shows on the profile awaiting confirmation, holds
// nothing, and can be taken back: the confirmation mailed then confirms
// nothing.
func TestAnAddressAskedForWaitsOnTheProfileAndCanBeTakenBack(t *testing.T) {
	mux, _, st, box := registerSetupTLS(t)
	ctx := context.Background()
	twoAccounts(t, st)
	alice := sessionCookieOf(do(t, mux, "POST", "/login", url.Values{"username": {"alice"}, "password": {"pass-1234-x"}}, nil))
	do(t, mux, "POST", "/profile/emails", url.Values{"email": {"alice@home.example"}, "current": {"pass-1234-x"}}, alice)

	page := bodyString(do(t, mux, "GET", "/profile", nil, alice))
	if !strings.Contains(page, `data-email="alice@home.example"`) || !strings.Contains(page, "em-pending") {
		t.Fatal("the profile does not show the address awaiting confirmation, with its removal")
	}
	if _, _, _, err := st.EmailHolder(ctx, "alice@home.example"); err == nil {
		t.Fatal("an address asked for is held before being proved")
	}
	// Sent again from its line.
	do(t, mux, "POST", "/profile/emails/confirm", url.Values{"email": {"alice@home.example"}}, alice)
	sent := box.forRecipient("alice@home.example")
	if len(sent) != 2 {
		t.Fatalf("mails to the new address after asking again: %d", len(sent))
	}
	told := len(box.forRecipient("alice@work.example"))

	if r := do(t, mux, "POST", "/profile/emails/remove", url.Values{"email": {"alice@home.example"}, "current": {"pass-1234-x"}}, alice); r.Code != http.StatusSeeOther {
		t.Fatalf("taking it back: %d", r.Code)
	}
	if page := bodyString(do(t, mux, "GET", "/profile", nil, alice)); strings.Contains(page, "alice@home.example") {
		t.Error("the profile still shows the address taken back")
	}
	if n := len(box.forRecipient("alice@work.example")); n != told {
		t.Errorf("taking back what was never held told the account's own address (%d, was %d)", n, told)
	}
	for _, m := range sent {
		if r := do(t, mux, "GET", confirmAddressLink.FindString(m.Text), nil, alice); r.Code != http.StatusUnprocessableEntity {
			t.Fatalf("a confirmation of an address taken back: %d", r.Code)
		}
	}
	if _, _, _, err := st.EmailHolder(ctx, "alice@home.example"); err == nil {
		t.Fatal("the address taken back was added by its old confirmation")
	}
}

// An account holds a handful of other addresses, and asks for a handful of
// confirmations an hour.
func TestTheOtherAddressesAreBounded(t *testing.T) {
	mux, _, st, _ := registerSetupTLS(t)
	ctx := context.Background()
	twoAccounts(t, st)
	alice := sessionCookieOf(do(t, mux, "POST", "/login", url.Values{"username": {"alice"}, "password": {"pass-1234-x"}}, nil))
	for i := 0; i < store.MaxOtherEmails; i++ {
		if err := st.ConfirmUserEmail(ctx, "alice", string(rune('a'+i))+"@home.example"); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ConfirmUserEmail(ctx, "alice", "z@home.example"); !errors.Is(err, store.ErrTooManyEmails) {
		t.Fatalf("one address too many: %v", err)
	}
	if r := do(t, mux, "POST", "/profile/emails", url.Values{"email": {"z@home.example"}, "current": {"pass-1234-x"}}, alice); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("adding to a full account: %d", r.Code)
	}
	bob := sessionCookieOf(do(t, mux, "POST", "/login", url.Values{"username": {"bob"}, "password": {"pass-1234-x"}}, nil))
	for i := 0; i < otherEmailAsks; i++ {
		if r := do(t, mux, "POST", "/profile/emails", url.Values{"email": {"b@home.example"}, "current": {"pass-1234-x"}}, bob); r.Code != http.StatusOK {
			t.Fatalf("ask %d: %d", i+1, r.Code)
		}
	}
	if r := do(t, mux, "POST", "/profile/emails", url.Values{"email": {"b@home.example"}, "current": {"pass-1234-x"}}, bob); r.Code != http.StatusTooManyRequests {
		t.Fatalf("one ask too many: %d", r.Code)
	}
}

// What an arrival through an authority finds (AUTH-26): an address the person
// confirmed enters with no further code; one an administrator typed still
// asks the account to prove it is theirs, and the account's own address does
// too.
func TestAConfirmedAddressNeedsNoFurtherProof(t *testing.T) {
	h, st := externalFixture(t)
	ctx := context.Background()
	p, _ := st.GetAuthProvider(ctx, "acme")
	p.AutoCreate = store.PolicyNo
	if err := st.SaveAuthProvider(ctx, p); err != nil {
		t.Fatal(err)
	}
	p, _ = st.GetAuthProvider(ctx, "acme")
	if err := st.CreateUser(ctx, store.User{ID: "alice", Username: "alice", Email: "alice@work.example",
		Enabled: true, EmailVerified: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetUserOtherEmails(ctx, "alice", []string{"typed@home.example"}); err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmUserEmail(ctx, "alice", "proved@home.example"); err != nil {
		t.Fatal(err)
	}
	for email, want := range map[string]error{
		"alice@work.example":  errLinkProof,
		"typed@home.example":  errLinkProof,
		"proved@home.example": errLinkConfirmed,
	} {
		got, created, err := h.linkOrCreate(ctx, p, idp.Identity{Subject: "s-" + email, Email: email, EmailVerified: true})
		if !errors.Is(err, want) || created || got.ID != "alice" {
			t.Errorf("%s: id=%q created=%v err=%v, want %v", email, got.ID, created, err, want)
		}
	}
	// An administrator writing the list again does not undo the proof.
	if _, err := st.SetUserOtherEmails(ctx, "alice", []string{"typed@home.example", "proved@home.example", "more@home.example"}); err != nil {
		t.Fatal(err)
	}
	rows, _ := st.UserEmailRows(ctx, "alice")
	state := map[string]bool{}
	for _, r := range rows {
		state[r.Email] = r.Confirmed
	}
	if !state["proved@home.example"] || state["typed@home.example"] || state["more@home.example"] || len(state) != 3 {
		t.Errorf("after the list was written again: %v", state)
	}
	// The account proving itself on a first arrival confirms the address it
	// arrived with.
	if err := st.MarkUserEmailConfirmed(ctx, "alice", "typed@home.example"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.linkOrCreate(ctx, p, idp.Identity{Subject: "s2", Email: "typed@home.example", EmailVerified: true}); !errors.Is(err, errLinkConfirmed) {
		t.Errorf("an address proved on a first arrival: %v", err)
	}
}
