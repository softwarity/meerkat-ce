package routing

import (
	"fmt"
	"strings"
)

// pathPattern matches request paths segment by segment. Supported syntax:
//
//	/api/users          exact segments
//	/api/users/{id}     {name} matches exactly one segment
//	/static/**          ** (last segment only) matches zero or more segments
//
// Matching is on segment boundaries - /demo/** matches /demo and /demo/x,
// never /demolition.
type pathPattern struct {
	raw      string
	segments []string
	tail     bool // trailing **
}

func compilePathPattern(raw string) (pathPattern, error) {
	if !strings.HasPrefix(raw, "/") {
		return pathPattern{}, fmt.Errorf("path pattern %q must start with /", raw)
	}
	segs := splitPath(raw)
	p := pathPattern{raw: raw, segments: segs}
	for i, s := range segs {
		switch {
		case s == "**":
			if i != len(segs)-1 {
				return pathPattern{}, fmt.Errorf("path pattern %q: ** is only allowed as the last segment", raw)
			}
			p.tail = true
			p.segments = segs[:i]
		case s == "":
			return pathPattern{}, fmt.Errorf("path pattern %q has an empty segment", raw)
		case strings.HasPrefix(s, "{") != strings.HasSuffix(s, "}"):
			return pathPattern{}, fmt.Errorf("path pattern %q: malformed variable segment %q", raw, s)
		}
	}
	return p, nil
}

// match walks the path segment by segment WITHOUT cutting it into a slice.
//
// This runs once per route on every request, and splitPath allocates. On a
// table of two hundred routes that was two hundred slices built from the same
// string to answer the same question, and a profile of route selection put
// 82% of everything it allocated in strings.Split. The walk below is the same
// comparison with an index instead of a slice: same segment boundaries, same
// treatment of an empty segment, nothing on the heap.
func (p pathPattern) match(path string) bool {
	rest := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
	if rest == "" {
		// No segments at all: only a pattern that wants none can take it,
		// tail or no tail - "/api/**" does not match "/".
		return len(p.segments) == 0
	}
	// `more` and not `rest != ""`: a rest of "/" still holds ONE segment, an
	// empty one, and "///" against "/{x}" is where the difference shows. The
	// slice this replaces counted that segment, so this has to as well.
	more := true
	for _, want := range p.segments {
		if !more {
			return false // the path ran out before the pattern did
		}
		var seg string
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			seg, rest = rest[:i], rest[i+1:]
		} else {
			seg, rest, more = rest, "", false
		}
		// A segment is compared WITHOUT its ;parameters: a Java servlet
		// container serves /api/admin;x/users as /api/admin/users, so that is
		// the path a rule has to see, or a route written to shut
		// /api/admin/** is walked around with one semicolon. The upstream
		// still receives the path as sent. A pattern that spells a ; itself
		// is compared as written.
		if !strings.Contains(want, ";") {
			seg = withoutParams(seg)
		}
		// A variable segment takes whatever is there, including an empty one:
		// splitPath yields one for "//", and the two must agree.
		if !strings.HasPrefix(want, "{") && seg != want {
			return false
		}
	}
	// The pattern is satisfied. Without a tail the path has to end here too.
	return p.tail || !more
}

// withoutParams is a segment with its ;parameters removed ("admin;x" gives
// "admin"), the way a servlet container reads it.
func withoutParams(seg string) string {
	if i := strings.IndexByte(seg, ';'); i >= 0 {
		return seg[:i]
	}
	return seg
}

