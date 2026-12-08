package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"

	"github.com/softwarity/meerkat/internal/appmail"
	"github.com/softwarity/meerkat/internal/store"
)

// Application mail (NOTIF-06) on the control plane: where an administrator
// turns it on, says which services may send, and tries a message out. The
// services send on the internal plane (internalplane.go).
//
// Mounted on every image, and answering 404 on the community one, like the
// notifications: the screen asks whether the feature is here before drawing
// its button.

func (a *API) registerAppMail(mux Mux) {
	mux.Handle("GET /api/settings/mail-relay/application", a.infraAdmin(a.appMailLinked(a.getAppMail)))
	mux.Handle("PUT /api/settings/mail-relay/application", a.infraAdmin(a.appMailLinked(a.putAppMail)))
	// The playground: one message, sent exactly as a service's would be - the
	// same checks, the same refusals, the same relay - with the administrator
	// as its sender.
	mux.Handle("POST /api/settings/mail-relay/application/try", a.infraAdmin(a.appMailLinked(a.tryAppMail)))
}

// appMailLinked refuses on an image that does not carry application mail.
func (a *API) appMailLinked(next userHandler) userHandler {
	return func(w http.ResponseWriter, r *http.Request, actor store.User) {
		if a.AppMail == nil {
			writeErr(w, http.StatusNotFound, "application mail is part of the Enterprise edition, and this is the Community edition")
			return
		}
		next(w, r, actor)
	}
}

// mailDoor is the application mail API on the internal plane.
func (a *API) mailDoor() door {
	return door{scope: store.ScopeMail, where: "Mail relay, Application mail",
		access: func(ctx context.Context) store.InternalAccess { return a.st.AppMail(ctx).Access }}
}

// appMailBodyLimit is the most a request may weigh: the message's bound, and
// room for what carries it (the JSON's escaping, the multipart boundaries).
func appMailBodyLimit(maxBytes int) int64 { return int64(maxBytes)*5/4 + 256<<10 }

// The parts of a multipart message: the message itself, as JSON, and one part
// per file.
const (
	appMailMessagePart = "message"
	appMailFilePart    = "attachments"
)

// readAppMail reads a request by what its content type says it is: a message
// alone (application/json), or a message and its files (multipart/form-data).
func readAppMail(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, []appmail.File, error) {
	body := http.MaxBytesReader(w, r.Body, limit)
	kind, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch kind {
	case "application/json":
		raw, err := io.ReadAll(body)
		return raw, nil, err
	case "multipart/form-data":
	default:
		return nil, nil, &appmail.Refusal{Status: http.StatusUnsupportedMediaType, Message: fmt.Sprintf(
			"content type %q is not one a message is sent in: application/json for a message alone, "+
				"multipart/form-data for a message and its files (the JSON as the part %q, each file as a part %q)",
			r.Header.Get("Content-Type"), appMailMessagePart, appMailFilePart)}
	}
	var raw []byte
	var files []appmail.File
	seen := false
	parts := multipart.NewReader(body, params["boundary"])
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		content, err := io.ReadAll(part)
		if err != nil {
			return nil, nil, err
		}
		switch part.FormName() {
		case appMailMessagePart:
			if seen {
				return nil, nil, &appmail.Refusal{Status: http.StatusBadRequest, Field: appMailMessagePart,
					Message: "the part \"" + appMailMessagePart + "\" is sent twice: a request is one message"}
			}
			raw, seen = content, true
		case appMailFilePart:
			files = append(files, appmail.File{Name: part.FileName(), Type: part.Header.Get("Content-Type"), Content: content})
		default:
			return nil, nil, &appmail.Refusal{Status: http.StatusBadRequest, Field: part.FormName(), Message: fmt.Sprintf(
				"unknown part %q: a multipart message holds the part %q (the message, as JSON) and one part %q per file",
				part.FormName(), appMailMessagePart, appMailFilePart)}
		}
	}
	if !seen {
		return nil, nil, &appmail.Refusal{Status: http.StatusBadRequest, Field: appMailMessagePart,
			Message: "the part \"" + appMailMessagePart + "\" is missing: it holds the message, as JSON (to, subject, text or html)"}
	}
	return raw, files, nil
}

