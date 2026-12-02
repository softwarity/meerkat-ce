package phone

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/softwarity/meerkat/internal/store"
)

// The answer to a sign-in, through the relay (PROTOCOL.md, section 9).
//
// The phone may know the gateway by an address that no longer answers, by
// one it cannot reach from where it is, or by none at all (an approval
// device). The push reached it anyway: its answer comes back the same way.
//
// When it pushes a request, the gateway opens a box at the relay and waits on
// it. The phone deposits the very request it would send the gateway, sealed
// under its notification key; the gateway opens it and serves it to
// AnswerApproval as if it had come in on the data plane: the device key's
// signature, spent once, the approval key's signature, all checked the same.
// The reply goes back sealed the same way. The relay reads neither.
//
// The listening runs on the node that asked, while the request waits: a node
// stopped in between loses the relayed copy, and the sign-in page offers the
// code as it does for a push lost.

// relayPointer is what the push of a request says of its box.
type relayPointer struct {
	URL string `json:"url"`
	Box string `json:"box"`
}

// relayedRequest is what a deposit or an inbox message opens to: the
// phone's signed request.
type relayedRequest struct {
	V         int    `json:"v"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Time      string `json:"time"`
	Signature string `json:"signature"`
	Body      string `json:"body"`
}

// relayedReply is what the gateway answered it.
type relayedReply struct {
	V      int    `json:"v"`
	Status int    `json:"status"`
	Body   string `json:"body"`
}

// newBox names a box: 32 random bytes, base64url.
func newBox() string { return RandomToken(32) }

// relayAnswering says whether one of the devices answers through the relay:
// only then is a box opened.
func relayAnswering(devices []store.MobilePairing) bool {
	for _, d := range devices {
		if d.RelayAnswers {
			return true
		}
	}
	return false
}

// listenBox waits on a request's box until the phone's answer comes, the
// request is no longer waiting, or it has expired.
func (c *Core) listenBox(ctx context.Context, req store.LoginApproval, box string) {
	ctx, cancel := context.WithDeadline(ctx, time.Unix(req.ExpiresAt, 0).Add(5*time.Second))
	defer cancel()
	for ctx.Err() == nil {
		status, raw, err := c.relayCall(ctx, http.MethodGet, relayBoxes+box, nil)
		switch {
		case err != nil || status == http.StatusTooManyRequests || status >= 500:
			if ctx.Err() != nil {
				return
			}
			slog.Debug("sign-in approval: the relay's box did not answer, waiting again", "status", status, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(relayRetry):
			}
		case status == http.StatusNoContent:
			if !c.stillWaiting(ctx, req.ID) {
				return
			}
		case status == http.StatusOK:
			var in Sealed
			if err := json.Unmarshal(raw, &in); err != nil {
				slog.Warn("sign-in approval: the relay's box held something unreadable", "request", req.ID)
				return
			}
			c.relayed(ctx, req, box, in)
			return
		default:
			slog.Warn("sign-in approval: the relay refused the box, the answer comes back directly only",
				"status", status, "answer", string(raw))
			return
		}
	}
}

// stillWaiting says whether a request still waits for its answer.
func (c *Core) stillWaiting(ctx context.Context, id string) bool {
	req, err := c.st.GetLoginApproval(ctx, id)
	return err == nil && req.State == store.ApprovalPending && req.ExpiresAt >= c.now().Unix()
}

// relayed serves the phone's deposited request, and sends the reply back.
func (c *Core) relayed(ctx context.Context, req store.LoginApproval, box string, in Sealed) {
	status, body, nk := c.replayAnswer(ctx, req, in)
	if status == 0 {
		return
	}
	plain, _ := json.Marshal(relayedReply{V: 1, Status: status, Body: body})
	m, err := Seal(nk, aadRelayedReply+in.P, plain)
	if err != nil {
		return
	}
	out, _ := json.Marshal(Sealed{P: in.P, M: m})
	if code, raw, err := c.relayCall(ctx, http.MethodPost, relayBoxes+box+"/reply", out); err != nil || code != http.StatusNoContent {
		// The answer was taken all the same: the page goes on, only the
		// phone does not hear it, and says its answer was sent.
		slog.Info("sign-in approval: the reply did not reach the phone through the relay", "status", code, "err", err,
			"answer", string(raw))
	}
}

// replayAnswer opens a deposit and serves it as the request it is: status 0
// when it is not one of this request's answers.
func (c *Core) replayAnswer(ctx context.Context, req store.LoginApproval, in Sealed) (int, string, []byte) {
	pr, err := c.st.GetMobilePairing(ctx, in.P)
	if err != nil || pr.UserID != req.UserID {
		slog.Warn("sign-in approval: an answer through the relay names a device of another account", "request", req.ID)
		return 0, "", nil
	}
	r, nk, ok := c.openRelayed(ctx, pr, aadRelayed, in.M)
	if !ok {
		slog.Warn("sign-in approval: an answer through the relay does not open under its device's key", "request", req.ID)
		return 0, "", nil
	}
	// Only the answer to this request travels this way.
	if r.Method != http.MethodPost || r.Path != Prefix+"/approvals/"+req.ID {
		slog.Warn("sign-in approval: the relay carried something else than this request's answer",
			"request", req.ID, "method", r.Method, "path", r.Path)
		return 0, "", nil
	}
	hr := c.rebuild(ctx, pr.ID, r)
	if hr == nil {
		return 0, "", nil
	}
	hr.SetPathValue("id", req.ID)
	rec := &replyRecorder{header: http.Header{}, status: http.StatusOK}
	c.AnswerApproval(rec, hr)
	return rec.status, rec.body.String(), nk
}

// openRelayed opens a device's sealed request under its notification key.
func (c *Core) openRelayed(ctx context.Context, pr store.MobilePairing, aad, m string) (relayedRequest, []byte, bool) {
	nk, err := c.st.MobileNotificationKey(ctx, pr.ID)
	if err != nil || len(nk) != 32 {
		return relayedRequest{}, nil, false
	}
	plain, err := Open(nk, aad+pr.ID, m)
	var r relayedRequest
	if err == nil {
		err = json.Unmarshal(plain, &r)
	}
	if err != nil || r.V != 1 {
		return relayedRequest{}, nil, false
	}
	return r, nk, true
}

// rebuild makes the request a device signed, to serve it here.
func (c *Core) rebuild(ctx context.Context, pairingID string, r relayedRequest) *http.Request {
	hr, err := http.NewRequestWithContext(ctx, r.Method, r.Path, strings.NewReader(r.Body))
	if err != nil {
		return nil
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("X-Meerkat-Pairing", pairingID)
	hr.Header.Set("X-Meerkat-Time", r.Time)
	hr.Header.Set("X-Meerkat-Signature", r.Signature)
	return hr
}

// replyRecorder keeps what a handler answered.
type replyRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *replyRecorder) Header() http.Header         { return r.header }
func (r *replyRecorder) Write(b []byte) (int, error) { return r.body.Write(b) }
func (r *replyRecorder) WriteHeader(status int)      { r.status = status }

// encode is base64 of b, for the keys and signatures the protocol carries.
func encode(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
