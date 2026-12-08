package store

import "context"

// The identity API of the internal plane: the services behind the gateway
// list its accounts and its tenants (GET /api/users, GET /api/tenants). This
// is the setting an administrator writes for it: a switch, and who may call.

// SettingIdentityAPI holds it. Not exported with a configuration, like the
// internal plane's other accesses: the callers it lists are this platform's
// own names.
const SettingIdentityAPI = "identity_api"

// IdentityAPISettings is the setting.
type IdentityAPISettings struct {
	// Enabled is the switch: off, the internal plane lists nothing.
	Enabled bool `json:"enabled"`
	// Access says how a calling service is recognised and which are let in.
	Access InternalAccess `json:"access"`
}

// IdentityAPI reads the setting. Absent is off: a gateway hands the list of
// its accounts to nobody until an administrator says so.
func (s *Store) IdentityAPI(ctx context.Context) IdentityAPISettings {
	var m IdentityAPISettings
	if err := s.GetSetting(ctx, SettingIdentityAPI, &m); err != nil {
		m = IdentityAPISettings{}
	}
	if SanitizeInternalAccess(&m.Access) != nil {
		// A value nobody can read is not a reason to answer: off, and the
		// strictest mode that works everywhere.
		return IdentityAPISettings{Access: InternalAccess{Mode: InternalAccessToken, Callers: []string{}}}
	}
	return m
}

// SetIdentityAPI stores it, sanitised.
func (s *Store) SetIdentityAPI(ctx context.Context, m IdentityAPISettings) error {
	if err := SanitizeInternalAccess(&m.Access); err != nil {
		return err
	}
	return s.SetSetting(ctx, SettingIdentityAPI, m)
}
