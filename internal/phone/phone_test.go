package phone

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/events"
	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/store/dbtest"
)

// ---- a relay in memory ----

type fakeBox struct {
	opened  bool
	deposit *Sealed
	reply   *Sealed
}

type fakeRelay struct {
	mu      sync.Mutex
	boxes   map[string]*fakeBox
	inbox   []inboxMessage
	sent    []relayMessage
	nextID  int
	srv     *httptest.Server
	healthy bool
}

func newFakeRelay(t *testing.T) *fakeRelay {
	t.Helper()
	f := &fakeRelay{boxes: map[string]*fakeBox{}, healthy: true}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRelay) box(name string) *fakeBox {
	b, ok := f.boxes[name]
	if !ok {
		b = &fakeBox{}
		f.boxes[name] = b
	}
	return b
}

func (f *fakeRelay) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Meerkat-Signature") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/health":
		if !f.healthy {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/send":
		var in struct {
			Messages []relayMessage `json:"messages"`
		}
		_ = json.Unmarshal(raw, &in)
		f.mu.Lock()
		f.sent = append(f.sent, in.Messages...)
		f.mu.Unlock()
		results := make([]map[string]string, len(in.Messages))
		for i := range results {
			results[i] = map[string]string{"status": "accepted"}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/inbox":
		f.mu.Lock()
		msgs := append([]inboxMessage{}, f.inbox...)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": msgs})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/inbox/ack":
		var in struct {
			IDs []string `json:"ids"`
		}
		_ = json.Unmarshal(raw, &in)
		f.mu.Lock()
		keep := f.inbox[:0]
		for _, m := range f.inbox {
			drop := false
			for _, id := range in.IDs {
				drop = drop || id == m.ID
			}
			if !drop {
				keep = append(keep, m)
			}
		}
		f.inbox = keep
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(r.URL.Path, relayBoxes):
		name := strings.TrimPrefix(r.URL.Path, relayBoxes)
		if box, ok := strings.CutSuffix(name, "/reply"); ok && r.Method == http.MethodPost {
			var in Sealed
			_ = json.Unmarshal(raw, &in)
			f.mu.Lock()
			f.box(box).reply = &in
			f.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.mu.Lock()
		b := f.box(name)
		b.opened = true
		f.mu.Unlock()
		if r.URL.Query().Get("wait") == "0" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		deadline := time.Now().Add(300 * time.Millisecond)
		for time.Now().Before(deadline) {
			f.mu.Lock()
			d := b.deposit
			f.mu.Unlock()
			if d != nil {
				_ = json.NewEncoder(w).Encode(d)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// deposit is the phone's POST to a box the gateway opened.
func (f *fakeRelay) deposit(t *testing.T, box string, in Sealed) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		b, ok := f.boxes[box]
		if ok && b.opened {
			b.deposit = &in
			f.mu.Unlock()
			return
		}
		f.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("no gateway opened the box %s", box)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// awaitReply is the phone waiting for the gateway's reply in a box.
func (f *fakeRelay) awaitReply(t *testing.T, box string) Sealed {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		b, ok := f.boxes[box]
		var rep *Sealed
		if ok {
			rep = b.reply
		}
		f.mu.Unlock()
		if rep != nil {
			return *rep
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no reply in the box %s", box)
	return Sealed{}
}

func (f *fakeRelay) leave(m Sealed) {
	f.mu.Lock()
	f.nextID++
	f.inbox = append(f.inbox, inboxMessage{ID: strconv.Itoa(f.nextID), P: m.P, M: m.M})
	f.mu.Unlock()
}

func (f *fakeRelay) pushes() []relayMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]relayMessage{}, f.sent...)
}

// ---- the gateway ----

type fixture struct {
	st    *store.Store
	c     *Core
	pages *auth.Handler
	relay *fakeRelay
	srv   *httptest.Server
	bob   *http.Cookie
	mu    sync.Mutex
	trail []store.AuditEvent
}

func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenAt(t.TempDir(), dbtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.CreateUser(ctx, store.User{ID: "bob", Username: "bob", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, store.SettingMFAPhoneApproval, true); err != nil {
		t.Fatal(err)
	}
	sm := session.NewManager(st)
	f := &fixture{st: st, relay: newFakeRelay(t)}
	f.pages = auth.New(st, sm)
	f.c = New(Deps{Store: st, Sessions: sm, Hub: events.NewHub(), Pages: f.pages,
		Audit: func(_ context.Context, ev store.AuditEvent) {
			f.mu.Lock()
			f.trail = append(f.trail, ev)
			f.mu.Unlock()
		}})
	f.c.relayURL = f.relay.srv.URL
	mux := http.NewServeMux()
	f.c.Mount(mux)
	f.pages.Register(mux)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	rec := httptest.NewRecorder()
	if _, err := sm.IssueWith(ctx, rec, httptest.NewRequest(http.MethodGet, "/", nil), "bob", "", "", time.Hour, "", "", "password"); err != nil {
		t.Fatal(err)
	}
	f.bob = rec.Result().Cookies()[0]
	return f
}

// call is the profile page's fetch, as bob.
func (f *fixture) call(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, f.srv.URL+path, strings.NewReader(body))
	req.AddCookie(f.bob)
	req.Header.Set("Origin", f.srv.URL)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// prove gives bob's session the fresh proof a pairing asks.
func (f *fixture) prove(t *testing.T) {
	t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	if err := f.st.SetUserPassword(context.Background(), "bob", string(hash), false); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	f.pages.Register(mux)
	ask := httptest.NewRequest(http.MethodGet, auth.StepUpPath(auth.StepUpPair, ProfilePage), nil)
	ask.AddCookie(f.bob)
	mux.ServeHTTP(httptest.NewRecorder(), ask)
	give := httptest.NewRequest(http.MethodPost, "/verify-identity", strings.NewReader("way=password&password=s3cret"))
	give.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	give.AddCookie(f.bob)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, give)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("the step-up: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

// ---- the phone ----

type phoneApp struct {
	device, approval *ecdsa.PrivateKey
	id               string
	nk               []byte
	instance         string
}

func newApp(t *testing.T) *phoneApp {
	t.Helper()
	d, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	a, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return &phoneApp{device: d, approval: a}
}

func spki(t *testing.T, k *ecdsa.PrivateKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(der)
}

func sign(t *testing.T, k *ecdsa.PrivateKey, msg []byte) string {
	t.Helper()
	sum := sha256.Sum256(msg)
	sig, err := ecdsa.SignASN1(rand.Reader, k, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(sig)
}

// qrFields reads a QR the profile drew.
func qrFields(t *testing.T, page string) url.Values {
	t.Helper()
	_, frag, ok := strings.Cut(page, "#")
	if !ok {
		t.Fatalf("the QR's fields are in its fragment: %s", page)
	}
	v, err := url.ParseQuery(frag)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// pairKey derives the pairing key as the app does.
func pairKey(t *testing.T, e, token string) (*ecdh.PrivateKey, []byte) {
	t.Helper()
	mine, _ := ecdh.P256().GenerateKey(rand.Reader)
	raw, _ := base64.RawURLEncoding.DecodeString(e)
	theirs, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := mine.ECDH(theirs)
	key, _ := hkdf.Key(sha256.New, shared, []byte(token), pairInfo, 32)
	return mine, key
}

// scan deposits the app's scan in the QR's box, and opens the reply.
func (a *phoneApp) scan(t *testing.T, f *fixture, q url.Values, tweak func(map[string]any)) map[string]any {
	t.Helper()
	eph, key := pairKey(t, q.Get("e"), q.Get("t"))
	approvalKey := spki(t, a.approval)
	body := map[string]any{"v": 2, "token": q.Get("t"), "platform": "ios", "format": "phone", "name": "iPhone de Bob",
		"model": "iPhone15,2", "app": "1.3.0", "publicKey": spki(t, a.device), "approvalKey": approvalKey,
		"approvalSignature": sign(t, a.approval, []byte(approvalKeyV2+q.Get("t")+"\n"+approvalKey)),
		"push":              map[string]string{"token": "tok-12345678", "env": "production"}}
	if tweak != nil {
		tweak(body)
	}
	plain, _ := json.Marshal(body)
	m, err := Seal(key, aadPair+q.Get("b"), plain)
	if err != nil {
		t.Fatal(err)
	}
	f.relay.deposit(t, q.Get("b"), Sealed{P: base64.RawURLEncoding.EncodeToString(eph.PublicKey().Bytes()), M: m})
	rep := f.relay.awaitReply(t, q.Get("b"))
	opened, err := Open(key, aadReply+q.Get("b"), rep.M)
	if err != nil {
		t.Fatalf("the reply opens under the pairing key: %v", err)
	}
	out := map[string]any{}
	_ = json.Unmarshal(opened, &out)
	out["_key"] = key
	return out
}

// signed is a request the device signs: its time, its signature.
func (a *phoneApp) signed(t *testing.T, method, path, body string, at time.Time) relayedRequest {
	t.Helper()
	unix := strconv.FormatInt(at.Unix(), 10)
	return relayedRequest{V: 1, Method: method, Path: path, Time: unix,
		Signature: sign(t, a.device, Canonical(method, path, unix, []byte(body))), Body: body}
}

// pair takes a phone through the whole pairing, as bob.
func (f *fixture) pair(t *testing.T, a *phoneApp) {
	t.Helper()
	f.prove(t)
	c, qr := f.call(t, "POST", ProfilePage+"/qr", "")
	if c != http.StatusOK {
		t.Fatalf("qr: %d %v", c, qr)
	}
	q := qrFields(t, qr["url"].(string))
	rep := a.scan(t, f, q, nil)
	if rep["status"] != float64(201) {
		t.Fatalf("scan: %v", rep)
	}
	key := rep["_key"].([]byte)
	a.id = rep["id"].(string)
	wait := rep["wait"].(string)
	m, _ := Seal(key, aadPair+wait, []byte(`{"v":2}`))
	f.relay.deposit(t, wait, Sealed{P: a.id, M: m})
	if c, out := f.call(t, "POST", ProfilePage+"/devices/"+a.id+"/confirm", `{"code":"`+rep["code"].(string)+`"}`); c != http.StatusNoContent {
		t.Fatalf("confirm: %d %v", c, out)
	}
	done := f.relay.awaitReply(t, wait)
	opened, err := Open(key, aadReply+wait, done.M)
	if err != nil {
		t.Fatal(err)
	}
	var paired map[string]any
	_ = json.Unmarshal(opened, &paired)
	if paired["status"] != float64(200) || paired["instance"] == nil {
		t.Fatalf("paired: %v", paired)
	}
	a.nk, _ = base64.StdEncoding.DecodeString(paired["notificationKey"].(string))
	a.instance = paired["instance"].(string)
}

// ---- the tests ----

func TestAPhonePairsThroughTheRelayWithoutEverReachingTheGateway(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := newApp(t)
	f.pair(t, a)
	pr, err := f.st.GetMobilePairing(ctx, a.id)
	if err != nil {
		t.Fatal(err)
	}
	if pr.Kind != store.MobileKindApproval || pr.TenantID != "" || pr.State != store.MobileActive || !pr.Approves || !pr.RelayAnswers {
		t.Fatalf("an approval device of the account: %+v", pr)
	}
	if on, err := (approver{f.c}).Enrolled(ctx, "bob"); err != nil || !on {
		t.Fatalf("it approves bob's sign-ins: %v %v", on, err)
	}
	// Listed on the profile.
	c, out := f.call(t, "GET", ProfilePage+"/devices", "")
	if c != http.StatusOK || len(out["devices"].([]any)) != 1 {
		t.Fatalf("listed: %d %v", c, out)
	}
}

func TestTheQRAsksTheSecondFactorTheAccountHasAndServesOnce(t *testing.T) {
	f := setup(t)
	// A first second factor asks nothing more than the session, as a first
	// authenticator does.
	c, qr := f.call(t, "POST", ProfilePage+"/qr", "")
	if c != http.StatusOK {
		t.Fatalf("the first phone: %d %v", c, qr)
	}
	q := qrFields(t, qr["url"].(string))
	if q.Get("v") != "2" || !strings.HasPrefix(qr["link"].(string), "meerkat://approve?") || strings.Contains(qr["url"].(string), f.srv.URL) {
		t.Fatalf("the QR names the relay, never the gateway: %v", qr)
	}
	// A token not this QR's is refused.
	rep := newApp(t).scan(t, f, q, func(b map[string]any) { b["token"] = "not-the-token-of-this-qr" })
	if rep["status"] != float64(410) && rep["status"] != float64(422) {
		t.Fatalf("another token: %v", rep)
	}
	if list, _ := f.st.ListMobilePairings(context.Background(), "bob", time.Now().Unix()); len(list) != 0 {
		t.Fatalf("nothing kept for another token: %+v", list)
	}
	// Once a phone approves, another one adds a way around it: the factor
	// the account has is asked, and a password does not stand for it.
	f.pair(t, newApp(t))
	f.prove(t)
	c, out := f.call(t, "POST", ProfilePage+"/qr", "")
	if c != http.StatusForbidden || !strings.Contains(fmt.Sprint(out["stepUp"]), "for=factor") {
		t.Fatalf("a second phone without the factor: %d %v", c, out)
	}
}

func TestAScanIsCheckedBeforeAnythingIsKept(t *testing.T) {
	f := setup(t)
	f.prove(t)
	for name, tweak := range map[string]func(map[string]any){
		"an approval key that did not sign": func(b map[string]any) {
			other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			b["approvalSignature"] = sign(t, other, []byte("anything"))
		},
		"the device key as approval key": func(b map[string]any) { b["approvalKey"] = b["publicKey"] },
		"a platform that is none":        func(b map[string]any) { b["platform"] = "windows" },
	} {
		_, qr := f.call(t, "POST", ProfilePage+"/qr", "")
		rep := newApp(t).scan(t, f, qrFields(t, qr["url"].(string)), tweak)
		if rep["status"] != float64(422) || rep["field"] == nil {
			t.Fatalf("%s: %v", name, rep)
		}
	}
	list, _ := f.st.ListMobilePairings(context.Background(), "bob", time.Now().Unix())
	if len(list) != 0 {
		t.Fatalf("nothing kept: %+v", list)
	}
}

func TestARelayThatSwapsTheAppsKeyCannotTalkToTheApp(t *testing.T) {
	f := setup(t)
	f.prove(t)
	_, qr := f.call(t, "POST", ProfilePage+"/qr", "")
	q := qrFields(t, qr["url"].(string))
	// The app derives its key with the gateway's half from the screen.
	_, appKey := pairKey(t, q.Get("e"), q.Get("t"))
	// The relay scans in its place, with a key of its own.
	rep := newApp(t).scan(t, f, q, nil)
	if rep["status"] != float64(201) {
		t.Fatalf("the relay's scan: %v", rep)
	}
	f.relay.mu.Lock()
	reply := *f.relay.boxes[q.Get("b")].reply
	f.relay.mu.Unlock()
	if _, err := Open(appKey, aadReply+q.Get("b"), reply.M); err == nil {
		t.Fatal("the reply to the relay's scan opens for the real app: the relay could make it show a code")
	}
}

func TestASignInIsApprovedThroughTheRelayAlone(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := newApp(t)
	f.pair(t, a)
	req, err := (approver{f.c}).Ask(ctx, auth.PhoneAsk{UserID: "bob", SessionID: "s1", Browser: "Chrome, macOS", IP: "203.0.113.7"})
	if err != nil {
		t.Fatal(err)
	}
	var plain approvalPlain
	deadline := time.Now().Add(5 * time.Second)
	for plain.Relay == nil && time.Now().Before(deadline) {
		for _, m := range f.relay.pushes() {
			if m.CollapseID == req.ID && !m.Silent {
				opened, err := Open(a.nk, a.id, m.Data["m"])
				if err != nil {
					t.Fatal(err)
				}
				_ = json.Unmarshal(opened, &plain)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if plain.Relay == nil || plain.Approval.ID != req.ID {
		t.Fatalf("the push names the box: %+v", plain)
	}
	body, _ := json.Marshal(map[string]string{"number": req.Number, "decision": decisionApprove,
		"signature": sign(t, a.approval, approvalCanonical(req.ID, req.Number, decisionApprove))})
	inner, _ := json.Marshal(a.signed(t, "POST", Prefix+"/approvals/"+req.ID, string(body), time.Now()))
	m, _ := Seal(a.nk, aadRelayed+a.id, inner)
	f.relay.deposit(t, plain.Relay.Box, Sealed{P: a.id, M: m})
	rep := f.relay.awaitReply(t, plain.Relay.Box)
	opened, err := Open(a.nk, aadRelayedReply+a.id, rep.M)
	if err != nil {
		t.Fatal(err)
	}
	var r relayedReply
	_ = json.Unmarshal(opened, &r)
	if r.Status != http.StatusOK || !strings.Contains(r.Body, store.ApprovalApproved) {
		t.Fatalf("approved through the relay: %+v", r)
	}
	if got, _ := (approver{f.c}).Read(ctx, req.ID, "s1"); got.State != store.ApprovalApproved {
		t.Fatalf("the page learns it: %+v", got)
	}
}

func TestTheInboxCarriesANewPushTokenAndARemovalOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := newApp(t)
	f.pair(t, a)
	leave := func(req relayedRequest) {
		inner, _ := json.Marshal(req)
		m, _ := Seal(a.nk, aadInbox+a.id, inner)
		f.relay.leave(Sealed{P: a.id, M: m})
	}
	// An hour late: the inbox is read every few minutes, a message waits.
	token := `{"token":"tok-fresh-0001","env":"production","relay":true}`
	late := a.signed(t, "PUT", Prefix+"/pairings/self/push-token", token, time.Now().Add(-time.Hour))
	leave(late)
	f.c.readInbox(ctx)
	if pr, _ := f.st.GetMobilePairing(ctx, a.id); pr.PushToken != "tok-fresh-0001" {
		t.Fatalf("the new push token: %+v", pr)
	}
	if len(f.relay.inbox) != 0 {
		t.Fatalf("read and dropped: %+v", f.relay.inbox)
	}
	// The same message again is a replay.
	other := `{"token":"tok-other-0001","env":"production","relay":true}`
	again := a.signed(t, "PUT", Prefix+"/pairings/self/push-token", other, time.Now().Add(-time.Hour))
	again.Signature = late.Signature
	again.Body = token
	leave(again)
	f.c.readInbox(ctx)
	// Older than the relay keeps anything: refused.
	stale := a.signed(t, "PUT", Prefix+"/pairings/self/push-token", other, time.Now().Add(-9*24*time.Hour))
	leave(stale)
	f.c.readInbox(ctx)
	if pr, _ := f.st.GetMobilePairing(ctx, a.id); pr.PushToken != "tok-fresh-0001" {
		t.Fatalf("a replay and a stale message change nothing: %+v", pr)
	}
	// Nothing but the two carried: an answer to approve is refused there.
	leave(a.signed(t, "POST", Prefix+"/approvals/la_x", `{}`, time.Now()))
	f.c.readInbox(ctx)
	leave(a.signed(t, "DELETE", Prefix+"/pairings/self", "", time.Now()))
	f.c.readInbox(ctx)
	if _, err := f.st.GetMobilePairing(ctx, a.id); err == nil {
		t.Fatal("removed from the device, through the inbox")
	}
}

func TestRemovingAPhoneFromTheProfileTellsIt(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := newApp(t)
	f.pair(t, a)
	if c, out := f.call(t, "DELETE", ProfilePage+"/devices/"+a.id, ""); c != http.StatusNoContent {
		t.Fatalf("remove: %d %v", c, out)
	}
	if _, err := f.st.GetMobilePairing(ctx, a.id); err == nil {
		t.Fatal("removed")
	}
	var told bool
	for _, m := range f.relay.pushes() {
		if m.Silent {
			opened, err := Open(a.nk, a.id, m.Data["m"])
			told = told || (err == nil && strings.Contains(string(opened), `"removed":"`+a.id+`"`))
		}
	}
	if !told {
		t.Fatal("the phone is told by a silent push")
	}
	if on, _ := (approver{f.c}).Enrolled(ctx, "bob"); on {
		t.Fatal("it approves nothing any more")
	}
}

func TestNothingIsOfferedWhileTheAdministratorHasNotAllowedIt(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := newApp(t)
	f.pair(t, a)
	if err := f.st.SetSetting(ctx, store.SettingMFAPhoneApproval, false); err != nil {
		t.Fatal(err)
	}
	if on, _ := (approver{f.c}).Enrolled(ctx, "bob"); on {
		t.Fatal("off: no phone is asked")
	}
	if c, _ := f.call(t, "POST", ProfilePage+"/qr", ""); c != http.StatusNotFound {
		t.Fatalf("off: no QR: %d", c)
	}
	// And the gateway calls nothing at the relay.
	before := len(f.relay.pushes())
	f.c.Upkeep(ctx)
	if len(f.relay.pushes()) != before {
		t.Fatal("off: nothing goes to the relay")
	}
}

func TestTheUpkeepChecksTheRelayAndSaysWhatIsWrong(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.c.Upkeep(ctx)
	var st RelayState
	_ = f.st.GetSetting(ctx, store.SettingPhoneRelay, &st)
	if !st.OK {
		t.Fatalf("the relay answers: %+v", st)
	}
	f.relay.healthy = false
	f.c.lastInbox = time.Time{}
	f.c.Upkeep(ctx)
	_ = f.st.GetSetting(ctx, store.SettingPhoneRelay, &st)
	if st.OK || st.Problem == "" {
		t.Fatalf("the relay is down, and said so: %+v", st)
	}
}

// answer is the phone's answer through the relay, and what it was told.
func (f *fixture) answer(t *testing.T, a *phoneApp, req auth.PhoneRequest, number, decision string) relayedReply {
	t.Helper()
	var plain approvalPlain
	deadline := time.Now().Add(5 * time.Second)
	for plain.Relay == nil && time.Now().Before(deadline) {
		for _, m := range f.relay.pushes() {
			if m.CollapseID == req.ID && !m.Silent {
				opened, _ := Open(a.nk, a.id, m.Data["m"])
				_ = json.Unmarshal(opened, &plain)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if plain.Relay == nil {
		t.Fatalf("no push for %s", req.ID)
	}
	body, _ := json.Marshal(map[string]string{"number": number, "decision": decision,
		"signature": sign(t, a.approval, approvalCanonical(req.ID, number, decision))})
	inner, _ := json.Marshal(a.signed(t, "POST", Prefix+"/approvals/"+req.ID, string(body), time.Now()))
	m, _ := Seal(a.nk, aadRelayed+a.id, inner)
	f.relay.deposit(t, plain.Relay.Box, Sealed{P: a.id, M: m})
	rep := f.relay.awaitReply(t, plain.Relay.Box)
	opened, err := Open(a.nk, aadRelayedReply+a.id, rep.M)
	if err != nil {
		t.Fatal(err)
	}
	var r relayedReply
	_ = json.Unmarshal(opened, &r)
	return r
}

func TestAWrongNumberOrNotMeRefusesAndThreeInARowPause(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := newApp(t)
	f.pair(t, a)
	ap := approver{f.c}
	wrong := func(n int) string {
		if n == 10 {
			return "11"
		}
		return "10"
	}
	for i, decision := range []string{decisionApprove, decisionDeny, decisionApprove} {
		req, err := ap.Ask(ctx, auth.PhoneAsk{UserID: "bob", SessionID: "s" + strconv.Itoa(i)})
		if err != nil {
			t.Fatal(err)
		}
		n, _ := strconv.Atoi(req.Number)
		r := f.answer(t, a, req, wrong(n), decision)
		want := store.ApprovalWrong
		if decision == decisionDeny {
			want = store.ApprovalDenied
		}
		if r.Status != http.StatusOK || !strings.Contains(r.Body, want) {
			t.Fatalf("answer %d: %+v", i, r)
		}
	}
	if _, err := ap.Ask(ctx, auth.PhoneAsk{UserID: "bob", SessionID: "s9"}); err == nil {
		t.Fatal("three refusals in a row pause the approval")
	}
}

func TestANewRequestReplacesTheOneWaiting(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	a := newApp(t)
	f.pair(t, a)
	ap := approver{f.c}
	first, _ := ap.Ask(ctx, auth.PhoneAsk{UserID: "bob", SessionID: "s1"})
	if _, err := ap.Ask(ctx, auth.PhoneAsk{UserID: "bob", SessionID: "s2"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := ap.Read(ctx, first.ID, "s1"); got.State != store.ApprovalReplaced {
		t.Fatalf("replaced: %+v", got)
	}
}

func TestAnAppPairedThroughAClosedTestAddressApprovesOnlyThroughTheRelay(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	ap := approver{f.c}
	for _, relay := range []bool{false, true} {
		user := "u-" + strconv.FormatBool(relay)
		if err := f.st.CreateUser(ctx, store.User{ID: user, Username: user, Enabled: true}); err != nil {
			t.Fatal(err)
		}
		if err := f.st.CreateMobilePairing(ctx, store.MobilePairing{ID: "mp-" + user, UserID: user, TenantID: "t1",
			Platform: "ios", Format: "phone", PublicKey: "k", State: store.MobileActive, ApprovalKey: "a",
			TestHost: "x.example.test", RelayAnswers: relay, CreatedAt: time.Now().Unix()}, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.st.CloseMobileTestHost(ctx, "x.example.test", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if on, _ := ap.Enrolled(ctx, "u-false"); on {
		t.Fatal("its address closed and no relay: it can never answer")
	}
	if on, _ := ap.Enrolled(ctx, "u-true"); !on {
		t.Fatal("it answers through the relay: it still approves")
	}
}

func TestAnAccountHasAFewQRsWaitingAtMost(t *testing.T) {
	f := setup(t)
	f.prove(t)
	for i := range maxQRs {
		if c, out := f.call(t, "POST", ProfilePage+"/qr", ""); c != http.StatusOK {
			t.Fatalf("qr %d: %d %v", i, c, out)
		}
	}
	if c, _ := f.call(t, "POST", ProfilePage+"/qr", ""); c != http.StatusTooManyRequests {
		t.Fatalf("one more: %d", c)
	}
}

func TestAnApprovalDeviceKeepsTheApprovalKeyItWasPairedWith(t *testing.T) {
	f := setup(t)
	a := newApp(t)
	f.pair(t, a)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub := spki(t, other)
	body, _ := json.Marshal(map[string]string{"publicKey": pub,
		"signature": sign(t, other, approvalKeyCanonical(a.id, pub))})
	req := a.signed(t, "PUT", Prefix+"/pairings/self/approval-key", string(body), time.Now())
	hr := f.c.rebuild(context.Background(), a.id, req)
	rec := httptest.NewRecorder()
	f.c.ApprovalKey(rec, hr)
	if rec.Code != http.StatusConflict {
		t.Fatalf("the device key alone replaced the approval key: %d %s", rec.Code, rec.Body)
	}
}
