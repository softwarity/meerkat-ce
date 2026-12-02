package phone

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/auth"
	"github.com/softwarity/meerkat/internal/store"
)

// The push relay (meerkat-push), as this package calls it: every call signed
// with the gateway's instance key (store.EnsurePushInstanceKey), whose public
// half is the installation's identity there. Nothing is registered and no
// licence is asked: every gateway may send.
//
//   POST /v1/send                 the pushes of the requests to approve
//   GET  /v1/boxes/{box}          wait for what a phone deposits
//   POST /v1/boxes/{box}/reply    the reply to it
//   GET  /v1/inbox                what approval devices said since
//   POST /v1/inbox/ack            drop what was read
//   GET  /v1/health               whether the relay answers

const (
	// relayCallTimeout bounds one call: the relay holds a box call 25 s.
	relayCallTimeout = 35 * time.Second
	// relayRetry is the pause after a box call that failed.
	relayRetry = 3 * time.Second
	// relayBoxes is the boxes' endpoint, a box name after it.
	relayBoxes = "/v1/boxes/"
	// sealedLife is how long a sealed withdrawal or removal is good for.
	sealedLife = 24 * time.Hour
)

// The additional data of what is sealed under a device's notification key,
// before its pairing id: a message sealed for one use opens for no other.
const (
	aadRelayed      = "meerkat-relayed/v1\n"
	aadRelayedReply = "meerkat-relayed-reply/v1\n"
	aadInbox        = "meerkat-inbox/v1\n"
)

// Sealed is a deposit, a reply or an inbox message: a pairing id (or, for a
// scan, the app's ephemeral key) and a sealed message.
type Sealed struct {
	P string `json:"p"`
	M string `json:"m"`
}

// relayCall makes one signed call to the relay.
func (c *Core) relayCall(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	key, err := c.st.EnsurePushInstanceKey(ctx)
	if err != nil {
		return 0, nil, fmt.Errorf("the instance key could not be read: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, relayCallTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.relayURL+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	signed, _, _ := strings.Cut(path, "?")
	signRelay(req, key, signed, body, c.now())
	res, err := c.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, raw, nil
}

// signRelay signs a call: METHOD, path, unix seconds and the hex SHA-256 of
// the body, one per line.
func signRelay(req *http.Request, key ed25519.PrivateKey, path string, body []byte, now time.Time) {
	sum := sha256.Sum256(body)
	unix := strconv.FormatInt(now.Unix(), 10)
	msg := req.Method + "\n" + path + "\n" + unix + "\n" + hex.EncodeToString(sum[:])
	req.Header.Set("Meerkat-Instance", base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
	req.Header.Set("Meerkat-Time", unix)
	req.Header.Set("Meerkat-Signature", base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(msg))))
}

// InstanceID is the gateway's name at the relay: the first 16 hex digits of
// the SHA-256 of its public key. An approval device leaves its messages in
// the inbox of that name.
func InstanceID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])[:16]
}

// ---- sealing ----

// Seal seals as a push is sealed (PROTOCOL.md, section 5): AES-256-GCM, a
// fresh nonce, base64 of nonce | ciphertext | tag, aad as additional data.
func Seal(key []byte, aad string, plain []byte) (string, error) {
	gcm, err := gcmOf(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(bytes.Clone(nonce), nonce, plain, []byte(aad))), nil
}

// Open opens what Seal sealed.
func Open(key []byte, aad, m string) ([]byte, error) {
	gcm, err := gcmOf(key)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(m)
	if err != nil || len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("not a sealed message")
	}
	return gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(aad))
}

func gcmOf(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("the key: %w", err)
	}
	return cipher.NewGCM(block)
}

// ---- the pushes ----

// relayMessage is one message of POST /v1/send.
type relayMessage struct {
	Platform    string            `json:"platform"`
	Env         string            `json:"env"`
	Token       string            `json:"token"`
	CollapseID  string            `json:"collapseId,omitempty"`
	ExpiresAt   string            `json:"expiresAt,omitempty"`
	Priority    string            `json:"priority"`
	Silent      bool              `json:"silent"`
	ThreadID    string            `json:"threadId,omitempty"`
	Placeholder *relayPlaceholder `json:"placeholder,omitempty"`
	Data        map[string]string `json:"data"`
}

