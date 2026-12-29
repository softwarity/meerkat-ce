// Package icons is the embedded Material Symbols catalogue (PORTAL-01): the
// SVGs the portal's icon picker searches, and the resolver that turns a chosen
// name into the SVG stored on a module. The data is generated from the
// @material-symbols/svg-400 npm package by console/scripts/build-icon-bank.mjs
// (`npm run icons:build`) into bank.json - nothing is fetched at runtime. An
// SVG given by hand keeps its drawing and loses everything that acts (see
// Sanitize), so a stored icon is safe to render as a CSS mask on any page.
package icons

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"io"
	"regexp"
	"sort"
	"strings"
)

//go:embed bank.json
var bankJSON []byte

// Icon is one catalogue entry: a Material Symbols name and its SVG.
type Icon struct {
	Name string `json:"name"`
	SVG  string `json:"svg"`
}

var (
	bank []Icon
	byNm map[string]string
)

func init() {
	_ = json.Unmarshal(bankJSON, &bank)
	byNm = make(map[string]string, len(bank))
	for _, i := range bank {
		byNm[i.Name] = i.SVG
	}
}

// Count is how many icons the catalogue holds (for tests and diagnostics).
func Count() int { return len(bank) }

// Lookup returns the SVG for a bare Material Symbols name.
func Lookup(name string) (string, bool) {
	svg, ok := byNm[name]
	return svg, ok
}

// Search returns up to limit icons whose name contains every whitespace- or
// underscore-separated token of the query (empty query returns the first
// `limit`). A name that STARTS with the query sorts first, so an exact-ish
// match leads the grid.
func Search(query string, limit int) []Icon {
	if limit <= 0 {
		limit = 120
	}
	q := strings.ToLower(strings.TrimSpace(query))
	tokens := strings.FieldsFunc(q, func(r rune) bool { return r == ' ' || r == '_' })

	out := make([]Icon, 0, limit)
	if len(tokens) == 0 {
		for i := 0; i < len(bank) && len(out) < limit; i++ {
			out = append(out, bank[i])
		}
		return out
	}

	type hit struct {
		icon   Icon
		prefix bool
	}
	var hits []hit
	for _, ic := range bank {
		name := ic.Name
		matched := true
		for _, t := range tokens {
			if !strings.Contains(name, t) {
				matched = false
				break
			}
		}
		if matched {
			hits = append(hits, hit{icon: ic, prefix: strings.HasPrefix(name, tokens[0])})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].prefix != hits[b].prefix {
			return hits[a].prefix // prefix matches first
		}
		return hits[a].icon.Name < hits[b].icon.Name
	})
	for i := 0; i < len(hits) && len(out) < limit; i++ {
		out = append(out, hits[i].icon)
	}
	return out
}

var (
	reViewBox  = regexp.MustCompile(`viewBox="([^"]+)"`)
	rePathD    = regexp.MustCompile(`<path\b[^>]*\sd="([^"]+)"`)
	reName     = regexp.MustCompile(`^[a-z0-9_]+$`)
	reBox      = regexp.MustCompile(`^[-+0-9.eE,\s]+$`)
	reLength   = regexp.MustCompile(`^\s*([0-9]*\.?[0-9]+)\s*(px)?\s*$`)
	reID       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.:-]*$`)
	reURL      = regexp.MustCompile(`(?i)url\(\s*(['"]?)([^)'"]*)['"]?\s*\)`)
	reInternal = regexp.MustCompile(`^#[A-Za-z_][A-Za-z0-9_.:-]*$`)
)

// Resolve turns a module's stored icon field into a safe SVG to serve, or ""
// when it is neither a known name nor a usable SVG:
//
//   - a bare Material Symbols name -> its catalogue SVG (this is the
//     "resolve the name to an SVG when saved" path);
//   - an SVG (pasted by hand, or already resolved) -> its drawing alone, so
//     no script, handler or external reference survives;
//   - anything else -> "".
//
// It is idempotent: a value it produced passes through unchanged.
func Resolve(field string) string {
	field = strings.TrimSpace(field)
	if field == "" {
		return ""
	}
	if reName.MatchString(field) {
		if svg, ok := byNm[field]; ok {
			return svg
		}
		return ""
	}
	return Sanitize(field)
}

// The elements an icon is drawn with. Everything else goes with what it
// holds: script, style, image, use, text, foreignObject, a nested svg, an
// animation. A mask and a clip path stay: a mark is often a disc with a shape
// cut out of it, and without them it came out as the square it was cut from.
var drawing = map[string]bool{
	"g": true, "defs": true, "mask": true, "clipPath": true,
	"path": true, "circle": true, "ellipse": true, "rect": true,
	"line": true, "polyline": true, "polygon": true,
}

// The ones that draw something: an icon with none of them is no icon.
var shapes = map[string]bool{
	"path": true, "circle": true, "ellipse": true, "rect": true,
	"line": true, "polyline": true, "polygon": true,
}

// The attributes kept on them: geometry, paint, and the id a mask or a clip
// path is named by. No href of any kind, no handler, no style (its
// properties among these are read into attributes).
var geometry = map[string]bool{
	"d": true, "cx": true, "cy": true, "r": true, "rx": true, "ry": true,
	"x": true, "y": true, "width": true, "height": true,
	"x1": true, "y1": true, "x2": true, "y2": true, "points": true,
	"transform": true, "pathLength": true, "id": true,
	"fill": true, "fill-rule": true, "fill-opacity": true,
	"stroke": true, "stroke-width": true, "stroke-linecap": true, "stroke-linejoin": true,
	"stroke-miterlimit": true, "stroke-dasharray": true, "stroke-dashoffset": true, "stroke-opacity": true,
	"opacity": true, "clip-rule": true, "clip-path": true, "mask": true,
	"maskUnits": true, "maskContentUnits": true, "clipPathUnits": true,
	"vector-effect": true, "paint-order": true,
}

