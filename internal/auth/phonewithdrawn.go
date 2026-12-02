package auth

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// When approving sign-ins on a phone is withdrawn (MOBILE-06).
//
// For an account whose ONLY second factor was the paired phone, an
// administrator turning the approval off - or the mobile app altogether -
// would otherwise bring it down to its password alone, silently. Two things
// stop that:
//
//   - at its next sign-in, the account is sent to set up an authenticator app
//     (the forced enrolment step), whether two-factor is required or not;
//   - when the change is saved, and a relay is configured, each such account
//     is told by mail what happened and what its next sign-in will ask.
//
// The devices keep their approval key: turning the approval back on gives
// those accounts their phone back as it was.

// phoneWithdrawn says the account has devices that approved its sign-ins and
// no longer do. Asked only once the phone is known not to be an enrolled
// factor (nextStepAfterPassword): what is left is the approval turned off, or
// devices paired through a phone test address that has closed since (they
// can no longer answer, but the account relied on them all the same).
func (h *Handler) phoneWithdrawn(ctx context.Context, userID string) (bool, error) {
	devices, err := h.st.ApprovalPairings(ctx, userID)
	if err != nil {
		return false, err
	}
	return len(devices) > 0, nil
}

// phoneApprovalOn says whether a sign-in may be approved on a phone at all:
// the approval is on, and the app is offered in at least one format.
func phoneApprovalOn(ctx context.Context, st *store.Store) bool {
	if !st.PhoneApprovalEnabled(ctx) {
		return false
	}
	cfg := st.Mobile(ctx)
	return cfg.Phone.Enabled || cfg.Tablet.Enabled
}

// PhoneApprovalWatch is the administrator's hook: called BEFORE a change that
// may turn the approval off (the settings, the mobile portal), it reads
// whether the approval is on, and returns what to call once the change is
// saved. When the approval went from on to off, the accounts that relied on
// it alone are mailed, off the request. One line where the setting changes:
//
//	defer auth.PhoneApprovalWatch(r.Context(), a.st, a.Mailer)()
//
// send may be nil: nothing is mailed then.
func PhoneApprovalWatch(ctx context.Context, st *store.Store, send func(context.Context, mail.Message) error) func() {
	before := phoneApprovalOn(ctx, st)
	return func() {
		if !before || send == nil || phoneApprovalOn(ctx, st) {
			return
		}
		ctx := context.WithoutCancel(ctx)
		go func() {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			for _, msg := range phoneWithdrawnMails(ctx, st) {
				if err := send(ctx, msg); err != nil {
					slog.Warn("phone approval withdrawn: notice not sent", "to", msg.To, "err", err)
				}
			}
		}()
	}
}

// phoneWithdrawnMails are the notices owed: one per account whose devices
// approved its sign-ins and that has no authenticator app, with an address a
// mail may go to. None without a relay.
func phoneWithdrawnMails(ctx context.Context, st *store.Store) []mail.Message {
	if !st.GetSMTP(ctx).Configured() {
		return nil
	}
	ids, err := st.UsersWithApprovalPairings(ctx)
	if err != nil {
		slog.Error("phone approval withdrawn: the accounts concerned could not be read", "err", err)
		return nil
	}
	app := sampleAppName(ctx, st)
	brand, palette := sampleBrand(ctx, st), samplePalette(ctx, st)
	var out []mail.Message
	for _, id := range ids {
		u, err := st.GetUserByID(ctx, id)
		if err != nil || !u.Enabled || u.Email == "" || (u.SelfRegistered && !u.EmailVerified) {
			continue
		}
		if totp, err := st.GetUserTOTP(ctx, id); err != nil || totp.Enrolled {
			// Another factor remains (or it cannot be told): nothing changes
			// for this account at its next sign-in.
			continue
		}
		out = append(out, mail.Compose(u.Email, brand, palette, phoneWithdrawnSpec(messagesFor(u.Locale), app)))
	}
	return out
}

// phoneWithdrawnSpec is the notice, written once for the real mail and the
// relay screen's sample.
func phoneWithdrawnSpec(t map[string]string, app string) mail.Spec {
	subject := fmt.Sprintf(t["mailPhoneOffSubject"], app)
	return mail.Spec{
		Subject:   subject,
		Preheader: subject,
		Heading:   subject,
		Intro:     []string{fmt.Sprintf(t["mailPhoneOffIntro"], app)},
		Outro:     []string{t["mailPhoneOffOutro"]},
	}
}
