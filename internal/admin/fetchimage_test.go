package admin

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// pngBytes is pngPixel's picture, as a server sends it.
func pngBytes(t *testing.T) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(pngPixel, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// countingServer serves a picture and counts the connections it accepts: a
// refusal has to come BEFORE the gateway reaches the address, not after.
func countingServer(t *testing.T, tls bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	body := pngBytes(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(body)
	}))
	var hits atomic.Int32
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			hits.Add(1)
		}
	}
	if tls {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	return srv, &hits
}

// An agent names a picture and the gateway fetches it. Whoever may write the
// branding (an identity administrator, who does not choose any route's
// upstream) must not turn that into a way of reaching what only the gateway
// can: its own loopback, the cluster's addresses, a cloud's metadata service.
// Nor in the clear: the tool asks for an https URL.
func TestAPictureIsFetchedFromAPublicHTTPSAddressOnly(t *testing.T) {
	plain, plainHits := countingServer(t, false)
	secure, secureHits := countingServer(t, true)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(secure.URL, "https://"))

	ask := func(address string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err := fetchImage(ctx, "logo", address)
		return err
	}

	// In the clear: refused for being http, whatever the address.
	if err := ask(plain.URL + "/logo.png"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Errorf("an http address: %v, want a refusal asking for https", err)
	}
	if n := plainHits.Load(); n != 0 {
		t.Errorf("the http address was reached %d time(s) before being refused", n)
	}

	for _, address := range []string{
		secure.URL + "/logo.png",                  // the gateway's own loopback
		"https://localhost:" + port + "/logo.png", // the same, by name
		"https://[::1]:" + port + "/logo.png",
		"https://10.0.0.1/logo.png", // a private network
		"https://192.168.1.1/logo.png",
		"https://169.254.169.254/latest/meta-data", // a cloud's metadata service
		"https://100.64.0.1/logo.png",              // carrier-grade NAT
		"https://[fd00::1]/logo.png",               // IPv6 unique local
		"https://0.0.0.0:" + port + "/logo.png",
	} {
		err := ask(address)
		if err == nil || !strings.Contains(err.Error(), "not a public address") {
			t.Errorf("%s: %v, want a refusal naming a non-public address", address, err)
		}
	}
	if n := secureHits.Load(); n != 0 {
		t.Errorf("a non-public address was reached %d time(s) before being refused", n)
	}
}

// The same fetch still brings the picture in when the address is one it may
// reach, and every redirect on the way is held to the same rule. The test
// admits its own loopback server, which is the only way to serve one here.
func TestAPictureIsFetchedAndEachRedirectIsChecked(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	body := pngBytes(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/logo.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/logo.png", http.StatusFound)
	})
	mux.HandleFunc("/to-plain", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+r.Host+"/logo.png", http.StatusFound)
	})
	mux.HandleFunc("/to-private", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://10.0.0.1/logo.png", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	srv.Config.Handler = mux
	srv.StartTLS()
	t.Cleanup(srv.Close)

	admitted, roots := imageAddressOK, imageRoots
	t.Cleanup(func() { imageAddressOK, imageRoots = admitted, roots })
	imageAddressOK = func(ip netip.Addr) bool { return ip == netip.MustParseAddr("127.0.0.1") }
	imageRoots = x509.NewCertPool()
	imageRoots.AddCert(srv.Certificate())

	fetch := func(path string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return fetchImage(ctx, "logo", srv.URL+path)
	}
	if got, err := fetch("/logo.png"); err != nil || got != pngPixel {
		t.Fatalf("an admitted address: %.40q %v, want the picture as a data URI", got, err)
	}
	if got, err := fetch("/moved"); err != nil || got != pngPixel {
		t.Errorf("a redirect on the same address: %.40q %v, want the picture", got, err)
	}
	for path, want := range map[string]string{
		"/to-plain":   "https",
		"/to-private": "not a public address",
		"/loop":       "redirects",
	} {
		if _, err := fetch(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want a refusal saying %q", path, err, want)
		}
	}
}

func TestPublicAddress(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.215.14": true, "2606:2800:21f:cb07::1": true, "8.8.8.8": true,
		"127.0.0.1": false, "::1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.0.1": false,
		"169.254.169.254": false, "fe80::1": false, "fd12::1": false, "100.64.0.1": false,
		"0.0.0.0": false, "0.1.2.3": false, "224.0.0.1": false, "255.255.255.255": false,
		"::ffff:10.0.0.1": false, "::ffff:8.8.8.8": true, "198.18.0.1": false,
	} {
		if got := publicAddress(netip.MustParseAddr(addr)); got != want {
			t.Errorf("publicAddress(%s) = %v, want %v", addr, got, want)
		}
	}
}

// The connection is checked on its own, after every resolution: a name that
// answered with a public address when it was checked and another one when the
// socket is opened lands nowhere.
func TestADirectConnectionReachesAPublicAddressOnly(t *testing.T) {
	for address, ok := range map[string]bool{
		"8.8.8.8:443": true, "[2606:2800:21f:cb07::1]:443": true,
		"127.0.0.1:9090": false, "[::1]:7070": false, "10.0.0.5:443": false, "169.254.169.254:80": false,
	} {
		err := dialPublicOnly("tcp", address, nil)
		if ok && err != nil {
			t.Errorf("%s: %v, want it reached", address, err)
		}
		if !ok && (err == nil || !strings.Contains(err.Error(), "not a public address")) {
			t.Errorf("%s: %v, want a refusal", address, err)
		}
	}
}
