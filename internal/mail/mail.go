// Package mail is Meerkat's outbound e-mail: one SMTP config (a gateway-wide
// setting), one Send. Pure Go (net/smtp + crypto/tls), offline-friendly - a
// missing config is a normal, explicit error, never a crash.
package mail

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

// Config is the gateway-wide SMTP setting (stored under the "smtp" key).
type Config struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// Security: "starttls" (587, default), "tls" (465, implicit), "none".
	Security string `json:"security"`
	// Auth picks HOW the relay is authenticated: "" or "password" is the
	// ordinary account and secret, "oauth2" is XOAUTH2 with a token minted by
	// client credentials. The two are separate modes with separate fields
	// rather than one generic form, because they have nothing in common: one
	// asks for a password, the other for a tenant, an application and a scope.
	//
	// The second exists because Microsoft 365 REFUSES basic SMTP AUTH outright:
	// without it a password-only client cannot send through the relay most
	// companies actually run.
	Auth     string `json:"auth"`
	Username string `json:"username"`
	Password string `json:"password"`
	// OAuth2 holds the client-credentials settings of the "oauth2" mode.
	OAuth2 OAuth2Config `json:"oauth2"`
	// From is the sender ADDRESS. It belongs to the relay, not to the product:
	// most providers refuse (or silently rewrite) a MAIL FROM that is not the
	// account they authenticated, so it is set with the transport. Empty falls
	// back to Username when that is itself an address, the common case.
	From string `json:"from"`
	// FromName is the display name in front of the address ("Meerkat" in
	// `Meerkat <no-reply@acme.io>`). THIS is the product's to choose: it is
	// what the recipient reads, and no relay constrains it.
	FromName string `json:"fromName"`
}

// The authentication modes.
const (
	// AuthNone sends without signing in: the relay recognises the gateway by
	// the address it calls from (an allow-list of IPs), as Google Workspace's
	// SMTP relay and most in-house relays do. The account is not used at all,
	// so the sender address has to be given.
	AuthNone = "none"
	// AuthPassword is the zero value: an account and a secret, sent as PLAIN
	// over TLS. What every transactional relay uses (SendGrid, Mailgun, SES,
	// Postmark), and what Gmail still accepts with an application password.
	AuthPassword = "password"
	// AuthOAuth2 is XOAUTH2: a token obtained by client credentials stands in
	// for the password. Required by Microsoft 365, which has switched basic
	// SMTP AUTH off for good.
	AuthOAuth2 = "oauth2"
)

// ValidAuth reports whether m is a known mode ("" reads as password).
func ValidAuth(m string) bool {
	return m == "" || m == AuthPassword || m == AuthOAuth2 || m == AuthNone
}

// OnlyItsModesCredentials returns c without the credentials its authentication
// mode does not use. A blank secret on a save means "keep the stored one", so
// without this a relay switched to another mode would go on carrying the old
// mode's password or client secret: never sent, but still a vault reference
// the vault counts as used, and the entry stays locked for nothing.
func (c Config) OnlyItsModesCredentials() Config {
	switch c.Auth {
	case AuthNone:
		c.Username, c.Password, c.OAuth2 = "", "", OAuth2Config{}
	case AuthOAuth2:
		c.Password = ""
	default:
		c.OAuth2 = OAuth2Config{}
	}
	return c
}

// OAuth2Config is the client-credentials grant that mints the SMTP token. The
// mailbox is Username, as in the other mode: XOAUTH2 authenticates an
// application but still sends AS someone.
type OAuth2Config struct {
	// TokenURL is the token endpoint, e.g.
	// https://login.microsoftonline.com/<tenant>/oauth2/v2.0/token
	TokenURL string `json:"tokenUrl"`
	ClientID string `json:"clientId"`
	// ClientSecret is a SECRET field (see idp.SecretFields for the same rule
	// on the authorities): a vault reference travels, a literal never does.
	ClientSecret string `json:"clientSecret"`
	// Scope defaults to Microsoft's SMTP scope, the only one anybody asks for
	// today, so the common case needs no typing.
	Scope string `json:"scope"`
}

// EffectiveScope is Scope, or Microsoft's SMTP scope when unset.
func (o OAuth2Config) EffectiveScope() string {
	if s := strings.TrimSpace(o.Scope); s != "" {
		return s
	}
	return "https://outlook.office365.com/.default"
}

// Address is the envelope sender: the explicit From, or the relay account when
// it is an address (a provider that only lets you send as yourself).
func (c Config) Address() string {
	if c.From != "" {
		return c.From
	}
	// Without a sign-in there is no account to send as: one left over from
	// another mode is not the sender.
	if c.Auth != AuthNone && strings.Contains(c.Username, "@") {
		return c.Username
	}
	return ""
}

// Sender renders the From header: the address alone, or the display name in
// front of it (RFC 2047-encoded, so an accent never breaks the header).
func (c Config) Sender() string {
	addr := c.Address()
	if addr == "" || c.FromName == "" {
		return addr
	}
	return (&netmail.Address{Name: c.FromName, Address: addr}).String()
}