type relayPlaceholder struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// pushToken is what the relay takes as a device's token.
var pushToken = regexp.MustCompile(`^[A-Za-z0-9_:\-]+$`)

// devicePush is one message to one device.
type devicePush struct {
	pairing   store.MobilePairing
	id        string
	expiresAt int64
	silent    bool
	plain     []byte
	lang      string
}

// push seals and sends messages to devices at once, outside any queue:
// what it carries is worth minutes, and the app shows a request waiting
// when it opens anyway. What failed is logged, never retried.
func (c *Core) push(ctx context.Context, pushes []devicePush) {
	var msgs []relayMessage
	var sent []devicePush
	for _, p := range pushes {
		pr := p.pairing
		if pr.PushToken == "" || len(pr.PushToken) > 4096 || !pushToken.MatchString(pr.PushToken) ||
			(pr.Platform != "ios" && pr.Platform != "android") {
			continue
		}
		nk, err := c.st.MobileNotificationKey(ctx, pr.ID)
		if err != nil || len(nk) != 32 {
			continue
		}
		m, err := Seal(nk, pr.ID, p.plain)
		if err != nil {
			continue
		}
		env := pr.PushEnv
		if env != "sandbox" {
			env = "production"
		}
		msg := relayMessage{Platform: pr.Platform, Env: env, Token: pr.PushToken, CollapseID: p.id, Priority: "high",
			Silent: p.silent, ThreadID: pr.ID, Data: map[string]string{"p": pr.ID, "m": m}}
		if p.expiresAt > 0 {
			msg.ExpiresAt = time.Unix(p.expiresAt, 0).UTC().Format(time.RFC3339)
		}
		if p.silent {
			msg.Priority = "normal"
		} else {
			msg.Placeholder = &relayPlaceholder{Title: "Meerkat", Body: auth.Strings(p.lang)["mobilePushApproval"]}
		}
		msgs = append(msgs, msg)
		sent = append(sent, p)
	}
	if len(msgs) == 0 {
		return
	}
	body, _ := json.Marshal(map[string]any{"messages": msgs})
	status, raw, err := c.relayCall(ctx, http.MethodPost, "/v1/send", body)
	if err != nil || status != http.StatusOK {
		slog.Info("sign-in approval: the relay did not take the pushes; the app shows a request when opened",
			"status", status, "err", err)
		return
	}
	var answer struct {
		Results []struct {
			Status string `json:"status"`
			Code   string `json:"code"`
		} `json:"results"`
	}
	if json.Unmarshal(raw, &answer) != nil {
		return
	}
	for i, r := range answer.Results {
		if i >= len(sent) {
			break
		}
		switch r.Status {
		case "accepted":
		case "gone":
			_ = c.st.DropPushToken(ctx, sent[i].pairing.ID, sent[i].pairing.PushToken)
		default:
			slog.Info("sign-in approval: a push did not reach a device", "device", sent[i].pairing.ID,
				"status", r.Status, "code", r.Code)
		}
	}
}

// ---- health ----

// RelayState is the last check of the relay, for the Security screen.
type RelayState struct {
	OK      bool   `json:"ok"`
	At      string `json:"at"`
	Problem string `json:"problem,omitempty"`
}

// checkRelay asks the relay whether it answers, and keeps the answer.
func (c *Core) checkRelay(ctx context.Context) RelayState {
	st := RelayState{At: c.now().UTC().Format(time.RFC3339)}
	status, _, err := c.relayCall(ctx, http.MethodGet, "/v1/health", nil)
	switch {
	case err != nil:
		st.Problem = "the gateway cannot reach " + c.relayURL + ": " + err.Error()
	case status != http.StatusOK:
		st.Problem = fmt.Sprintf("%s answered %d", c.relayURL, status)
	default:
		st.OK = true
	}
	_ = c.st.SetSetting(ctx, store.SettingPhoneRelay, st)
	return st
}
