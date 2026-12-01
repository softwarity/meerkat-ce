package auth

import (
	"net/http"
	"net/url"

	"github.com/softwarity/meerkat/internal/session"
	"github.com/softwarity/meerkat/internal/store"
)

// browserSession is the session of a PERSON at a browser: a session cookie,
// never an API token. The session manager also authenticates
// "Authorization: Bearer mk_..." (AUTH-16), which is right for a route and
// wrong for every page here: those pages act for whoever sits at the browser -
// approve an agent, register a passkey, mint a token, change a factor - and a
// token is a program holding a fraction of an account's powers. Handed one of
// these pages, a read-only token would come back with all of them.
//
// A session still owing a login step is returned as it is: the step pages need
// it. Pages that act for a person who has FINISHED signing in use signedIn.
func (h *Handler) browserSession(r *http.Request) (store.Session, error) {
	sess, err := h.sm.Resolve(r.Context(), r)
	if err != nil {
		return store.Session{}, err
	}
	if sess.TokenID != "" {
		return store.Session{}, session.ErrNoSession
	}
	return sess, nil
}

// signedIn is browserSession for a page that acts for somebody who has
// finished signing in. Anything else is answered here: nobody (or a token)
// goes to the sign-in page, a session still owing a step goes to that step.
func (h *Handler) signedIn(w http.ResponseWriter, r *http.Request) (store.Session, bool) {
	sess, err := h.browserSession(r)
	if err != nil {
		next := "/login"
		if r.Method == http.MethodGet {
			next += "?next=" + url.QueryEscape(r.URL.String())
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
		return store.Session{}, false
	}
	if sess.Pending != "" {
		http.Redirect(w, r, "/"+sess.Pending, http.StatusSeeOther)
		return store.Session{}, false
	}
	return sess, true
}
