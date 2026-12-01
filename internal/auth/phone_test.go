package auth

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// fakePhone plays ee/mobile: one device, answered by the test.
type fakePhone struct {
	mu       sync.Mutex
	enrolled bool
	broken   error  // what Enrolled answers when it cannot tell
	then     []bool // answers Enrolled gives first, one per call
	paused   time.Time
	n        int
	reqs     map[string]PhoneRequest
	sessions map[string]string
}

func (f *fakePhone) Enrolled(context.Context, string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.then) > 0 {
		on := f.then[0]
		f.then = f.then[1:]
		return on, f.broken
	}
	return f.enrolled, f.broken
}

func (f *fakePhone) Ask(_ context.Context, ask PhoneAsk) (PhoneRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.paused.IsZero() {
		return PhoneRequest{}, &PhonePaused{Until: f.paused}
	}
	f.n++
	r := PhoneRequest{ID: fmt.Sprintf("la_%d", f.n), Number: "42", State: store.ApprovalPending,
		ExpiresAt: time.Now().Add(2 * time.Minute)}
	f.reqs[r.ID] = r
	f.sessions[r.ID] = ask.SessionID
	return r, nil
}

func (f *fakePhone) Read(_ context.Context, id, sid string) (PhoneRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.reqs[id]
	if !ok || f.sessions[id] != sid {
		return PhoneRequest{}, sql.ErrNoRows
	}
	return r, nil
}

func (f *fakePhone) Spend(_ context.Context, id, sid string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.reqs[id]
	if !ok || f.sessions[id] != sid || r.State != store.ApprovalApproved {
		return false
	}
	r.State = store.ApprovalUsed
	f.reqs[id] = r
	return true
}

func (f *fakePhone) Withdraw(_ context.Context, id, sid string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.reqs[id]; ok && f.sessions[id] == sid && r.State == store.ApprovalPending {
		r.State = store.ApprovalWithdrawn
		f.reqs[id] = r
	}
}

func (f *fakePhone) answer(id, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.reqs[id]
	r.State = state
	f.reqs[id] = r
}

func fakePhoneFor(t *testing.T) *fakePhone {
	t.Helper()
	f := &fakePhone{enrolled: true, reqs: map[string]PhoneRequest{}, sessions: map[string]string{}}
	RegisterPhoneApprover(f)
	t.Cleanup(func() { RegisterPhoneApprover(nil) })
	return f
}

