// Package appmail is the seam of application mail (NOTIF-06): the services
// behind the gateway send e-mail through its relay, from the internal plane.
//
// The trunk holds the setting, the door and the screens' endpoints; what
// reads a message, dresses it and sends it is Enterprise code (ee/appmail),
// registered here at init. The community image links none: Linked answers
// false, and nothing of the feature runs.
package appmail

import (
	"context"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// InternalPath is where a service sends a message, on the internal plane.
const InternalPath = "/api/mail"

// Caller is who asks for a message: a service as the internal plane
// recognised it, or an administrator trying one out from the console
// (Via store.CallerConsole).
type Caller struct {
	Identity string
	Via      string
	Addr     string
}

// Name is what the trail calls it.
func (c Caller) Name() string {
	if c.Identity != "" {
		return c.Identity
	}
	return c.Addr
}

// File is one file sent with a message: a part of the multipart request, as
// the service named and typed it.
type File struct {
	Name    string
	Type    string
	Content []byte
}

// Sent is a message the relay accepted.
type Sent struct {
	// Accepted are the addresses the relay took the message for.
	Accepted []string `json:"accepted"`
	// Attachments counts the files that went with it.
	Attachments int `json:"attachments"`
}

// Refusal is a message refused, with the status to answer and the field it
// concerns when it concerns one.
type Refusal struct {
	Status  int
	Field   string
	Message string
}

func (r *Refusal) Error() string { return r.Message }

// Token is one theme token an HTML body may carry, and what it is worth now.
type Token struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Color says the value is a colour, for a screen that shows a swatch.
	Color bool `json:"color,omitempty"`
}

// Deps is what the implementation is built over.
type Deps struct {
	Store *store.Store
	// Send hands a message to the stored relay.
	Send func(ctx context.Context, msg mail.Message) error
	// Brand is the identity the built-in pages wear; Palette the active
	// theme's mail palette.
	Brand   func() mail.Brand
	Palette func(ctx context.Context) map[string]string
	// Audit writes the trail.
	Audit func(ctx context.Context, ev store.AuditEvent)
}

// Mailer is application mail.
type Mailer interface {
	// Send reads one message as a service wrote it (JSON), with the files
	// that came beside it, and sends it. A message it will not send comes
	// back as a *Refusal.
	Send(ctx context.Context, raw []byte, files []File, from Caller) (Sent, error)
	// Tokens are the theme tokens, with their value under the active theme.
	Tokens(ctx context.Context) []Token
}

// Factory builds a mailer over its dependencies.
type Factory func(Deps) Mailer

var factory Factory

// Register is called by the Enterprise implementation, at init.
func Register(f Factory) {
	if factory != nil {
		panic("appmail: a mailer is already registered")
	}
	factory = f
}

// Linked says whether this binary carries application mail.
func Linked() bool { return factory != nil }

// New builds the mailer, or nil on an image that carries none.
func New(d Deps) Mailer {
	if factory == nil {
		return nil
	}
	return factory(d)
}