// auth builds the mechanism for the configured mode. The token is minted per
// send: it is short lived, and a gateway sends few enough mails that caching
// one would buy nothing but a stale-token bug.
func (c Config) auth(ctx context.Context) (smtp.Auth, error) {
	if c.Auth == AuthOAuth2 {
		token, err := fetchToken(ctx, c.OAuth2)
		if err != nil {
			return nil, err
		}
		return xoauth2Auth{username: c.Username, token: token}, nil
	}
	return smtp.PlainAuth("", c.Username, c.Password, c.Host), nil
}

// Configured reports whether the config can send at all.
func (c Config) Configured() bool { return c.Host != "" && c.Address() != "" }

// Message is one outbound e-mail: text always, HTML optionally alongside.
type Message struct {
	To      []string
	Subject string
	Text    string
	HTML    string
	// MessageID, when set, is the Message-ID header without its angle
	// brackets: the same on every attempt at one mail, so a relay or a
	// mailbox that received it twice can tell.
	MessageID string
	// ReplyTo is where an answer goes, when it is not the sender.
	ReplyTo string
	// FromName replaces the relay's display name for this message. The
	// ADDRESS is never the message's to choose: it is the relay's.
	FromName string
	// Attachments are files that ride along; Inline are images the HTML shows
	// by cid: (the logo), which a mail client does not list as attachments.
	Attachments []Attachment
	Inline      []Attachment
}

// Attachment is one file of a message.
type Attachment struct {
	Name string
	// Type is the media type; empty reads as application/octet-stream.
	Type    string
	Content []byte
	// ContentID is what an inline image is shown by: <img src="cid:ID">.
	ContentID string
}

// SendError is a send that failed, as a queue needs to read it: the relay's
// reply code when it gave one (0 when the connection failed before any), and
// Lost when the connection went after the whole message was written but
// before the relay answered - the relay may have taken it, so sending it
// again could deliver it twice. Its text is the step that failed, as before.
type SendError struct {
	Code int
	Lost bool
	err  error
}

func (e *SendError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("mail: the relay answered %d", e.Code)
	}
	return e.err.Error()
}
func (e *SendError) Unwrap() error { return e.err }

// failed wraps the error of one step: the reply code is read from it when the
// relay gave one.
func failed(err error, lost bool, format string, args ...any) error {
	se := &SendError{err: fmt.Errorf(format+": %w", append(args, err)...)}
	var tp *textproto.Error
	if errors.As(err, &tp) {
		se.Code = tp.Code
	} else {
		se.Lost = lost
	}
	return se
}

// sendTimeout bounds a whole send when the caller set no deadline of its own:
// the connection, the handshake, the authentication and the message. A relay
// that accepts the connection and then says nothing held its caller - the
// daily digest, a queue worker - for as long as the operating system kept
// the socket. A variable so a test can wait less than a minute.
var sendTimeout = 60 * time.Second

// helloName is the name the gateway gives the relay in EHLO: the domain of the
// sender address, the one name it has that the relay knows. The machine's own
// name would be a pod name, which no relay can look up.
func helloName(sender string) string {
	if i := strings.LastIndexByte(sender, '@'); i >= 0 && i < len(sender)-1 {
		return sender[i+1:]
	}
	return "localhost"
}

// Send delivers msg through cfg. The whole exchange is bounded (sendTimeout,
// or the caller's own deadline); every failure names the step so an admin can
// act on it.
func Send(ctx context.Context, cfg Config, msg Message) error {
	if !cfg.Configured() {
		return fmt.Errorf("mail: SMTP is not configured (a host and a sender address are required; " +
			"the address defaults to the relay account when that is an e-mail)")
	}
	from, err := netmail.ParseAddress(cfg.Address())
	if err != nil {
		return fmt.Errorf("mail: bad from address %q: %w", cfg.Address(), err)
	}
	port := cfg.Port
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(cfg.Host, fmt.Sprint(port))

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, sendTimeout)
		defer cancel()
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	if cfg.Security == "tls" {
		// The implicit-TLS dial honours the context too: its handshake is
		// where a relay that accepts and never answers would hold the caller.
		td := tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}}
		conn, err = td.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return failed(err, false, "mail: connect %s", addr)
	}
	// A relay that stops answering holds nobody past the deadline.
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		_ = conn.Close()
		return failed(err, false, "mail: SMTP handshake with %s", addr)
	}
	defer func() { _ = c.Close() }()
	// Said before anything else: the library would otherwise introduce the
	// gateway as "localhost", and a relay that checks the name (Google's
	// smtp-relay does) closes the connection on it.
	if err := c.Hello(helloName(from.Address)); err != nil {
		return failed(err, false, "mail: greeting refused by %s", addr)
	}

	if cfg.Security == "" || cfg.Security == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
				return failed(err, false, "mail: STARTTLS with %s", addr)
			}
		} else if cfg.Security == "starttls" {
			return fmt.Errorf("mail: %s does not offer STARTTLS (allowed security modes: starttls, tls, none)", addr)
		}
	}
	if cfg.Auth != AuthNone && cfg.Username != "" {
		auth, err := cfg.auth(ctx)
		if err != nil {
			return err
		}
		if err := c.Auth(auth); err != nil {
			return failed(err, false, "mail: authentication refused by %s", addr)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return failed(err, false, "mail: sender refused")
	}
	for _, to := range msg.To {
		if err := c.Rcpt(to); err != nil {
			return failed(err, false, "mail: recipient %q refused", to)
		}
	}
	w, err := c.Data()
	if err != nil {
		return failed(err, false, "mail: DATA refused")
	}
	if msg.FromName != "" {
		cfg.FromName = msg.FromName
	}
	if _, err := w.Write(Build(cfg.Sender(), msg)); err != nil {
		return failed(err, false, "mail: write body")
	}
	// The end of the data: the relay's answer here is the outcome. No answer
	// at all - the connection gone - leaves it unknown.
	if err := w.Close(); err != nil {
		return failed(err, true, "mail: message refused")
	}
	// Accepted. A QUIT the relay does not answer changes nothing to that.
	_ = c.Quit()
	return nil
}

