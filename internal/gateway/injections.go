package gateway

import (
	"bytes"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	filtering "github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
)

// A UI route's own CSS and JavaScript (store.Injection), turned into what the
// page receives: one fragment per place, the blocks in the route's order, and
// a file linked from RouteAssetPath rather than pasted in - the browser
// caches it, and a page does not carry the same 200 KB on every load.

// injectionFilters are the response filters writing a route's blocks. A block
// naming a file the route does not have is left out: the route still serves,
// and the console lists the file as missing.
func injectionFilters(routeID string, list []store.Injection, files []store.RouteFile) []routing.ResponseFilter {
	byName := make(map[string]store.RouteFile, len(files))
	for _, f := range files {
		byName[f.Name] = f
	}
	frags := map[string]*bytes.Buffer{}
	for _, in := range list {
		tag := injectionTag(routeID, in, byName)
		if tag == "" {
			continue
		}
		b := frags[in.Position]
		if b == nil {
			b = &bytes.Buffer{}
			frags[in.Position] = b
		}
		b.WriteString(tag)
	}
	var out []routing.ResponseFilter
	if b := frags[store.InjectHeadStart]; b != nil {
		out = append(out, filtering.InjectAfterHead(b.String()))
	}
	if b := frags[store.InjectHeadEnd]; b != nil {
		out = append(out, filtering.InjectBeforeHeadEnd(b.String()))
	}
	if b := frags[store.InjectBodyEnd]; b != nil {
		out = append(out, filtering.InjectAtBodyEnd(b.String()))
	}
	return out
}

func injectionTag(routeID string, in store.Injection, files map[string]store.RouteFile) string {
	if in.File == "" {
		if strings.TrimSpace(in.Code) == "" {
			return ""
		}
		if in.Kind == store.InjectCSS {
			return "<style>\n" + in.Code + "\n</style>\n"
		}
		open := "<script>"
		if in.Load == store.LoadModule {
			open = `<script type="module">`
		}
		return open + "\n" + in.Code + "\n</script>\n"
	}
	f, ok := files[in.File]
	if !ok {
		return ""
	}
	src := html.EscapeString(routeAssetURL(routeID, f))
	if in.Kind == store.InjectCSS {
		return `<link rel="stylesheet" href="` + src + `">` + "\n"
	}
	attr := ""
	switch in.Load {
	case store.LoadDefer:
		attr = " defer"
	case store.LoadAsync:
		attr = " async"
	case store.LoadModule:
		attr = ` type="module"`
	}
	return `<script src="` + src + `"` + attr + "></script>\n"
}

// routeAssetURL names a file by its content as well as its name: the version
// changes with the bytes, so the file can be cached for good.
func routeAssetURL(routeID string, f store.RouteFile) string {
	segs := strings.Split(f.Name, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	v := f.SHA
	if len(v) > 12 {
		v = v[:12]
	}
	return store.RouteAssetPath + url.PathEscape(routeID) + "/" + strings.Join(segs, "/") + "?v=" + v
}

// injectedFiles is what RouteAssetPath may serve for a route: the files its
// blocks name, and only those - a file uploaded on a route is not public
// because it exists.
func injectedFiles(r store.Route, files []store.RouteFile) map[string]store.RouteFile {
	if !r.IsUI || r.UI == nil {
		return nil
	}
	named := map[string]bool{}
	for _, in := range store.Active(r.UI.Injections) {
		if in.File != "" {
			named[in.File] = true
		}
	}
	var out map[string]store.RouteFile
	for _, f := range files {
		if named[f.Name] {
			if out == nil {
				out = map[string]store.RouteFile{}
			}
			out[f.Name] = f
		}
	}
	return out
}

// routeAssets is what RouteAssetPath serves for one route: the files its
// blocks name, and the two things that decide who may read them - the same
// as for the page that links them.
type routeAssets struct {
	files map[string]store.RouteFile
	// hosts are the route's host predicates (routing.HostNames): a file is
	// served on the names the route itself answers on, and nowhere else.
	hosts [][]string
	// access is the route's rule. A page behind a rule links its files from
	// that page; whoever may not open the page may not read them either.
	access store.Access
}

// onHost says whether the request arrived on a name the route answers on. A
// route with no host predicate answers on every name.
func (a routeAssets) onHost(req *http.Request) bool {
	host := req.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	for _, names := range a.hosts {
		if !routing.HostMatches(names, host) {
			return false
		}
	}
	return true
}

// serveRouteAsset answers RouteAssetPath<route id>/<name>, on the route's own
// hosts and under the route's own access rule: the file is a piece of the
// page that links it, and it is read on the same terms. Cached for a year
// when the version matches - the URL changes with the content - and
// revalidated by its ETag otherwise; privately when the route has a rule, so
// no shared cache hands it to somebody the rule would turn away.
func (rt *Router) serveRouteAsset(w http.ResponseWriter, req *http.Request) {
	rest := strings.TrimPrefix(req.URL.Path, store.RouteAssetPath)
	routeID, name, _ := strings.Cut(rest, "/")
	rt.mu.RLock()
	a, ok := rt.assets[routeID]
	f, named := a.files[name]
	rt.mu.RUnlock()
	// Another host, or a file the route does not name: the same 404, so a
	// name the route does not answer on learns nothing about its files.
	if !ok || !named || !a.onHost(req) {
		http.NotFound(w, req)
		return
	}
	if !a.access.Empty() {
		// A running UI test poses its identity on the tested route's files
		// as on its pages, or the test would be judged on the developer.
		hit := rt.applyUISim(req, routeID)
		d, ok := rt.sessionIdentity(hit)
		who := rt.caller(hit, d, ok)
		if !ok || !a.access.Grants(who) {
			// A file is never a page to be sent to: the plain refusal.
			rt.refuse(w, hit, a.access, false, ok, who, d.UserID)
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", f.ContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	// A document opened from here - an HTML page, an SVG image, an XML file
	// with a stylesheet - would run its scripts on the route's origin, with
	// the visitor's session. Sandboxed, it is a unique origin with no script:
	// still readable, harmless. A stylesheet or a script the page links is
	// unaffected (a policy on a subresource does not apply to it).
	if documentType(f.ContentType) {
		h.Set("Content-Security-Policy", "sandbox")
	}
	h.Set("ETag", `"`+f.SHA+`"`)
	scope := "public"
	if !a.access.Empty() {
		scope = "private"
	}
	if v := req.URL.Query().Get("v"); v != "" && strings.HasPrefix(f.SHA, v) {
		h.Set("Cache-Control", scope+", max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", scope+", max-age=0, must-revalidate")
	}
	http.ServeContent(w, req, "", time.Unix(f.UpdatedAt, 0), bytes.NewReader(f.Data))
}

// documentType says whether a browser opening a file of that Content-Type
// renders it as a document that can run script: HTML, XHTML, SVG and every
// XML type.
func documentType(contentType string) bool {
	mt, _, _ := strings.Cut(contentType, ";")
	mt = strings.ToLower(strings.TrimSpace(mt))
	switch mt {
	case "text/html", "application/xhtml+xml", "image/svg+xml", "text/xml", "application/xml", "text/xsl":
		return true
	}
	return strings.HasSuffix(mt, "+xml")
}
