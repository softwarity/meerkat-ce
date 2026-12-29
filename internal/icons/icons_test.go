package icons

import (
	"strings"
	"testing"
)

func TestBankLoaded(t *testing.T) {
	if Count() < 1000 {
		t.Fatalf("the embedded bank looks empty: %d icons", Count())
	}
	if svg, ok := Lookup("dashboard"); !ok || len(svg) < 20 {
		t.Fatalf("dashboard should resolve to an svg, got ok=%v len=%d", ok, len(svg))
	}
}

func TestSearchMatchesEveryToken(t *testing.T) {
	res := Search("shopping cart", 50)
	if len(res) == 0 {
		t.Fatal("expected matches for 'shopping cart'")
	}
	for _, i := range res {
		if !contains(i.Name, "shopping") || !contains(i.Name, "cart") {
			t.Errorf("%q matched but lacks a token", i.Name)
		}
	}
	// The cap holds.
	if len(Search("", 10)) != 10 {
		t.Errorf("empty query should return exactly the cap")
	}
}

func TestResolveNameAndSanitizePaste(t *testing.T) {
	// A bare name resolves to its catalogue svg.
	if got := Resolve("point_of_sale"); len(got) < 20 || got[:4] != "<svg" {
		t.Fatalf("a known name should resolve to svg, got %.20q", got)
	}
	// An unknown name resolves to nothing.
	if got := Resolve("definitely_not_an_icon_xyz"); got != "" {
		t.Errorf("an unknown name should resolve to empty, got %q", got)
	}
	// A pasted svg keeps its drawing and no handler.
	paste := `<svg viewBox="0 0 24 24" onload="x()"><path d="M1 1h2z" onclick="hack()"/><script>bad()</script></svg>`
	got := Resolve(paste)
	if contains(got, "onclick") || contains(got, "onload") || contains(got, "script") {
		t.Errorf("sanitized svg must carry no active content: %q", got)
	}
	if !contains(got, `viewBox="0 0 24 24"`) || !contains(got, `d="M1 1h2z"`) {
		t.Errorf("sanitized svg lost its geometry: %q", got)
	}
	// Idempotent: re-resolving its own output is unchanged.
	if Resolve(got) != got {
		t.Errorf("Resolve should be idempotent")
	}
	// Junk resolves to nothing.
	if Resolve("<svg>no viewbox no path</svg>") != "" {
		t.Errorf("markup with no viewBox/path should resolve to empty")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// A mark cut out of a disc by a mask, as editors export it: the mask, the
// circle and the strokes are the drawing, and without them the icon came out
// as the square the mask cuts from.
func TestSanitizeKeepsAMaskedDrawing(t *testing.T) {
	paste := `<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120" role="img" aria-label="Sun">
  <title>Sun</title>
  <mask id="sun-mono" maskUnits="userSpaceOnUse" x="0" y="0" width="120" height="120">
    <path fill="#fff" d="M0 0H120V120H0Z"/>
    <circle cx="80" cy="42" r="17"/>
    <path fill="#fff" stroke="#000" stroke-width="6" d="M-10 82Q30 44 70 72T130 100V140H-10Z"/>
  </mask>
  <circle cx="60" cy="60" r="60" fill="currentColor" mask="url(#sun-mono)"/>
</svg>`
	want := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120">` +
		`<mask id="sun-mono" maskUnits="userSpaceOnUse" x="0" y="0" width="120" height="120">` +
		`<path fill="#fff" d="M0 0H120V120H0Z"/>` +
		`<circle cx="80" cy="42" r="17"/>` +
		`<path fill="#fff" stroke="#000" stroke-width="6" d="M-10 82Q30 44 70 72T130 100V140H-10Z"/>` +
		`</mask>` +
		`<circle cx="60" cy="60" r="60" fill="currentColor" mask="url(#sun-mono)"/></svg>`
	got := Resolve(paste)
	if got != want {
		t.Fatalf("the drawing is not kept as drawn:\n got %s\nwant %s", got, want)
	}
	if Resolve(got) != got {
		t.Errorf("Resolve should be idempotent on a masked drawing")
	}
}

// What acts or fetches goes, whatever element carries it; the drawing around
// it stays.
func TestSanitizeDropsWhatActs(t *testing.T) {
	paste := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 24 24" onload="x()">` +
		`<style>path{fill:url(https://example.com/a)}</style>` +
		`<script>bad()</script>` +
		`<image href="https://example.com/a.png" width="24" height="24"/>` +
		`<use xlink:href="https://example.com/s.svg#a"/>` +
		`<foreignObject><div>hi</div></foreignObject>` +
		`<svg viewBox="0 0 1 1"><path d="M0 0h1"/></svg>` +
		`<g onclick="hack()" style="fill:#000;behavior:url(x.htc)">` +
		`<path d="M1 1h2z" fill="url(https://example.com/p)" clip-path="url(#c)" xlink:href="#x"/>` +
		`<a href="https://example.com"><path d="M3 3h1z"/></a>` +
		`</g></svg>`
	got := Resolve(paste)
	for _, bad := range []string{"onload", "onclick", "script", "style", "image", "use", "foreignObject",
		"example.com", "href", "behavior", "M0 0h1", "M3 3h1z"} {
		if strings.Contains(got, bad) {
			t.Errorf("sanitized svg still carries %q: %s", bad, got)
		}
	}
	want := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g fill="#000">` +
		`<path d="M1 1h2z" clip-path="url(#c)"/></g></svg>`
	if got != want {
		t.Errorf("the drawing around what acts is lost:\n got %s\nwant %s", got, want)
	}
}

// An editor's export: a size and no viewBox, a style in place of attributes,
// line breaks in a path.
func TestSanitizeReadsAnEditorsExport(t *testing.T) {
	paste := `<svg xmlns="http://www.w3.org/2000/svg" width="24px" height="24">
<rect x="2" y="2" width="20" height="20" rx="4" style="fill: none; stroke: #000; stroke-width: 2"/>
<path d="M6 12
  L18 12"/></svg>`
	want := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">` +
		`<rect x="2" y="2" width="20" height="20" rx="4" fill="none" stroke="#000" stroke-width="2"/>` +
		`<path d="M6 12 L18 12"/></svg>`
	if got := Resolve(paste); got != want {
		t.Errorf("an editor's export is not read:\n got %s\nwant %s", got, want)
	}
	// Nothing drawn is no icon; markup that does not parse keeps its paths.
	if got := Resolve(`<svg viewBox="0 0 24 24"><title>empty</title><g/></svg>`); got != "" {
		t.Errorf("an svg drawing nothing should resolve to empty, got %q", got)
	}
	if got := Resolve(`<svg viewBox="0 0 24 24"><path d="M1 1h2z"/>&nbsp;</svg>`); got != `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M1 1h2z"/></svg>` {
		t.Errorf("markup that does not parse should keep its paths, got %q", got)
	}
}

// Every icon of the bank passes through unchanged: a module saved again with
// one keeps it byte for byte.
func TestSanitizeLeavesTheBankAsItIs(t *testing.T) {
	for _, ic := range bank {
		if got := Sanitize(ic.SVG); got != ic.SVG {
			t.Fatalf("bank icon %s changed:\n got %.120s\nwant %.120s", ic.Name, got, ic.SVG)
		}
	}
}
