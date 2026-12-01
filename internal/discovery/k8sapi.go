package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// k8sAPI is what talking to the API server needs.
//
// ONE per process (clusterAPI): its client holds one Transport, so the
// connections to the API server are kept and reused. It used to be built per
// call, a Transport each time, and ReadSecretKey, which runs on every OIDC
// client authentication, opened a new TLS connection to the API server for
// each one and left it idle until the process ended.
type k8sAPI struct {
	client *http.Client
	base   string // https://host:port/api/v1/namespaces/<ns>
	ns     string
	// token is a fixed bearer (tests); src, when set, is the service account
	// token file, read again as the kubelet rotates it.
	token string
	src   *tokenSource
}

// bearer is the token to present now.
func (a *k8sAPI) bearer() string {
	if a.src != nil {
		return a.src.get()
	}
	return a.token
}

// do sends one request to the API server with the service account's token.
//
// A 401 is retried ONCE with the token read again from its file: a projected
// token is rotated by the kubelet (an hour, by default), and a watcher, a
// cert-manager client or a caller resolver that read it at start would
// otherwise be refused from then on, until the pod restarted. body is bytes,
// not a reader, so the retry can send it again.
func (a *k8sAPI) do(ctx context.Context, method, u, contentType string, body []byte) (*http.Response, error) {
	send := func(token string) (*http.Response, error) {
		var r io.Reader // nil stays nil: a GET goes out without a body
		if body != nil {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, r)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		return a.client.Do(req)
	}
	used := a.bearer()
	res, err := send(used)
	if err != nil || res.StatusCode != http.StatusUnauthorized || a.src == nil {
		return res, err
	}
	fresh := a.src.reload()
	if fresh == used {
		return res, nil // the file holds the token just refused: nothing to retry with
	}
	_ = res.Body.Close()
	return send(fresh)
}

// in is the same API, aimed at another namespace.
func (a *k8sAPI) in(ns string) *k8sAPI {
	b := *a
	b.ns = ns
	b.base = a.base[:strings.LastIndex(a.base, "/")+1] + ns
	return &b
}

// tokenRefresh is how long a token read from its file is used before the file
// is read again. A projected token is rotated well before it expires (the
// kubelet renews at 80% of its life), so a minute is always in time.
const tokenRefresh = time.Minute

// tokenSource is the service account token file, read again every
// tokenRefresh and whenever the API server refuses the token in hand.
type tokenSource struct {
	path string
	now  func() time.Time

	mu     sync.Mutex
	value  string
	readAt time.Time
}

func newTokenSource(path string) (*tokenSource, error) {
	s := &tokenSource{path: path, now: time.Now}
	if _, err := s.read(); err != nil {
		return nil, err
	}
	return s, nil
}

// read reads the file, and keeps what it holds. Called with mu held, or
// before the source is shared.
func (s *tokenSource) read() (string, error) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		return "", fmt.Errorf("no service account token: %w", err)
	}
	s.value, s.readAt = strings.TrimSpace(string(b)), s.now()
	return s.value, nil
}

// get is the token, read again from the file when the one in hand is older
// than tokenRefresh. A file that cannot be read keeps the last token: the
// API server is the one to say whether it still works.
func (s *tokenSource) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now().Sub(s.readAt) >= tokenRefresh {
		if _, err := s.read(); err != nil {
			s.readAt = s.now() // tried: not again on every request
		}
	}
	return s.value
}

// reload reads the file now, after a refusal.
func (s *tokenSource) reload() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.read()
	return s.value
}

// shared is the process-wide API, built on first use. An error is not kept:
// the files are mounted with the pod, and asking again costs a few reads.
var shared struct {
	mu  sync.Mutex
	api *k8sAPI
}

// clusterAPI is the process-wide client of this pod's API server, with the
// service account's own credentials.
func clusterAPI() (*k8sAPI, error) {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	if shared.api != nil {
		return shared.api, nil
	}
	src, err := newTokenSource(saDir + "/token")
	if err != nil {
		return nil, err
	}
	ns, err := os.ReadFile(saDir + "/namespace")
	if err != nil {
		return nil, fmt.Errorf("no namespace: %w", err)
	}
	client, err := k8sClient()
	if err != nil {
		return nil, err
	}
	host := os.Getenv("KUBERNETES_SERVICE_HOST")
	port := os.Getenv("KUBERNETES_SERVICE_PORT")
	if port == "" {
		port = "443"
	}
	n := strings.TrimSpace(string(ns))
	shared.api = &k8sAPI{client: client, ns: n, src: src,
		base: fmt.Sprintf("https://%s/api/v1/namespaces/%s", net.JoinHostPort(host, port), n)}
	return shared.api, nil
}

// jsonBody is body as JSON with its content type, or nothing for a nil body.
func jsonBody(body any) ([]byte, string, error) {
	if body == nil {
		return nil, "", nil
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}
	return b, "application/json", nil
}
