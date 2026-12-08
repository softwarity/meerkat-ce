package mail

import (
	"bytes"
	"encoding/base64"
	"html"
	"html/template"
	"strings"

	"github.com/softwarity/meerkat/internal/evalmark"
)

// One look for every e-mail the gateway sends (NOTIF-01).
//
// A mailed message is the same identity as the sign-in page - it carries the
// application's name and its colours - but it cannot be built the same way. An
// e-mail client loads no stylesheet, honours no <style> block reliably, and
// second-guesses a dark background, so the page CSS cannot be reused: the
// colours are read from the active theme's LIGHT palette and written INLINE, on
// a table, which is the one layout every client agrees on.
//
// This lives in the mail package, not in auth, because it is not auth's: the
// daily expiry digest (internal/expiry) wears the same clothes, and a renderer
// each would drift the day one is touched. The package takes PLAIN inputs - a
// brand, a palette, a spec - so it depends on neither the store nor auth, and
// the caller maps its own theme onto them.

// Brand is the identity a message wears: the name, an optional logo (a data
// URI), and whether this is Meerkat's own - its mark never rides in mail, an
// integrator's does.
type Brand struct {
	AppName string
	LogoURL string
	Meerkat bool
}

// Button is a call to action pointing at a gateway link.
type Button struct {
	Label string
	URL   string
}

// Group is a titled list - the digest's "losing access within N days" and the
// names under it. A message with no groups simply omits the section.
type Group struct {
	Title string
	Items []string
}

// Spec is one message, already localized: the strings are pulled from the
// caller's catalogue, because only it knows which keys its case uses. The
// shapes are additive - a message is a button, or a code, or a list, or a plain
// notice, or any combination - so a new case is a call, not a new design.
type Spec struct {
	Subject string
	// Preheader is the one line a client shows beside the subject in the list,
	// before the body is opened. Kept out of sight in the body itself.
	Preheader string
	Heading   string
	// Intro is what to say before the action, Outro after it - the reassurance
	// that a message nobody asked for can be ignored belongs after.
	Intro []string
	// Body is free text as somebody typed it: paragraphs, each a list of
	// lines. The line breaks are kept - an address, a list of amounts - which
	// Intro, one sentence per paragraph, never needed.
	Body   [][]string
	Button *Button
	// Code and CodeNote render a second factor: the digits, large, and the line
	// under them (how long they last).
	Code     string
	CodeNote string
	Groups   []Group
	Outro    []string
}

// ConsolePalette is the admin console's own colours as a LIGHT mail palette:
// the teal operators recognise, on neutral light surfaces. It is what a mail to
// OPERATORS wears (the expiry digest), never the tenant's data-plane theme - and
// it is fixed, because the console is the product's surface and does not fork
// with a tenant's palette. Kept here so the digest and its relay-test sample can
// never disagree about it.
//
// The values are the console's Material palette read in its light scheme: the
// teal primary (tone 40) and the neutral tones the console is generated from
// (#2e8595 primary, neutral greys), so a mailed notice matches the tool it is
// about.
func ConsolePalette() map[string]string {
	return map[string]string{
		"primary": "#00363f", "onPrimary": "#ffffff",
		"surface": "#f7fafb", "surfaceContainer": "#eceff0",
		"onSurface": "#181c1d", "onSurfaceVariant": "#5b5f60", "outline": "#c4c7c8",
		// The roles the console's teal (#2e8595) generates for them, light scheme.
		"outlineVariant": "#bfc8cb", "secondary": "#4b6268",
		"tertiaryContainer": "#dce1ff", "onTertiaryContainer": "#3d4665",
	}
}

// Compose turns a spec into a Message with both a plain-text and an HTML body:
// a client that refuses HTML, and a person who prefers text, both get a
// readable message rather than a wall of markup.
func Compose(to string, brand Brand, palette map[string]string, spec Spec) Message {
	brand, inline := InlineLogo(brand)
	return Message{
		To:      []string{to},
		Subject: spec.Subject,
		Text:    renderText(brand, spec),
		HTML:    renderHTML(brand, palette, spec),
		Inline:  inline,
	}
}

// LogoContentID is what a message's HTML shows the logo by.
const LogoContentID = "logo@meerkat"

