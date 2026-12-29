package gateway

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
)

// AppAnswer is what an application answered a call the gateway made to it by
// itself.
type AppAnswer struct {
	Status int
	Header http.Header
	Body   []byte
	// Route is the route the call went through, by id and name.
	RouteID   string
	RouteName string
}

// RouteServing names the enabled route that serves address - an address of an
// application as its people see it, on the public side of the gateway - the
// first in matching order, whatever its access rule. ok is false when no
// route does: the address is not one of this gateway's.
func (rt *Router) RouteServing(address string) (id, name string, ok bool) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	probe, err := http.NewRequest(http.MethodGet, "http://gateway.internal"+u.RequestURI(), nil)
	if err != nil {
		return "", "", false
	}
	probe.Host = u.Host
	rt.mu.RLock()
	routes := rt.routes
	rt.mu.RUnlock()
	for i := range routes {
		if routes[i].preds.Match(probe) {
			return routes[i].id, routes[i].name, true
		}
	}
	return "", "", false
}

// CallApplication calls an application at an address of its own, as the
// gateway and not as a person: reading the document it publishes about
// itself, telling it that a session ended. The address is a public one, and
// the call does not leave the gateway to reach it: it goes, in process,
// through routeID - which must be the route serving the address - so the
// route's filters and its real upstream apply, and its access rule does not.
// That rule gates people; nobody is calling here.
//
// The answer is read up to limit bytes; a longer one is an error.
func (rt *Router) CallApplication(ctx context.Context, routeID, method, address, contentType string, body []byte, limit int) (AppAnswer, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return AppAnswer{}, fmt.Errorf("%q is not an address", address)
	}
	id, name, ok := rt.RouteServing(address)
	if !ok || id != routeID {
		return AppAnswer{}, fmt.Errorf("%s is not served by the route it was expected under", address)
	}
	// Marked as the gateway's own call to this one route (the mark a spec
	// read carries): its gates let it through, and any other route the
	// request could land on gates it as it gates anybody.
	req, err := http.NewRequestWithContext(WithSpecRead(ctx, routeID), method,
		"http://gateway.internal"+u.RequestURI(), bytes.NewReader(body))
	if err != nil {
		return AppAnswer{}, err
	}
	req.Host = u.Host
	// The address is the one a browser would use: called in https, the
	// application is told so (X-Forwarded-Proto), as it is for its people.
	if u.Scheme == "https" {
		req.TLS = &tls.ConnectionState{}
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	rec := &appRecorder{header: http.Header{}, status: http.StatusOK, limit: limit}
	rt.ServeHTTP(rec, req)
	if rec.over {
		return AppAnswer{}, fmt.Errorf("%s answered more than %d bytes", address, limit)
	}
	return AppAnswer{Status: rec.status, Header: rec.header, Body: rec.buf.Bytes(), RouteID: id, RouteName: name}, nil
}

// appRecorder captures an in-process answer, bounded.
type appRecorder struct {
	header http.Header
	status int
	buf    bytes.Buffer
	limit  int
	over   bool
}

func (r *appRecorder) Header() http.Header { return r.header }
func (r *appRecorder) WriteHeader(code int) {
	if code >= 200 {
		r.status = code
	}
}
func (r *appRecorder) Write(p []byte) (int, error) {
	if r.buf.Len()+len(p) > r.limit {
		r.over = true
		return len(p), nil
	}
	return r.buf.Write(p)
}

// BehindRoute is the application's own address behind an address people use:
// https://app.example.com/app/about.json, served by a route under /app that
// takes one segment off and forwards to http://app.apps.svc:8080, is
// http://app.apps.svc:8080/about.json. The route is the one serving the
// address, whatever its access rule: this tells where an address leads, it
// calls nothing.
//
// ok is false when no enabled route serves the address, when its upstream is
// not an address (a route that answers by itself), or when the route rewrites
// the path in a way that is not a prefix taken off or put on: where the
// request lands is then not something to tell from the address alone. The
// address must be written plainly: no credentials, no fragment, no encoded
// character a route would read one way and a comparison another.
func (rt *Router) BehindRoute(ctx context.Context, public string) (inside string, ok bool) {
	u, err := url.Parse(public)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") ||
		u.User != nil || u.Fragment != "" || u.RawPath != "" || strings.Contains(public, "#") {
		return "", false
	}
	probe, err := http.NewRequest(http.MethodGet, "http://gateway.internal"+u.RequestURI(), nil)
	if err != nil {
		return "", false
	}
	probe.Host = u.Host
	var id, upstream string
	rt.mu.RLock()
	for i := range rt.routes {
		if rt.routes[i].preds.Match(probe) {
			id, upstream = rt.routes[i].id, rt.routes[i].upstream
			break
		}
	}
	rt.mu.RUnlock()
	up, err := url.Parse(store.NormalizeUpstream(upstream))
	if id == "" || err != nil || up.Host == "" || (up.Scheme != "https" && up.Scheme != "http") {
		return "", false
	}
	r, err := rt.st.GetRoute(ctx, id)
	if err != nil {
		return "", false
	}
	path := u.Path
	for _, f := range r.Filters {
		switch f.Type {
		case "strip-prefix":
			n := 1
			switch v := f.Args["parts"].(type) {
			case float64:
				n = int(v)
			case int:
				n = v
			}
			path = routing.StripSegments(path, n)
		case "prefix-path":
			prefix, _ := f.Args["prefix"].(string)
			path = prefix + path
		case "rewrite-path", "set-path":
			return "", false
		}
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	inside = up.Scheme + "://" + up.Host + strings.TrimRight(up.Path, "/") + path
	if u.RawQuery != "" {
		inside += "?" + u.RawQuery
	}
	return inside, true
}
