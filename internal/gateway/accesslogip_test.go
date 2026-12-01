package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	filtering "github.com/softwarity/meerkat/internal/filters"
	"github.com/softwarity/meerkat/internal/logging"
)

// Behind a trusted proxy, every access line used to name the proxy: the line
// read the connection's address. It now names the caller as the gateway
// resolved it, and the proxy beside it.
func TestTheAccessLineNamesTheCallerBehindATrustedProxy(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(up.Close)
	rt := newRouter(t, pathRoute("r1", "orders", 1, "/**", up.URL))
	filtering.SetPlane("", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, nil)
	t.Cleanup(func() { filtering.SetPlane("", nil, nil) })

	var out bytes.Buffer
	logging.EnableAccessLogTo(&out, logging.FormatJSON)
	t.Cleanup(logging.DisableAccessLog)

	line := func(remote, xff string) map[string]any {
		out.Reset()
		req := httptest.NewRequest(http.MethodGet, "/orders", nil)
		req.RemoteAddr = remote
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rt.ServeHTTP(httptest.NewRecorder(), req)
		var l map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &l); err != nil {
			t.Fatalf("not one JSON line: %q", out.String())
		}
		return l
	}
	l := line("10.1.2.3:4000", "203.0.113.5")
	if l["ip"] != "203.0.113.5" || l["peer"] != "10.1.2.3" {
		t.Errorf("behind the proxy: ip %v peer %v, want 203.0.113.5 via 10.1.2.3", l["ip"], l["peer"])
	}
	l = line("198.51.100.7:4000", "203.0.113.5")
	if l["ip"] != "198.51.100.7" || l["peer"] != nil {
		t.Errorf("an untrusted peer's header is not believed: ip %v peer %v", l["ip"], l["peer"])
	}
}