// InlineLogo turns the brand's logo - a data: URI in the store - into a part
// of the message, and the brand's address for it into cid:.
//
// A data: URI in the HTML is what the pages use and what a mail cannot: Gmail
// shows no image written that way, and it cuts a message whose HTML passes
// about 100 kB ("Message clipped"), which one logo in base64 does on its own.
// As a part of the message the image is shown, and the HTML stays small.
//
// Only what every client draws goes: PNG, JPEG, WebP. An SVG or an icon is
// drawn by some and shown broken by others, so the brand falls back to its
// name, which is what the header shows when there is no logo at all.
func InlineLogo(brand Brand) (Brand, []Attachment) {
	if brand.Meerkat || brand.LogoURL == "" {
		brand.LogoURL = ""
		return brand, nil
	}
	head, data, ok := strings.Cut(brand.LogoURL, ";base64,")
	ctype := strings.TrimPrefix(head, "data:")
	ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp"}[ctype]
	raw, err := base64.StdEncoding.DecodeString(data)
	if !ok || ext == "" || err != nil {
		brand.LogoURL = ""
		return brand, nil
	}
	brand.LogoURL = "cid:" + LogoContentID
	return brand, []Attachment{{Name: "logo." + ext, Type: ctype, Content: raw, ContentID: LogoContentID}}
}

