package gateway

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// legacySeal is how both seals were written before they were factored into
// seal/open, kept here as the ORACLE: a token or a cookie already in somebody's
// hands must still open, and what is minted now must be byte for byte what
// was minted before.
func legacySeal(key []byte, label string, payload []byte) string {
	mac := hmac.New(sha256.New, key)
	if label != "" {
		mac.Write([]byte(label))
	}
	mac.Write(payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestSealsKeepTheirWireFormat(t *testing.T) {
	rt, _, _ := maintainable(t)
	exp := time.Now().Add(time.Hour).Unix()

	// The swagger test token: no label.
	tokPayload, _ := json.Marshal(simTokenClaims{User: "alice", Roles: []string{"ADMIN"}, Exp: exp})
	old := SimTokenPrefix + legacySeal(rt.simKey(), "", tokPayload)
	d, ok := rt.verifySimulationToken(old)
	if !ok || d.Username != "alice" || len(d.Roles) != 1 {
		t.Fatalf("a test token minted the old way no longer opens: %+v %v", d, ok)
	}
	if got := rt.seal(simTokenLabel, tokPayload); SimTokenPrefix+got != old {
		t.Errorf("the test token's format changed:\n got %s\nwant %s", got, old)
	}

	// The UI test cookie: labelled "ui-test\x00".
	c := uiSimClaims{Session: "h", Route: "r1", User: "bob", Roles: []string{"USER"}, By: "dev", Exp: exp}
	cPayload, _ := json.Marshal(c)
	oldCookie := legacySeal(rt.simKey(), "ui-test\x00", cPayload)
	if got, ok := rt.uiSimOpen(oldCookie); !ok || got.User != "bob" || got.Route != "r1" {
		t.Fatalf("a UI test cookie sealed the old way no longer opens: %+v %v", got, ok)
	}
	if rt.uiSimSign(c) != oldCookie {
		t.Error("the UI test cookie's format changed")
	}

	// And the labels still keep the two apart, and a forgery opens nothing.
	if _, ok := rt.uiSimOpen(strings.TrimPrefix(old, SimTokenPrefix)); ok {
		t.Error("a test token opened as a UI test cookie")
	}
	if _, ok := rt.verifySimulationToken(SimTokenPrefix + oldCookie); ok {
		t.Error("a UI test cookie opened as a test token")
	}
	forged := legacySeal([]byte("not the gateway key"), "ui-test\x00", cPayload)
	if _, ok := rt.uiSimOpen(forged); ok {
		t.Error("a forged cookie opened")
	}
	for _, v := range []string{"", "nodot", "!!.!!", "e30.!!"} {
		if _, ok := rt.open(uiSimLabel, v); ok {
			t.Errorf("%q opened", v)
		}
	}
}