// sendAppMail is the internal plane's handler: one message, the relay's
// verdict as the answer.
func (a *API) sendAppMail(w http.ResponseWriter, r *http.Request, _ store.User) {
	c := callerOf(r)
	a.answerAppMail(w, r, appmail.Caller{Identity: c.Identity, Via: c.Via, Addr: c.Addr})
}

func (a *API) tryAppMail(w http.ResponseWriter, r *http.Request, actor store.User) {
	a.answerAppMail(w, r, appmail.Caller{Identity: actor.Username, Via: store.CallerConsole})
}

func (a *API) answerAppMail(w http.ResponseWriter, r *http.Request, from appmail.Caller) {
	limit := appMailBodyLimit(a.st.AppMail(r.Context()).MaxBytes)
	raw, files, err := readAppMail(w, r, limit)
	if err != nil {
		var rf *appmail.Refusal
		if errors.As(err, &rf) {
			writeJSON(w, rf.Status, refusalOut{Error: rf.Message, Field: rf.Field})
			return
		}
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, refusalOut{Error: "the message is larger than this " +
				"gateway takes, attachments included (Infra, Mail relay, Application mail)"})
			return
		}
		writeErr(w, http.StatusBadRequest, "malformed message: "+err.Error())
		return
	}
	sent, err := a.AppMail.Send(r.Context(), raw, files, from)
	if err != nil {
		var rf *appmail.Refusal
		if errors.As(err, &rf) {
			writeJSON(w, rf.Status, refusalOut{Error: rf.Message, Field: rf.Field})
			return
		}
		a.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

// appMailView is the setting and what the drawer needs around it.
type appMailView struct {
	Enabled      bool               `json:"enabled"`
	Access       internalAccessView `json:"access"`
	MaxBytes     int                `json:"maxBytes"`
	AccountsOnly bool               `json:"accountsOnly"`
	// Path is where the services send, on the internal plane.
	Path string `json:"path"`
	// Relay says a relay is configured: without one, nothing leaves.
	Relay bool `json:"relay"`
	// Tokens are the theme tokens an HTML body may carry, valued now.
	Tokens []appmail.Token `json:"tokens"`
	// The bounds of MaxBytes, for the form.
	MinBytes   int `json:"minBytes"`
	LimitBytes int `json:"limitBytes"`
}

func (a *API) getAppMail(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx := r.Context()
	m := a.st.AppMail(ctx)
	modes := []string{store.InternalAccessNone, store.InternalAccessToken}
	if a.onKubernetes() {
		modes = append(modes, store.InternalAccessCluster)
	}
	tokens := a.AppMail.Tokens(ctx)
	if tokens == nil {
		tokens = []appmail.Token{}
	}
	writeJSON(w, http.StatusOK, appMailView{
		Enabled: m.Enabled, MaxBytes: m.MaxBytes, AccountsOnly: m.AccountsOnly,
		Access: internalAccessView{InternalAccess: m.Access, Modes: modes, Editable: true},
		Path:   appmail.InternalPath, Relay: a.st.GetSMTP(ctx).Configured(), Tokens: tokens,
		MinBytes: store.AppMailMinMaxBytes, LimitBytes: store.AppMailLimitMaxBytes,
	})
}

func (a *API) putAppMail(w http.ResponseWriter, r *http.Request, actor store.User) {
	var in store.AppMailSettings
	if err := decodeStrict(r, &in); err != nil {
		writeErr(w, bodyStatus(err), "malformed application mail settings: "+err.Error())
		return
	}
	if err := store.SanitizeAppMail(&in); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if in.Access.Mode == store.InternalAccessCluster && !a.onKubernetes() {
		writeErr(w, http.StatusUnprocessableEntity,
			"mode cluster checks a ServiceAccount token with the Kubernetes API, and this gateway does not "+
				"run on Kubernetes: allowed here are "+store.InternalAccessNone+" and "+store.InternalAccessToken)
		return
	}
	ctx := r.Context()
	before := a.st.AppMail(ctx)
	if err := a.st.SetAppMail(ctx, in); err != nil {
		a.internal(w, err)
		return
	}
	a.auditUpdate(ctx, actor, "settings.application-mail", "settings", "", "", "", before, in)
	a.getAppMail(w, r, actor)
}
