package auth

import "context"

// The profile's entry for the phones that approve sign-ins (MOBILE-06),
// served by internal/phone. phoneProfile says whether the profile offers it:
// the administrator allowed approving sign-ins on a phone.
var phoneProfile func(ctx context.Context) bool

// RegisterPhoneProfile is how internal/phone says the profile offers its page.
func RegisterPhoneProfile(offered func(ctx context.Context) bool) { phoneProfile = offered }
