package mail

import (
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"strings"
	"testing"
)

// pixel is the smallest PNG there is.
const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

// TestALogoTravelsAsAPartOfTheMessage: a data: address in the HTML is what
// Gmail neither shows nor forgives - one logo in base64 passes the size at
// which it clips a message.
func TestALogoTravelsAsAPartOfTheMessage(t *testing.T) {
	msg := Compose("a@test", Brand{AppName: "Acme", LogoURL: "data:image/png;base64," + pixel}, nil,
		Spec{Subject: "s", Heading: "h"})
	if strings.Contains(msg.HTML, "data:image") || !strings.Contains(msg.HTML, `src="cid:`+LogoContentID+`"`) {
		t.Errorf("the HTML does not show the logo by cid:\n%s", msg.HTML)
	}
	if len(msg.Inline) != 1 || msg.Inline[0].Type != "image/png" || msg.Inline[0].ContentID != LogoContentID {
		t.Fatalf("inline = %+v", msg.Inline)
	}

	// What no client draws reliably leaves its place to the name.
	svg := Compose("a@test", Brand{AppName: "Acme", LogoURL: "data:image/svg+xml;base64,PHN2Zy8+"}, nil, Spec{Subject: "s"})
	if len(svg.Inline) != 0 || strings.Contains(svg.HTML, "<img") || !strings.Contains(svg.HTML, "Acme") {
		t.Errorf("an SVG logo was sent, or the name is missing:\n%s", svg.HTML)
	}
}

// TestBuildNestsWhatAMessageCarries reads the built message back the way a
// mail client does: mixed(alternative(text, related(html, logo)), file).
func TestBuildNestsWhatAMessageCarries(t *testing.T) {
	long := strings.Repeat("é", 2000)
	raw := Build("no-reply@test", Message{
		To: []string{"a@test"}, Subject: "s", Text: "plain " + long, HTML: "<p>" + long + "</p>",
		ReplyTo:     "billing@test",
		Inline:      []Attachment{{Name: "logo.png", Type: "image/png", Content: []byte("PNG"), ContentID: LogoContentID}},
		Attachments: []Attachment{{Name: "facture été.pdf", Type: "application/pdf", Content: []byte(strings.Repeat("x", 500))}},
	})
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("a line of %d bytes: SMTP bounds a line at 998", len(line))
		}
	}
	m, err := netmail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Header.Get("Reply-To"); got != "billing@test" {
		t.Errorf("Reply-To = %q", got)
	}
	var seen []string
	var walk func(ctype string, body io.Reader)
	walk = func(ctype string, body io.Reader) {
		kind, params, err := mime.ParseMediaType(ctype)
		if err != nil {
			t.Fatalf("media type %q: %v", ctype, err)
		}
		seen = append(seen, kind)
		if !strings.HasPrefix(kind, "multipart/") {
			return
		}
		r := multipart.NewReader(body, params["boundary"])
		for {
			p, err := r.NextPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatalf("part of %s: %v", kind, err)
			}
			if kind == "multipart/mixed" && p.FileName() != "" {
				b, _ := io.ReadAll(p)
				if p.FileName() != "facture été.pdf" || len(b) == 0 {
					t.Errorf("attachment %q, %d bytes", p.FileName(), len(b))
				}
			}
			walk(p.Header.Get("Content-Type"), p)
		}
	}
	walk(m.Header.Get("Content-Type"), m.Body)
	want := "multipart/mixed multipart/alternative text/plain multipart/related text/html image/png application/pdf"
	if got := strings.Join(seen, " "); got != want {
		t.Errorf("structure = %s\nwant        %s", got, want)
	}
}
