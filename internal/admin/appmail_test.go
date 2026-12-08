package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/softwarity/meerkat/internal/appmail"
	"github.com/softwarity/meerkat/internal/store"
)

// fakeMailer stands for the Enterprise implementation: it records who asked.
type fakeMailer struct {
	from  []appmail.Caller
	raw   []byte
	files []appmail.File
}

func (m *fakeMailer) Send(_ context.Context, raw []byte, files []appmail.File, from appmail.Caller) (appmail.Sent, error) {
	m.from = append(m.from, from)
	m.raw, m.files = raw, files
	return appmail.Sent{Accepted: []string{"a@example.com"}, Attachments: len(files)}, nil
}

func (m *fakeMailer) Tokens(context.Context) []appmail.Token {
	return []appmail.Token{{Name: "$theme.primary", Value: "#5b3fa0", Color: true}}
}

const oneMail = `{"to":["a@example.com"],"subject":"s","text":"t"}`

// TestApplicationMailIsAbsentFromTheCommunityImage: no mailer linked, no
// setting to read and no door on the internal plane.
func TestApplicationMailIsAbsentFromTheCommunityImage(t *testing.T) {
	f := setupBare(t)
	if code, out := f.call(t, "GET", "/api/settings/mail-relay/application", "", f.rootC); code != http.StatusNotFound ||
		!strings.Contains(out, "Enterprise edition") {
		t.Errorf("GET = %d %s, want 404 naming the edition", code, out)
	}
	srv := internalPlane(t, f)
	if code, _ := on(t, srv, "POST", appmail.InternalPath, oneMail, "", nil); code != http.StatusNotFound {
		t.Errorf("the internal plane answers %d to a mail on an image that carries none", code)
	}
}

// TestTheMailDoorFollowsItsOwnAccess: the setting written on the Mail relay
// screen decides who sends, and a mail token opens that door and no other.
func TestTheMailDoorFollowsItsOwnAccess(t *testing.T) {
	f := setupBare(t)
	m := &fakeMailer{}
	f.api.AppMail = m
	srv := internalPlane(t, f)

	const path = "/api/settings/mail-relay/application"
	put := `{"enabled":true,"access":{"mode":"token","callers":["invoicing"]},"maxBytes":0,"accountsOnly":true}`
	code, out := f.call(t, "PUT", path, put, f.rootC)
	if code != http.StatusOK {
		t.Fatalf("PUT = %d %s", code, out)
	}
	var view appMailView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatal(err)
	}
	if !view.Enabled || !view.AccountsOnly || view.MaxBytes != store.AppMailDefaultMaxBytes ||
		view.Access.Mode != store.InternalAccessToken || view.Path != appmail.InternalPath || len(view.Tokens) != 1 {
		t.Errorf("view = %+v", view)
	}
	if code, _ := f.call(t, "PUT", path, `{"enabled":true,"access":{"mode":"none"},"maxBytes":12}`, f.rootC); code != http.StatusUnprocessableEntity {
		t.Errorf("a 12-byte bound was accepted: %d", code)
	}
	if code, _ := f.call(t, "GET", path, "", f.plainC); code != http.StatusForbidden {
		t.Errorf("a plain account reads the setting: %d", code)
	}

	mint := func(name, scope string) string {
		t.Helper()
		code, out := f.call(t, "POST", "/api/admin-tokens", `{"name":"`+name+`","scope":"`+scope+`"}`, f.rootC)
		var tok struct{ Token string }
		if err := json.Unmarshal([]byte(out), &tok); err != nil || tok.Token == "" {
			t.Fatalf("mint %s: %d %s", name, code, out)
		}
		return tok.Token
	}
	invoicing, other, notify := mint("invoicing", store.ScopeMail), mint("other", store.ScopeMail),
		mint("notify", store.ScopeNotifications)

	if code, out := on(t, srv, "POST", appmail.InternalPath, oneMail, "", nil); code != http.StatusUnauthorized {
		t.Errorf("no token: %d %s", code, out)
	}
	if code, out := on(t, srv, "POST", appmail.InternalPath, oneMail, other, nil); code != http.StatusForbidden {
		t.Errorf("a mail token the list does not name: %d %s", code, out)
	}
	if code, out := on(t, srv, "POST", appmail.InternalPath, oneMail, notify, nil); code != http.StatusForbidden {
		t.Errorf("a notifications token sends mail: %d %s", code, out)
	}
	if code, out := on(t, srv, "POST", appmail.InternalPath, oneMail, invoicing, nil); code != http.StatusOK ||
		!strings.Contains(out, "a@example.com") {
		t.Fatalf("the admitted token: %d %s", code, out)
	}
	if len(m.from) != 1 || m.from[0].Identity != "invoicing" || m.from[0].Via != store.CallerToken {
		t.Errorf("the mailer was told %+v", m.from)
	}
	// The credential of a service opens nothing an operator uses.
	if code, _ := bearerPost(t, f, invoicing, path+"/try", oneMail); code != http.StatusForbidden {
		t.Errorf("a mail token reaches the control plane: %d", code)
	}
	// The playground sends as the administrator.
	if code, out := f.callH(t, "POST", path+"/try", oneMail, f.rootC, map[string]string{"Content-Type": "application/json"}); code != http.StatusOK {
		t.Fatalf("try = %d %s", code, out)
	}
	if got := m.from[len(m.from)-1]; got.Via != store.CallerConsole {
		t.Errorf("the try was sent as %+v", got)
	}
}