func TestASignInWaitsForThePhoneAndGoesOnOnceApproved(t *testing.T) {
	mux, _, st := mfaSetup(t)
	phone := fakePhoneFor(t)

	rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/"+stepPhone {
		t.Fatalf("a device that approves is the second factor: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := rec.Result().Cookies()[0]
	// Every page leads to the step until it is passed.
	if rec := do(t, mux, "GET", "/totp", nil, cookie); rec.Header().Get("Location") != "/"+stepPhone {
		t.Fatalf("the code's page sends back to the phone's: %q", rec.Header().Get("Location"))
	}
	page := do(t, mux, "GET", "/"+stepPhone, nil, cookie)
	body := bodyString(page)
	if page.Code != http.StatusOK || !strings.Contains(body, `data-approval-number="42"`) || !strings.Contains(body, "Type 42 on your paired phone") {
		t.Fatalf("the page shows the number, and says it in words for an agent: %d\n%.2000s", page.Code, body)
	}
	if !strings.Contains(body, `id="ph-again" hidden`) || !strings.Contains(body, ".ph-again[hidden]") {
		t.Fatal("a new request is offered only once this one is closed")
	}
	if strings.Contains(body, "Use a code instead") {
		t.Fatal("no code to offer: the account has none")
	}
	// Not approved yet: the form does not go through.
	if rec := do(t, mux, "POST", "/"+stepPhone, url.Values{"id": {"la_1"}}, cookie); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("not approved: %d", rec.Code)
	}
	phone.answer("la_1", store.ApprovalApproved)
	rec = do(t, mux, "POST", "/"+stepPhone, url.Values{"id": {"la_1"}}, cookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/app" {
		t.Fatalf("approved, the sign-in goes on: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	events, err := st.ListLoginEvents(context.Background(), "u1")
	if err != nil || len(events) != 1 || events[0].Method != loginMethodPhone {
		t.Fatalf("the history says the phone approved it: %+v %v", events, err)
	}
}

func TestTheCodeIsOfferedBesideThePhoneAndASwitchWithdrawsTheRequest(t *testing.T) {
	mux, _, st := mfaSetup(t)
	phone := fakePhoneFor(t)
	enrol(t, st)

	rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	if rec.Header().Get("Location") != "/"+stepPhone {
		t.Fatalf("the phone is asked first: %q", rec.Header().Get("Location"))
	}
	cookie := rec.Result().Cookies()[0]
	if body := bodyString(do(t, mux, "GET", "/"+stepPhone, nil, cookie)); !strings.Contains(body, "Use a code instead") {
		t.Fatal("the code is offered")
	}
	rec = do(t, mux, "POST", "/"+stepPhone, url.Values{"id": {"la_1"}, "way": {"code"}}, cookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/totp" {
		t.Fatalf("to the code: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if r, _ := phone.Read(context.Background(), "la_1", phone.sessions["la_1"]); r.State != store.ApprovalWithdrawn {
		t.Fatalf("the request is withdrawn: %+v", r)
	}
	if rec := do(t, mux, "GET", "/"+stepPhone, nil, cookie); rec.Header().Get("Location") != "/totp" {
		t.Fatalf("the session now owes the code: %q", rec.Header().Get("Location"))
	}
}

func TestAPausedApprovalSaysUntilWhenAndADeviceGoneDecidesAgain(t *testing.T) {
	mux, _, st := mfaSetup(t)
	phone := fakePhoneFor(t)

	rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	cookie := rec.Result().Cookies()[0]
	phone.paused = time.Date(2030, 1, 1, 10, 30, 0, 0, time.UTC)
	page := do(t, mux, "GET", "/"+stepPhone, nil, cookie)
	if page.Code != http.StatusTooManyRequests || !strings.Contains(bodyString(page), "paused after three refusals, until") {
		t.Fatalf("paused: %d", page.Code)
	}
	// The device is removed: with no code and no mandatory MFA, nothing is
	// owed any more.
	phone.enrolled = false
	rec = do(t, mux, "GET", "/"+stepPhone, nil, cookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/app" {
		t.Fatalf("nothing owed: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// With MFA mandatory, the same account is sent to set up a code.
	if err := st.SetSetting(context.Background(), store.SettingMFARequired, true); err != nil {
		t.Fatal(err)
	}
	phone.enrolled = true
	phone.paused = time.Time{}
	rec = postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	if rec.Header().Get("Location") != "/"+stepPhone {
		t.Fatalf("the phone counts as the mandatory factor: %q", rec.Header().Get("Location"))
	}
	cookie = rec.Result().Cookies()[0]
	phone.enrolled = false
	if rec := do(t, mux, "GET", "/"+stepPhone, nil, cookie); rec.Header().Get("Location") != "/totp-enroll" {
		t.Fatalf("device gone, MFA mandatory: set up a code: %q", rec.Header().Get("Location"))
	}
}

func TestWithoutAnApproverThePhoneStepIsNeverOwed(t *testing.T) {
	mux, _, _ := mfaSetup(t)
	rec := postLogin(t, mux, url.Values{"username": {"admin"}, "password": {"s3cret"}, "next": {"/app"}})
	if rec.Header().Get("Location") != "/app" {
		t.Fatalf("no second factor at all: %q", rec.Header().Get("Location"))
	}
	cookie := rec.Result().Cookies()[0]
	if rec := do(t, mux, "GET", "/"+stepPhone, nil, cookie); rec.Code != http.StatusSeeOther {
		t.Fatalf("the page sends a session that owes nothing away: %d", rec.Code)
	}
}