// Build renders the RFC 5322 message. The shape grows with what the message
// carries, each layer wrapping the one before:
//
//	text/plain                                    text alone
//	multipart/alternative (text, html)            both bodies
//	multipart/related (html, inline images)       the HTML and what it shows by cid:
//	multipart/mixed (body, attachments)           files riding along
//
// Bodies are quoted-printable and files base64: SMTP bounds a line at 998
// bytes and promises seven bits, and a body written as it comes keeps neither
// promise the day it holds one long line or one accent.
func Build(from string, msg Message) []byte {
	var b strings.Builder
	header := func(s string) { b.WriteString(s + "\r\n") }
	header("From: " + from)
	header("To: " + strings.Join(msg.To, ", "))
	if msg.ReplyTo != "" {
		header("Reply-To: " + msg.ReplyTo)
	}
	header("Subject: " + mime.QEncoding.Encode("utf-8", msg.Subject))
	header("Date: " + time.Now().Format(time.RFC1123Z))
	if msg.MessageID != "" {
		header("Message-ID: <" + msg.MessageID + ">")
	}
	header("MIME-Version: 1.0")

	body := textPart("text/plain", msg.Text)
	if msg.HTML != "" {
		html := textPart("text/html", msg.HTML)
		if len(msg.Inline) > 0 {
			parts := []part{html}
			for _, f := range msg.Inline {
				parts = append(parts, filePart(f, true))
			}
			html = wrap("related", "meerkat-rel-5b27e0", parts...)
		}
		body = wrap("alternative", "meerkat-alt-9d41c6", body, html)
	}
	if len(msg.Attachments) > 0 {
		parts := []part{body}
		for _, f := range msg.Attachments {
			parts = append(parts, filePart(f, false))
		}
		body = wrap("mixed", "meerkat-mix-c81f3a", parts...)
	}
	b.WriteString(body.String())
	return []byte(b.String())
}

// part is one MIME entity: its headers, and its body already encoded and
// already ending its last line.
type part struct {
	headers []string
	body    string
}

func (p part) String() string {
	return strings.Join(p.headers, "\r\n") + "\r\n\r\n" + p.body
}

// textPart is a body a person reads, quoted-printable.
func textPart(ctype, text string) part {
	var b strings.Builder
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(text))
	_ = w.Close()
	body := b.String()
	if !strings.HasSuffix(body, "\r\n") {
		body += "\r\n"
	}
	return part{headers: []string{
		`Content-Type: ` + ctype + `; charset="utf-8"`,
		"Content-Transfer-Encoding: quoted-printable",
	}, body: body}
}

// filePart is a file, base64 in lines of 76: an attachment a person saves, or
// (inline) an image the HTML shows by its Content-ID.
func filePart(f Attachment, inline bool) part {
	ctype := f.Type
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	// The name as it is: FormatMediaType writes an accent the RFC 2231 way
	// (filename*=utf-8''...), which is what a mail client reads back.
	name := f.Name
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	p := part{headers: []string{
		"Content-Type: " + mime.FormatMediaType(ctype, map[string]string{"name": name}),
		"Content-Transfer-Encoding: base64",
		"Content-Disposition: " + mime.FormatMediaType(disposition, map[string]string{"filename": name}),
	}}
	if inline && f.ContentID != "" {
		p.headers = append(p.headers, "Content-ID: <"+f.ContentID+">")
	}
	enc := base64.StdEncoding.EncodeToString(f.Content)
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	p.body = b.String()
	return p
}

// wrap puts parts between the lines of one boundary.
func wrap(kind, boundary string, parts ...part) part {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString("--" + boundary + "\r\n" + p.String())
	}
	b.WriteString("--" + boundary + "--\r\n")
	return part{headers: []string{`Content-Type: multipart/` + kind + `; boundary="` + boundary + `"`}, body: b.String()}
}
