package store

import (
	"context"
	"fmt"
)

// Application mail (NOTIF-06): the services behind the gateway send e-mail
// through its relay, from the internal plane, without ever holding the relay's
// credentials. This is the setting an administrator writes on the Mail relay
// screen; the sending itself is Enterprise code (ee/appmail).

// SettingAppMail holds it. Not exported with a configuration, like the
// internal plane's access: the callers it lists are this platform's own names.
const SettingAppMail = "app_mail"

// The bounds of one message, attachments included: what an installation gets
// when it says nothing, and the most it may ask - past which every relay
// refuses anyway.
const (
	AppMailDefaultMaxBytes = 10 << 20
	AppMailMinMaxBytes     = 64 << 10
	AppMailLimitMaxBytes   = 25 << 20
)

// AppMailSettings is the setting.
type AppMailSettings struct {
	// Enabled is the switch: off, the internal plane refuses every message.
	Enabled bool `json:"enabled"`
	// Access says how a calling service is recognised and which are let in.
	Access InternalAccess `json:"access"`
	// MaxBytes bounds one message, its bodies and its attachments together.
	MaxBytes int `json:"maxBytes"`
	// AccountsOnly refuses a plain address: a message then goes to accounts
	// of this gateway and to nobody else.
	AccountsOnly bool `json:"accountsOnly"`
}

// SanitizeAppMail normalises the setting and refuses what cannot be enforced.
func SanitizeAppMail(m *AppMailSettings) error {
	if err := SanitizeInternalAccess(&m.Access); err != nil {
		return err
	}
	if m.MaxBytes == 0 {
		m.MaxBytes = AppMailDefaultMaxBytes
	}
	if m.MaxBytes < AppMailMinMaxBytes || m.MaxBytes > AppMailLimitMaxBytes {
		return fmt.Errorf("largest message %d bytes: allowed is %d to %d (64 kB to 25 MB)",
			m.MaxBytes, AppMailMinMaxBytes, AppMailLimitMaxBytes)
	}
	return nil
}

// AppMail reads the setting. Absent is off: a gateway sends nobody's mail
// until an administrator says so.
func (s *Store) AppMail(ctx context.Context) AppMailSettings {
	var m AppMailSettings
	if err := s.GetSetting(ctx, SettingAppMail, &m); err != nil {
		m = AppMailSettings{}
	}
	if SanitizeAppMail(&m) != nil {
		// A value nobody can read is not a reason to send: off, and the
		// strictest mode that works everywhere.
		return AppMailSettings{Access: InternalAccess{Mode: InternalAccessToken, Callers: []string{}},
			MaxBytes: AppMailDefaultMaxBytes}
	}
	return m
}

// SetAppMail stores it, sanitised.
func (s *Store) SetAppMail(ctx context.Context, m AppMailSettings) error {
	if err := SanitizeAppMail(&m); err != nil {
		return err
	}
	return s.SetSetting(ctx, SettingAppMail, m)
}
