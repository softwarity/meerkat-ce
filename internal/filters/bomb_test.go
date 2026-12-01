package filters

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"testing"

	"github.com/andybalholm/brotli"
)

// A small compressed body that inflates past the ceiling: the ceiling was
// checked on the compressed size, and the decoder then read without a bound,
// so a few kilobytes of gzip or brotli could take a node's memory. Now the
// decode stops at the ceiling and the original body passes through untouched.
func TestACompressedBodyInflatingPastTheCeilingPassesUntouched(t *testing.T) {
	t.Cleanup(func() { SetMaxRewritableBody(0) })
	SetMaxRewritableBody(64 << 10) // 64 KiB
	plain := bytes.Repeat([]byte("a"), 8<<20)
	for _, enc := range []string{"gzip", "br"} {
		var buf bytes.Buffer
		var w io.WriteCloser
		if enc == "gzip" {
			w = gzip.NewWriter(&buf)
		} else {
			w = brotli.NewWriter(&buf)
		}
		_, _ = w.Write(plain)
		_ = w.Close()
		compressed := buf.Bytes()
		if int64(len(compressed)) > MaxRewritableBody() {
			t.Fatalf("%s: the sample is %d bytes compressed, it must be under the ceiling", enc, len(compressed))
		}
		res := &http.Response{
			StatusCode: http.StatusOK,
			Header: http.Header{
				"Content-Type":     {"text/html"},
				"Content-Encoding": {enc},
				"Content-Length":   {strconv.Itoa(len(compressed))},
			},
			Body:          io.NopCloser(bytes.NewReader(compressed)),
			ContentLength: int64(len(compressed)),
		}
		called := false
		if err := RewriteBody(res, func(b []byte) []byte { called = true; return b }); err != nil {
			t.Fatalf("%s: %v", enc, err)
		}
		if called {
			t.Errorf("%s: the transform saw a body inflated past the ceiling", enc)
		}
		got, _ := io.ReadAll(res.Body)
		if !bytes.Equal(got, compressed) {
			t.Errorf("%s: the body was not passed through untouched (%d bytes, want %d)", enc, len(got), len(compressed))
		}
	}
}

// Under the ceiling, a compressed body is still decoded and rewritten.
func TestACompressedBodyUnderTheCeilingIsStillRewritten(t *testing.T) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write([]byte("<html><head></head><body>hi</body></html>"))
	_ = w.Close()
	res := &http.Response{
		StatusCode:    http.StatusOK,
		Header:        http.Header{"Content-Type": {"text/html"}, "Content-Encoding": {"gzip"}},
		Body:          io.NopCloser(bytes.NewReader(buf.Bytes())),
		ContentLength: int64(buf.Len()),
	}
	if err := RewriteBody(res, func(b []byte) []byte { return append(b, '!') }); err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(zr)
	if !bytes.HasSuffix(out, []byte("!")) {
		t.Fatalf("not rewritten: %q", out)
	}
}