// renderText is the plain-text body: no colours, no markup, the same words in
// the same order. A link is shown in full - a text client cannot hide it behind
// a label - and a code stands on its own line.
func renderText(brand Brand, spec Spec) string {
	var b strings.Builder
	if spec.Heading != "" {
		b.WriteString(spec.Heading)
		b.WriteString("\n\n")
	}
	for _, p := range spec.Intro {
		b.WriteString(p)
		b.WriteString("\n\n")
	}
	for _, p := range spec.Body {
		b.WriteString(strings.Join(p, "\n"))
		b.WriteString("\n\n")
	}
	if spec.Code != "" {
		b.WriteString("    " + spec.Code + "\n")
		if spec.CodeNote != "" {
			b.WriteString(spec.CodeNote + "\n")
		}
		b.WriteString("\n")
	}
	if spec.Button != nil {
		b.WriteString(spec.Button.Label + ":\n")
		b.WriteString(spec.Button.URL + "\n\n")
	}
	for _, g := range spec.Groups {
		if g.Title != "" {
			b.WriteString(g.Title + "\n")
		}
		for _, it := range g.Items {
			b.WriteString("  - " + it + "\n")
		}
		b.WriteString("\n")
	}
	for _, p := range spec.Outro {
		b.WriteString(p)
		b.WriteString("\n\n")
	}
	b.WriteString("-- \n")
	b.WriteString(brand.AppName)
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// shell is the HTML skeleton: a table on a tinted page, a card in the middle,
// the application's name (its logo when it has one) at the top. Every colour is
// a placeholder filled from the theme; every style is inline.
var shell = template.Must(template.New("mail").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head>
<body style="margin:0;padding:0;background:{{.Page}};color:{{.Text}};font-family:{{.Font}};">
<span style="display:none!important;opacity:0;color:transparent;height:0;width:0;overflow:hidden;">{{.Preheader}}</span>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:{{.Page}};font-family:{{.Font}};">
  <tr><td align="center" style="padding:32px 16px;">
    <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:480px;background:{{.Card}};border:1px solid {{.Divider}};border-radius:14px;overflow:hidden;">
      <tr><td style="background:{{.Primary}};padding:20px 28px;">
        {{if .LogoURL}}<img src="{{.LogoURL}}" alt="{{.AppName}}" height="28" style="height:28px;display:block;border:0;">
        {{else}}<span style="color:{{.OnPrimary}};font-size:18px;font-weight:600;letter-spacing:.02em;">{{.AppName}}</span>{{end}}
      </td></tr>
      <tr><td style="padding:28px;">
        {{if .Heading}}<h1 style="margin:0 0 16px;font-size:20px;font-weight:600;color:{{.Text}};">{{.Heading}}</h1>{{end}}
        {{range .Intro}}<p style="margin:0 0 14px;font-size:15px;line-height:1.5;color:{{$.Text}};">{{.}}</p>{{end}}
        {{range .Body}}<p style="margin:0 0 14px;font-size:15px;line-height:1.5;color:{{$.Text}};">{{range $i, $l := .}}{{if $i}}<br>{{end}}{{$l}}{{end}}</p>{{end}}
        {{if .Code}}
        <div style="margin:22px 0;text-align:center;">
          <div style="display:inline-block;background:{{.CodeBg}};border-radius:10px;padding:14px 22px;font-family:{{.Mono}};font-size:30px;font-weight:700;letter-spacing:.28em;color:{{.OnCode}};">{{.Code}}</div>
          {{if .CodeNote}}<p style="margin:10px 0 0;font-size:13px;color:{{.Muted}};">{{.CodeNote}}</p>{{end}}
        </div>
        {{end}}
        {{if .Button}}
        <table role="presentation" cellpadding="0" cellspacing="0" style="margin:22px 0;"><tr><td style="border-radius:10px;background:{{.Primary}};">
          <a href="{{.Button.URL}}" style="display:inline-block;padding:12px 24px;font-size:15px;font-weight:600;color:{{.OnPrimary}};text-decoration:none;border-radius:10px;">{{.Button.Label}}</a>
        </td></tr></table>
        <p style="margin:0 0 14px;font-size:12px;color:{{.Muted}};word-break:break-all;">{{.Button.URL}}</p>
        {{end}}
        {{range .Groups}}
        <p style="margin:20px 0 8px;font-size:13px;font-weight:600;text-transform:uppercase;letter-spacing:.05em;color:{{$.Secondary}};">{{.Title}}</p>
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0">
          {{range .Items}}<tr><td style="padding:7px 0;border-top:1px solid {{$.Divider}};font-size:14px;color:{{$.Text}};">{{.}}</td></tr>{{end}}
        </table>
        {{end}}
        {{range .Outro}}<p style="margin:14px 0 0;font-size:13px;line-height:1.5;color:{{$.Muted}};">{{.}}</p>{{end}}
      </td></tr>
    </table>
    <p style="margin:16px 0 0;font-size:12px;color:{{.Muted}};">{{.AppName}}</p>
    {{if .EvalNote}}<p style="margin:6px 0 0;font-size:11px;color:{{.Muted}};">{{.EvalNote}}</p>{{end}}
  </td></tr>
</table>
</body></html>`))

// renderHTML fills the shell. Every string that came from a person - the app
// name, the heading, the paragraphs, the list items - is escaped by the
// template; the colours come from the palette, with a safe default for any
// token a hand-written theme might have dropped.
func renderHTML(brand Brand, palette map[string]string, spec Spec) string {
	color := func(key, def string) string {
		if v := strings.TrimSpace(palette[key]); v != "" {
			return v
		}
		return def
	}
	data := struct {
		Spec
		AppName                                              string
		EvalNote                                             string
		LogoURL                                              template.URL
		Page, Card, Text, Muted, Outline, Primary, OnPrimary string
		// The rest of the scheme, so a message is not one colour: a code is
		// handed over on the tertiary container, a list is titled in the
		// secondary, and the dividers are the outline variant Material 3
		// draws them with.
		Divider, Secondary, CodeBg, OnCode string
		// The theme's text and code stacks (store.Theme.MailPalette), ours,
		// never anybody's input - hence typed as CSS for the template.
		Font, Mono template.CSS
	}{
		Spec:     spec,
		AppName:  brand.AppName,
		EvalNote: evalmark.Shown(evalmark.MailNote),
		// The page's own layering: the ground is the surface, the card a
		// container on it - the other way round put a beige ground around a
		// white card, which no page of the flow ever shows.
		Page:      color("surface", "#eff1f5"),
		Card:      color("surfaceContainer", "#e6e9ef"),
		Text:      color("onSurface", "#4c4f69"),
		Muted:     color("onSurfaceVariant", "#6c6f85"),
		Outline:   color("outline", "#acb0be"),
		Primary:   color("primary", "#8839ef"),
		OnPrimary: color("onPrimary", "#ffffff"),
		Divider:   color("outlineVariant", color("outline", "#acb0be")),
		Secondary: color("secondary", color("onSurfaceVariant", "#6c6f85")),
		CodeBg:    color("tertiaryContainer", color("surfaceContainer", "#e6e9ef")),
		OnCode:    color("onTertiaryContainer", color("onSurface", "#4c4f69")),
		//nolint:gosec // our own font stacks, or the defaults below
		Font: template.CSS(color("font", "-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif")),
		//nolint:gosec // our own font stacks, or the defaults below
		Mono: template.CSS(color("mono", "'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace")),
	}
	// An integrator's logo arrives here as cid: (InlineLogo); Meerkat's own
	// mark is not carried in mail (a mailed sentinel is Meerkat lore, not the
	// app's).
	if !brand.Meerkat && brand.LogoURL != "" {
		data.LogoURL = template.URL(brand.LogoURL) //nolint:gosec // cid: of our own part, or a store-sanitized URI
	}
	var b bytes.Buffer
	if err := shell.Execute(&b, data); err != nil {
		// The template is a constant and the data is strings, so this cannot
		// happen - but a mail that falls back to text beats a mail that panics.
		return "<pre>" + html.EscapeString(renderText(brand, spec)) + "</pre>"
	}
	return b.String()
}
