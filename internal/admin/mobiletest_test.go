package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/mobile"
	"github.com/softwarity/meerkat/internal/store"
)

// fakeTest is the phone test address as the control plane sees it: the
// Enterprise implementation, with its tunnel, is tested in ee/mobile.
type fakeTest struct {
	open    bool
	minutes int
	by      string
	refuse  error
}

func (f *fakeTest) Status(context.Context) mobile.TestStatus {
	st := mobile.TestStatus{Allowed: true, Durations: mobile.TestDurations, DefaultMinutes: mobile.TestDefaultMinutes, Open: f.open}
	if f.open {
		st.Address, st.OpenedBy = "https://fake-test.trycloudflare.com", f.by
		st.OpenedAt, st.ExpiresAt = "2026-12-02T10:00:00Z", "2026-12-02T11:00:00Z"
	}
	return st
}

func (f *fakeTest) Open(ctx context.Context, minutes int, by store.User) (mobile.TestStatus, error) {
	if f.refuse != nil {
		return mobile.TestStatus{}, f.refuse
	}
	f.open, f.minutes, f.by = true, minutes, by.Username
	return f.Status(ctx), nil
}

func (f *fakeTest) Close(ctx context.Context, _ store.User) (mobile.TestStatus, error) {
	f.open = false
	return f.Status(ctx), nil
}

func (f *fakeTest) Filter(next http.Handler) http.Handler { return next }
func (f *fakeTest) Receive(string)                        {}
func (f *fakeTest) Run(context.Context)                   {}
func (f *fakeTest) Stop(context.Context)                  {}

func TestThePhoneTestAddressIsOpenedAndClosedByAnApplicationAdministrator(t *testing.T) {
	was := mobile.Linked()
	mobile.SetLinked(true)
	t.Cleanup(func() { mobile.SetLinked(was) })
	f := setupBare(t)
	fake := &fakeTest{}
	f.api.MobileTest = fake

	code, body := f.call(t, "GET", "/api/mobile/test-address", "", f.rootC)
	var st mobile.TestStatus
	if code != http.StatusOK || json.Unmarshal([]byte(body), &st) != nil || st.Open || !st.Allowed || st.DefaultMinutes != 60 {
		t.Fatalf("read: %d %s", code, body)
	}
	if !strings.Contains(body, `"why":""`) || !strings.Contains(body, `"durations":[15,30,60,120,240]`) {
		t.Fatalf("the screen's contract: %s", body)
	}
	if code, body = f.call(t, "POST", "/api/mobile/test-address", `{"minutes":30}`, f.rootC); code != http.StatusOK ||
		!strings.Contains(body, `"address":"https://fake-test.trycloudflare.com"`) || fake.minutes != 30 || fake.by != "root" {
		t.Fatalf("open: %d %s (%+v)", code, body, fake)
	}
	if code, body = f.call(t, "POST", "/api/mobile/test-address", `{"minutes":30,"forever":true}`, f.rootC); code != http.StatusBadRequest {
		t.Fatalf("an unknown field: %d %s", code, body)
	}
	fake.refuse = &mobile.Refusal{Status: http.StatusConflict, Message: "a phone test address is already open"}
	if code, body = f.call(t, "POST", "/api/mobile/test-address", `{"minutes":30}`, f.rootC); code != http.StatusConflict ||
		!strings.Contains(body, "already open") {
		t.Fatalf("a refusal keeps its status and its words: %d %s", code, body)
	}
	if code, body = f.call(t, "DELETE", "/api/mobile/test-address", "", f.rootC); code != http.StatusOK || !strings.Contains(body, `"open":false`) {
		t.Fatalf("close: %d %s", code, body)
	}
	// A person who administers nothing does not reach it.
	for _, m := range []string{"GET", "POST", "DELETE"} {
		if code, _ := f.call(t, m, "/api/mobile/test-address", `{"minutes":30}`, f.plainC); code != http.StatusForbidden {
			t.Fatalf("%s by a plain account: %d", m, code)
		}
	}
	// Not wired (the community image): 404.
	f.api.MobileTest = nil
	if code, body := f.call(t, "GET", "/api/mobile/test-address", "", f.rootC); code != http.StatusNotFound || !strings.Contains(body, "Enterprise") {
		t.Fatalf("not wired: %d %s", code, body)
	}
}