// HasDotSegment says whether a path holds a "." or ".." segment once each
// segment's ;parameters are removed: "/a/../b", "/a/..;/b", "/a/.;x/b".
//
// The gateway refuses such a path outright. Go does not resolve them, and a
// rule matched on "/api/public/..;/admin/users" sees a path under /api/public
// while a servlet container behind it serves /api/admin/users: the route
// chosen and the resource served would not be the same.
func HasDotSegment(path string) bool {
	for path != "" {
		var seg string
		if i := strings.IndexByte(path, '/'); i >= 0 {
			seg, path = path[:i], path[i+1:]
		} else {
			seg, path = path, ""
		}
		if seg = withoutParams(seg); seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

// splitPath cuts a path into segments, ignoring a single trailing slash
// ("/demo/" and "/demo" are the same route from a user's point of view).
func splitPath(path string) []string {
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

// CompiledPath is an exported, precompiled path matcher for callers outside the
// package (endpoint-level security precompiles each OpenAPI operation path at
// reload time). It wraps the internal pathPattern so the matching semantics
// stay identical to route predicates: {name} matches one segment, ** a tail.
type CompiledPath struct{ p pathPattern }

// CompilePath compiles an OpenAPI operation path template (e.g. /users/{id})
// into a reusable matcher. Operation paths never carry a ** tail, but the same
// engine handles them.
func CompilePath(raw string) (CompiledPath, error) {
	p, err := compilePathPattern(raw)
	return CompiledPath{p}, err
}

// Match reports whether a concrete request path satisfies the template.
func (c CompiledPath) Match(path string) bool { return c.p.match(path) }

// CountSegments is how many segments a path holds, the way splitPath cuts it -
// without cutting it.
//
// Allocation-free, because it runs per request: whoever indexes operations by
// their length has to ask this of every incoming path, and building a slice to
// count its length is the mistake pathPattern.match was just relieved of.
func CountSegments(path string) int {
	rest := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
	if rest == "" {
		return 0
	}
	n := 1
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' {
			n++
		}
	}
	return n
}

// StripSegments removes the first n segments of a path - the strip-prefix
// filter. Stripping more segments than the path has yields "/".
//
// Walked rather than split, for the same reason pathPattern.match is: this runs
// PER REQUEST in three places - the strip-prefix filter on the way to the
// upstream, the per-endpoint guard mapping a path back to its OpenAPI
// coordinate, and naming the operation a request was. Splitting cost a slice
// and a join every time, and the answer is almost always a slice of the path
// that came in: the separator the walk stops on IS the "/" the answer starts
// with, so there is nothing to build.
//
// The coordinates are splitPath's, exactly: one leading and one trailing "/"
// are not separators, and TestStripSegmentsMatchesSplitting holds the two
// implementations to the same answers.
func StripSegments(path string, n int) string {
	start, end := 0, len(path)
	if end > 0 && path[0] == '/' {
		start = 1
	}
	if end > start && path[end-1] == '/' {
		end--
	}
	if start >= end {
		return "/" // no segments at all
	}
	i := start
	for k := 0; k < n; k++ {
		j := strings.IndexByte(path[i:end], '/')
		if j < 0 {
			return "/" // asked for more segments than there are
		}
		i += j + 1
	}
	if i > 0 && path[i-1] == '/' {
		return path[i-1 : end]
	}
	// A path with no leading slash, which no request has: the only case where
	// the answer is not already in the string.
	return "/" + path[i:end]
}

// PathPrefixes returns the LITERAL head of each path pattern the specs carry:
// the segments before the first variable or **. "/app/**" gives "/app",
// "/a/{id}/b" gives "/a", "/**" gives "" (nothing is literal).
//
// It exists for the locale path mechanism, which inserts the language AFTER
// what the route matched on: a request the predicate accepted as /app/route
// must reach its upstream as /app/fr/route, not /fr/app/route - the upstream
// serves the application, and the application lives under /app.
func PathPrefixes(specs []Spec) []string {
	var out []string
	for _, spec := range specs {
		if spec.Type != "path" {
			continue
		}
		for _, raw := range allStrings(spec.Args, "patterns") {
			var head []string
			for _, seg := range splitPath(raw) {
				if seg == "**" || strings.HasPrefix(seg, "{") {
					break
				}
				head = append(head, seg)
			}
			if len(head) > 0 {
				out = append(out, "/"+strings.Join(head, "/"))
			}
		}
	}
	return out
}

// PathHeads is PathPrefixes kept apart per path predicate, with "/" for a
// pattern that has nothing literal ("/**", "/{tenant}/x"): the places a route
// serves, as the OIDC provider reads them to know where an application behind
// it may receive its sign-in. One list per predicate because predicates are
// AND - a route under two of them lives where both agree - and patterns in
// one list are OR.
func PathHeads(specs []Spec) [][]string {
	var out [][]string
	for _, spec := range specs {
		if spec.Type != "path" {
			continue
		}
		var heads []string
		for _, raw := range allStrings(spec.Args, "patterns") {
			var head []string
			for _, seg := range splitPath(raw) {
				if seg == "**" || strings.HasPrefix(seg, "{") {
					break
				}
				head = append(head, seg)
			}
			heads = append(heads, "/"+strings.Join(head, "/"))
		}
		out = append(out, heads)
	}
	return out
}

// HostNames is what the host predicates accept, one list per predicate (AND
// between them), lower-cased: exact names and *.suffix wildcards, as written.
func HostNames(specs []Spec) [][]string {
	var out [][]string
	for _, spec := range specs {
		if spec.Type != "host" {
			continue
		}
		var names []string
		for _, h := range allStrings(spec.Args, "hosts") {
			names = append(names, strings.ToLower(h))
		}
		out = append(out, names)
	}
	return out
}

// HostMatches says whether host (a name, no port) is one the host predicate
// names accept: the predicate's own rule, a wildcard covering subdomains only.
func HostMatches(names []string, host string) bool {
	host = strings.ToLower(host)
	for _, want := range names {
		if suffix, ok := strings.CutPrefix(want, "*."); ok {
			if strings.HasSuffix(host, "."+suffix) {
				return true
			}
		} else if host == want {
			return true
		}
	}
	return false
}

// allStrings reads a string-list argument in the three shapes a spec may carry
// it (one string, []any from JSON, []string from Go).
func allStrings(args map[string]any, key string) []string {
	switch v := args[key].(type) {
	case string:
		if s := strings.TrimSpace(v); s != "" {
			return []string{s}
		}
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case []string:
		var out []string
		for _, s := range v {
			if strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

// MatchPrefix is the static head a client's path must carry to enter a route
// ("/demo/**" -> "/demo"): the first path predicate's patterns, each cut at the
// first segment that matches more than itself, and then the head they all
// share - a route on "/api/orders/**" and "/api/shipments/**" is mounted on
// "/api", not on whichever of the two was written first. It is where a
// route's own documents live publicly - the spec it serves, and the base its
// operations are reachable from - so the gateway and the console must compute
// it the same way, from here.
func MatchPrefix(specs []Spec) string {
	for _, spec := range specs {
		if spec.Type != "path" {
			continue
		}
		patterns := allStrings(spec.Args, "patterns")
		if len(patterns) == 0 {
			break
		}
		var common []string
		for i, pattern := range patterns {
			var head []string
			for _, seg := range splitPath(pattern) {
				if strings.ContainsAny(seg, "*{") {
					break
				}
				head = append(head, seg)
			}
			if i == 0 {
				common = head
				continue
			}
			n := 0
			for n < len(common) && n < len(head) && common[n] == head[n] {
				n++
			}
			common = common[:n]
		}
		if len(common) == 0 {
			return ""
		}
		return "/" + strings.Join(common, "/")
	}
	return ""
}

// Vars returns the {variables} of the pattern as path holds them, nil when the
// path does not match - what an audited call reads its path fields from.
func (c CompiledPath) Vars(path string) map[string]string {
	if !c.p.match(path) {
		return nil
	}
	segs := splitPath(path)
	vars := map[string]string{}
	for i, want := range c.p.segments {
		if i < len(segs) && strings.HasPrefix(want, "{") {
			vars[strings.TrimSuffix(strings.TrimPrefix(want, "{"), "}")] = withoutParams(segs[i])
		}
	}
	return vars
}
