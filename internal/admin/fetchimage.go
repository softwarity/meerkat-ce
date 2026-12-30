package admin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// A picture an agent names is fetched by the gateway (fetchImage), and the
// tool that asks for it is open to an identity administrator, who chooses no
// route's upstream. Left to itself the fetch would reach whatever the gateway
// can: its own loopback and ports, the cluster's addresses, a cloud's metadata
// service. The answer is kept only when it is an image, but its status and the
// connection's error come back, and that is enough to map a network. So the
// picture comes over https from a public address only: checked before the
// request, again when the connection is made, and on every redirect.

// nonPublic are the ranges a global unicast address can still fall in without
// being on the internet.
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),  // protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
}

// publicAddress says ip is on the internet: not loopback, link-local,
// multicast or unspecified (IsGlobalUnicast), not a private network, and in
// none of nonPublic.
func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// imageAddressOK is publicAddress. A variable so that a test can fetch from
// its own loopback server; nothing else changes it.
var imageAddressOK = publicAddress

// imageRoots are the authorities a picture's server is checked against: nil,
// the system's. A test trusts its own server.
var imageRoots *x509.CertPool

// maxImageRedirects bounds the hops to a picture, each one checked.
const maxImageRedirects = 5

// checkImageURL refuses an address the gateway must not fetch a picture from:
// anything but https, and a host that is, or resolves to, an address off the
// internet. Every address a name resolves to is checked, not the first one.
func checkImageURL(ctx context.Context, u *url.URL) error {
	if u.Scheme != "https" {
		return fmt.Errorf("%s is not https: pass an https URL", u.Redacted())
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("%s names no host", u.Redacted())
	}
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return fmt.Errorf("%s cannot be resolved: %w", host, err)
		}
		addrs = found
	}
	for _, a := range addrs {
		if !imageAddressOK(a) {
			return notPublic(host, a)
		}
	}
	return nil
}

func notPublic(host string, a netip.Addr) error {
	if host == a.String() {
		return fmt.Errorf("%s is not a public address: the gateway fetches a picture from the internet only", host)
	}
	return fmt.Errorf("%s is %s, not a public address: the gateway fetches a picture from the internet only", host, a)
}

// imageClient fetches the picture at u. Through the deployment's proxy when
// it names one for u (HTTPS_PROXY, as every outbound call of the gateway):
// the proxy then makes the connection, and checkImageURL is what holds.
// Directly otherwise, and the connection itself is checked too, so a name
// that resolved to a public address a moment ago cannot land elsewhere.
func imageClient(u *url.URL) *http.Client {
	transport := &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: imageRoots, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	proxy, err := http.ProxyFromEnvironment(&http.Request{URL: u})
	if err == nil && proxy != nil {
		transport.Proxy = http.ProxyURL(proxy)
		transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	} else {
		transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second, Control: dialPublicOnly}).DialContext
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxImageRedirects {
				return fmt.Errorf("more than %d redirects", maxImageRedirects)
			}
			return checkImageURL(req.Context(), req.URL)
		},
	}
}

// dialPublicOnly is the last word on a direct connection: the address the
// socket is about to reach, after every resolution.
func dialPublicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return errors.New(address + " is not an address")
	}
	if !imageAddressOK(ip) {
		return notPublic(host, ip)
	}
	return nil
}
