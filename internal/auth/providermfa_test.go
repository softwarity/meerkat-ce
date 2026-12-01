package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/softwarity/meerkat/internal/idp"
	"github.com/softwarity/meerkat/internal/mfa"
	"github.com/softwarity/meerkat/internal/store"
)

// An authority exempt from Meerkat's second factor signs its people in
// without it; one that is not exempt asks for it exactly as a password would.
func TestAnExemptAuthoritySkipsMeerkatsSecondFactor(t *testing.T) {
	h, st := externalFixture(t)
	ctx := context.Background()
	if err := st.CreateUser(ctx, store.User{ID: "u1", Username: "alice", Enabled: true, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkIdentity(ctx, "acme", "sub-alice", "u1", nil); err != nil {
		t.Fatal(err)
	}
	secret, err := mfa.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnableUserTOTP(ctx, "u1", secret, nil); err != nil {
		t.Fatal(err)
	}
	signIn := func(exempt bool) string {
		t.Helper()
		p, err := st.GetAuthProvider(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		p.MFAExempt = exempt
		if err := st.SaveAuthProvider(ctx, p); err != nil {
			t.Fatal(err)
		}
		p, _ = st.GetAuthProvider(ctx, "acme")
		w := httptest.NewRecorder()
		h.completeExternal(w, httptest.NewRequest(http.MethodGet, "/login/acme/callback", nil), p,
			idp.Identity{Subject: "sub-alice", Username: "alice"}, "/app")
		if w.Code != http.StatusSeeOther {
			t.Fatalf("exempt=%v: %d %s", exempt, w.Code, w.Body.String())
		}
		return w.Header().Get("Location")
	}
	if loc := signIn(false); loc != "/"+stepTOTP {
		t.Fatalf("not exempt: went to %q, want the second factor", loc)
	}
	if loc := signIn(true); loc == "/"+stepTOTP {
		t.Fatal("exempt: the second factor was asked anyway")
	}
}
