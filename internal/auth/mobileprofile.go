package auth

import "context"

// The companion app's page of the profile (MOBILE-02) is drawn by Enterprise
// code (ee/mobile); the profile only links to it. mobileProfile says whether
// to: nil in the community image, which has no such page.
var mobileProfile func(ctx context.Context) bool

// RegisterMobileProfile is how ee/mobile says the profile offers its page,
// and when: only while a format of the mobile portal is on.
func RegisterMobileProfile(offered func(ctx context.Context) bool) { mobileProfile = offered }