// keptValue says whether an attribute's value may be written back: an id
// that is a name, and a value that references nothing outside the drawing
// (url(#id) only, the form a mask, a clip path or a paint server takes).
func keptValue(name, v string) bool {
	if name == "id" {
		return reID.MatchString(v)
	}
	l := strings.ToLower(v)
	if strings.Contains(l, "javascript:") || strings.Contains(l, "expression(") {
		return false
	}
	for _, m := range reURL.FindAllStringSubmatch(v, -1) {
		if !reInternal.MatchString(strings.TrimSpace(m[2])) {
			return false
		}
	}
	// An url( the pattern above did not read whole is not written back.
	return strings.Count(l, "url(") == len(reURL.FindAllString(v, -1))
}

// Sanitize keeps the drawing of an SVG and nothing that acts: the elements in
// drawing, their attributes in geometry, references inside the drawing only,
// under a rebuilt <svg> that carries the viewBox alone. It returns "" for
// markup with no viewBox (nor a plain width and height to make one) or with
// nothing drawn. Markup that does not parse keeps its paths, as before.
func Sanitize(svg string) string {
	dec := xml.NewDecoder(strings.NewReader(svg))
	var b bytes.Buffer
	root, skip, drawn := false, 0, false
	// The element whose start tag is written but not yet closed by ">": it
	// ends as <x/> if nothing comes in it.
	open := false
	var stack []string
	for {
		tok, err := dec.Token()
		if err == io.EOF && root && len(stack) == 0 {
			break
		}
		if err != nil {
			return pathsOnly(svg)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if skip > 0 || (root && len(stack) == 0) {
				// Inside what is dropped, or past the closing </svg>.
				skip++
				continue
			}
			if !root {
				if t.Name.Local != "svg" {
					return ""
				}
				box := viewBox(t.Attr)
				if box == "" {
					return ""
				}
				b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="`)
				escape(&b, box)
				b.WriteString(`">`)
				root = true
				stack = append(stack, "svg")
				continue
			}
			if !drawing[t.Name.Local] {
				skip = 1
				continue
			}
			if open {
				b.WriteString(">")
			}
			b.WriteString("<" + t.Name.Local)
			for _, a := range attributes(t.Attr) {
				b.WriteString(" " + a.Name.Local + `="`)
				escape(&b, a.Value)
				b.WriteString(`"`)
			}
			open = true
			stack = append(stack, t.Name.Local)
			if shapes[t.Name.Local] {
				drawn = true
			}
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if len(stack) == 0 {
				return pathsOnly(svg)
			}
			name := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if open {
				b.WriteString("/>")
				open = false
				continue
			}
			b.WriteString("</" + name + ">")
		}
	}
	if !drawn {
		return ""
	}
	return b.String()
}

// viewBox is the root's viewBox, or one made of a plain width and height
// (a number, in px or without a unit): what an editor exports without one.
func viewBox(attrs []xml.Attr) string {
	var w, h string
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "viewBox":
			if v := strings.TrimSpace(a.Value); v != "" && reBox.MatchString(v) {
				return strings.Join(strings.Fields(strings.ReplaceAll(v, ",", " ")), " ")
			}
			return ""
		case "width":
			w = a.Value
		case "height":
			h = a.Value
		}
	}
	mw, mh := reLength.FindStringSubmatch(w), reLength.FindStringSubmatch(h)
	if mw == nil || mh == nil {
		return ""
	}
	return "0 0 " + mw[1] + " " + mh[1]
}

// attributes are the ones kept on a drawing element, in their order, a style
// attribute's properties among geometry taking the place of the attribute of
// the same name (a style wins over a presentation attribute in SVG too).
func attributes(attrs []xml.Attr) []xml.Attr {
	var out []xml.Attr
	set := func(name, v string) {
		// One space wherever there were several or a line break: the same
		// drawing, written back the same way every time.
		v = strings.Join(strings.Fields(v), " ")
		if !geometry[name] || !keptValue(name, v) {
			return
		}
		for i := range out {
			if out[i].Name.Local == name {
				out[i].Value = v
				return
			}
		}
		out = append(out, xml.Attr{Name: xml.Name{Local: name}, Value: v})
	}
	var style string
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue // xlink:href, xml:space, a namespace declaration
		}
		if a.Name.Local == "style" {
			style = a.Value
			continue
		}
		set(a.Name.Local, a.Value)
	}
	for _, decl := range strings.Split(style, ";") {
		if k, v, ok := strings.Cut(decl, ":"); ok {
			set(strings.TrimSpace(k), v)
		}
	}
	return out
}

// pathsOnly is the drawing of markup that does not parse: its viewBox and the
// geometry of its paths, nothing else.
func pathsOnly(svg string) string {
	vb := reViewBox.FindStringSubmatch(svg)
	if vb == nil || !reBox.MatchString(vb[1]) {
		return ""
	}
	paths := rePathD.FindAllStringSubmatch(svg, -1)
	if len(paths) == 0 {
		return ""
	}
	var b bytes.Buffer
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="`)
	escape(&b, vb[1])
	b.WriteString(`">`)
	for _, p := range paths {
		b.WriteString(`<path d="`)
		escape(&b, p[1])
		b.WriteString(`"/>`)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// escape writes v escaped for an attribute value (a buffer does not fail).
func escape(b *bytes.Buffer, v string) { _ = xml.EscapeText(b, []byte(v)) }