// TestAMailIsReadByItsContentType: JSON is a message alone, multipart a
// message and its files, and anything else is refused with both named.
func TestAMailIsReadByItsContentType(t *testing.T) {
	read := func(contentType string, body io.Reader) ([]byte, []appmail.File, error) {
		req := httptest.NewRequest("POST", appmail.InternalPath, body)
		req.Header.Set("Content-Type", contentType)
		return readAppMail(httptest.NewRecorder(), req, 1<<20)
	}
	raw, files, err := read("application/json; charset=utf-8", strings.NewReader(oneMail))
	if err != nil || string(raw) != oneMail || len(files) != 0 {
		t.Errorf("JSON: %s %v %v", raw, files, err)
	}

	multi := func(build func(w *multipart.Writer)) (string, io.Reader) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		build(w)
		_ = w.Close()
		return w.FormDataContentType(), &buf
	}
	file := func(w *multipart.Writer, field, name, ctype, content string) {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+name+`"`)
		h.Set("Content-Type", ctype)
		p, _ := w.CreatePart(h)
		_, _ = p.Write([]byte(content))
	}
	raw, files, err = read(multi(func(w *multipart.Writer) {
		_ = w.WriteField("message", oneMail)
		file(w, "attachments", "invoice.pdf", "application/pdf", "%PDF")
		file(w, "attachments", "terms.txt", "text/plain", "terms")
	}))
	if err != nil || string(raw) != oneMail || len(files) != 2 || files[0].Name != "invoice.pdf" ||
		files[0].Type != "application/pdf" || string(files[0].Content) != "%PDF" || files[1].Name != "terms.txt" {
		t.Errorf("multipart: %s %+v %v", raw, files, err)
	}

	for name, tc := range map[string]struct {
		contentType string
		body        io.Reader
		status      int
		says        string
	}{
		"no content type": {"", strings.NewReader(oneMail), http.StatusUnsupportedMediaType, "multipart/form-data"},
		"a form":          {"application/x-www-form-urlencoded", strings.NewReader("to=a"), http.StatusUnsupportedMediaType, "application/json"},
	} {
		_, _, err := read(tc.contentType, tc.body)
		var rf *appmail.Refusal
		if !errors.As(err, &rf) || rf.Status != tc.status || !strings.Contains(rf.Message, tc.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, build := range map[string]func(w *multipart.Writer){
		"no message":   func(w *multipart.Writer) { file(w, "attachments", "a.txt", "text/plain", "a") },
		"two messages": func(w *multipart.Writer) { _ = w.WriteField("message", oneMail); _ = w.WriteField("message", oneMail) },
		"unknown part": func(w *multipart.Writer) { _ = w.WriteField("message", oneMail); _ = w.WriteField("file", "x") },
	} {
		_, _, err := read(multi(build))
		var rf *appmail.Refusal
		if !errors.As(err, &rf) || rf.Status != http.StatusBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
}
