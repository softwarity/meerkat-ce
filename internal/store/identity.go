package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// DayRange is one allowed window on one weekday. Hours are WALL-CLOCK in the
// window's Timezone; the server brings now (a UTC instant) into that zone at
// evaluation time, so DST never shifts the human's window. A day may appear
// several times (split days, e.g. around lunch); an absent day is closed.
type DayRange struct {
	Day  int    `json:"day"`  // 1=Monday ... 7=Sunday
	From string `json:"from"` // "09:00"
	To   string `json:"to"`   // "18:00"
}

// BusinessAccess is the working-hours window (TENANT-04). One shape at every
// level: the global setting fills every field; a tenant override sets
// Inherited=false and its own values; a membership override may also bound by
// dates. Inherited=true means "use the level above" and the other fields are
// ignored.
type BusinessAccess struct {
	Inherited bool       `json:"inherited"`
	Timezone  string     `json:"timezone,omitempty"`
	Days      []DayRange `json:"days,omitempty"`     // empty = no weekday/hour restriction
	DateFrom  string     `json:"dateFrom,omitempty"` // membership level only
	DateTo    string     `json:"dateTo,omitempty"`
}

// Restricts reports whether this window actually restricts anything: a
// timezone alone does not, and neither does an empty schedule.
func (b BusinessAccess) Restricts() bool {
	return len(b.Days) > 0 || b.DateFrom != "" || b.DateTo != ""
}

// SanitizeBusinessAccess turns a window that says NOTHING into an inherited
// one - which is what a caller who never mentioned opening hours meant.
//
// The trap it closes: Go decodes a missing "businessAccess" as the zero value,
// whose Inherited is FALSE. The resolution then reads "this level overrides,
// with no restriction" and stops there, so a membership created through the
// API, an import or a group rule silently escaped the hours set on its
// organisation - and the organisation itself escaped the global ones. Nothing
// on screen said so: the console sends inherited:true and was never the
// culprit, which is why the hours looked like they worked.
//
// An EXPLICIT "no hours for this person" is still expressible: it is what a
// window with a timezone and no days means, and it keeps Inherited false.
func SanitizeBusinessAccess(b *BusinessAccess) {
	if !b.Inherited && !b.Restricts() && b.Timezone == "" {
		b.Inherited = true
	}
	if b.Inherited {
		// An inherited window carries no hours of its own: leftovers here would
		// come back to life the day somebody unticks the box. The dates stay:
		// on a membership they say when the person's access runs, whichever
		// level the hours come from (ResolveBusinessAccess).
		b.Timezone, b.Days = "", nil
	}
}

// Tenant is an isolation space (an organization - TENANT-01). Its settings
// inherit from the global ones unless overridden; SessionTTL "" means
// inherited (TENANT-05).
type Tenant struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	Enabled        bool           `json:"enabled"`
	BusinessAccess BusinessAccess `json:"businessAccess"`
	SessionTTL     string         `json:"sessionTTL"`
	// GroupMode (RBAC-03), a per-tenant call: "" defaults to cumulative,
	// MULTIPLE cumulates every group's roles, SINGLE makes the member pick one.
	GroupMode string `json:"groupMode"`
	// Fields are the organisation's custom fields' values, by name (MODEL-03):
	// defined in the tenant_fields setting, written by root or an app-admin
	// only, and forwarded on a route like any other fact about the caller.
	Fields map[string]string `json:"fields,omitempty"`
	// OwnFields are the fields the tenant's administrator defines for the
	// tenant itself, and OwnValues their values (userfields.go, "A tenant's
	// own fields"). On a save, nil keeps what is stored: a client that does
	// not know them does not erase them.
	OwnFields []UserField       `json:"ownFields,omitempty"`
	OwnValues map[string]string `json:"ownValues,omitempty"`
	// MemberFields are the fields the same administrator defines for each
	// member: the definitions live here, the values on each membership
	// (Membership.Fields), since one person has a value per tenant. nil on a
	// save keeps what is stored, as above.
	MemberFields []UserField `json:"memberFields,omitempty"`
	// Restricted closes, to whoever is signed in under this tenant, every
	// route that does not name it (Access.Admits): the tenant of a wall
	// screen, or of a partner let into one application, cannot be walked out
	// of by a route somebody adds later and gates on a role alone.
	Restricted bool `json:"restricted,omitempty"`
	// CreatedBy is the id of the user who created the tenant (audit), set once
	// and never changed. OwnerID is the current owner (TENANT-02): always set,
	// the creator by default, transferable in the Danger zone, and INDEPENDENT
	// of membership - an owner need not be a member. CreatedByName/OwnerName are
	// DISPLAY-only, computed by the admin GET (never persisted, harmless on a
	// round-trip).
	CreatedBy     string `json:"createdBy"`
	OwnerID       string `json:"ownerId"`
	CreatedByName string `json:"createdByName,omitempty"`
	OwnerName     string `json:"ownerName,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
	// Rev is the revision this row was READ at, carried back by a save so a
	// write built on a version somebody has replaced is refused. Zero means "I
	// read no version" and still wins - see rev.go.
	Rev int64 `json:"rev,omitempty"`
}

// The tenancy modes. Single is the default and the only one a community
// build offers: ONE implicit organisation, created at first boot, which the
// console never names - someone protecting three internal applications has no
// reason to learn the word. Multi is the Enterprise mode and is chosen at
// startup, once: the two shapes cannot be swapped under a live database.
const (
	TenancySingle = "single"
	TenancyMulti  = "multi"

	// DefaultTenantID is the organisation every single-tenant installation
	// hangs off. It exists in multi mode too - it is simply the first one -
	// so nothing in the RBAC model needs a special case for "no organisation".
	DefaultTenantID   = "default"
	defaultTenantName = "Default"
)

// Membership types (TENANT-02 revised): ADMINs administer the tenant, USERs
// belong to it. Ownership is NOT a membership type - it lives on the tenant
// (Tenant.OwnerID), decoupled so an owner need not be a member. Tenant
// administration is either this relation (ADMIN) or ownership.
const (
	MemberAdmin = "ADMIN"
	MemberUser  = "USER"
)

func validMemberType(t string) error {
	switch t {
	case MemberAdmin, MemberUser:
		return nil
	}
	return fmt.Errorf("membership type %q is not allowed: allowed types are ADMIN, USER (ownership lives on the tenant, not the membership)", t)
}

// validTristate guards the inherit/override columns (mfa_required): "" defers to
// the level above, "true"/"false" pin the value at this level.
func validTristate(v string) error {
	switch v {
	case "", "true", "false":
		return nil
	}
	return fmt.Errorf("value %q is not allowed: use \"\" (inherit), \"true\" or \"false\"", v)
}

// Membership ties a user to a tenant with a type and per-member overrides
// (TENANT-04/05: business access and session TTL inherit from the tenant
// unless overridden here).
type Membership struct {
	UserID         string         `json:"userId"`
	TenantID       string         `json:"tenantId"`
	Type           string         `json:"type"`
	Enabled        bool           `json:"enabled"`
	BusinessAccess BusinessAccess `json:"businessAccess"`
	SessionTTL     string         `json:"sessionTTL"`
	// Fields are this member's values for the fields its tenant defines for
	// its members (Tenant.MemberFields): carried by the membership, since the
	// same person has a value per tenant. nil on a save keeps what is stored:
	// a group rule, an import or an agent that does not know them does not
	// erase them.
	Fields    map[string]string `json:"fields,omitempty"`
	CreatedAt int64             `json:"createdAt"`
	UpdatedAt int64             `json:"updatedAt"`
}

// Member is a membership joined with the user's identity - what the tenant
// administration screen lists.
type Member struct {
	Membership
	Username         string `json:"username"`
	Fullname         string `json:"fullname"`
	Email            string `json:"email"`
	LastConnectionAt int64  `json:"lastConnectionAt"`
	// AccountHours is the account's own working-hours window (TENANT-04):
	// what a member's inherited hours fall back on before its organisation's,
	// shown to the organisation's administrators, who cannot open the account.
	AccountHours BusinessAccess `json:"accountHours"`
}

// UserTenant is a membership joined with the tenant - what /api/me reports
// (drives the console's role classes and the tenant switcher).
type UserTenant struct {
	TenantID   string `json:"tenantId"`
	TenantName string `json:"tenantName"`
	Type       string `json:"type"`
	Enabled    bool   `json:"enabled"`
}

// SaveTenant inserts or replaces a tenant by ID.
func (s *Store) SaveTenant(ctx context.Context, t Tenant) error {
	// See rev.go: a write built on a version somebody has replaced is refused.
	if err := s.checkRev(ctx, "tenants", "tenant", t.ID, t.Rev); err != nil {
		return err
	}
	// Same trap one level up: an organisation created without opening hours
	// used to OVERRIDE the global ones with nothing, so the installation's
	// window stopped applying to it.
	SanitizeBusinessAccess(&t.BusinessAccess)
	ba, err := json.Marshal(t.BusinessAccess)
	if err != nil {
		return fmt.Errorf("store: tenant %q: encode business access: %w", t.Name, err)
	}
	now := time.Now().Unix()
	// created_by is set on INSERT only - an update NEVER rewrites who created
	// the tenant (it is stamped once at creation). owner_id IS updatable (the
	// caller carries it forward on a plain update, or changes it on transfer).
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO tenants (id, name, description, enabled, business_access, session_ttl, group_mode, created_by, owner_id, fields, own_fields, own_values, member_fields, restricted, created_at, updated_at, rev)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
		 ON CONFLICT(id) DO UPDATE SET
		   name = excluded.name, description = excluded.description, enabled = excluded.enabled,
		   business_access = excluded.business_access, session_ttl = excluded.session_ttl,
		   group_mode = excluded.group_mode, owner_id = excluded.owner_id, fields = excluded.fields,
		   own_fields = excluded.own_fields, own_values = excluded.own_values,
		   member_fields = excluded.member_fields, restricted = excluded.restricted,
		   updated_at = excluded.updated_at, rev = tenants.rev + 1`,
		t.ID, t.Name, t.Description, t.Enabled, string(ba), t.SessionTTL, t.GroupMode, t.CreatedBy, t.OwnerID, encodeFields(t.Fields), encodeFieldDefs(t.OwnFields), encodeFields(t.OwnValues), encodeFieldDefs(t.MemberFields), t.Restricted, now, now)
	if err != nil {
		return fmt.Errorf("store: save tenant %q: %w", t.Name, err)
	}
	return nil
}

// GetTenant returns one tenant by ID, or an error wrapping sql.ErrNoRows.
func (s *Store) GetTenant(ctx context.Context, id string) (Tenant, error) {
	var t Tenant
	var ba, fields, ownFields, ownValues, memberFields string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, enabled, business_access, session_ttl, group_mode, created_by, owner_id, fields, own_fields, own_values, member_fields, restricted, created_at, updated_at, rev
		 FROM tenants WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Description, &t.Enabled, &ba, &t.SessionTTL, &t.GroupMode, &t.CreatedBy, &t.OwnerID, &fields, &ownFields, &ownValues, &memberFields, &t.Restricted, &t.CreatedAt, &t.UpdatedAt, &t.Rev)
	if err != nil {
		return Tenant{}, fmt.Errorf("store: get tenant %q: %w", id, err)
	}
	if err := json.Unmarshal([]byte(ba), &t.BusinessAccess); err != nil {
		return Tenant{}, fmt.Errorf("store: tenant %q: bad business access: %w", id, err)
	}
	t.Fields = decodeFields(fields)
	t.OwnFields, t.OwnValues = decodeFieldDefs(ownFields), decodeFields(ownValues)
	t.MemberFields = decodeFieldDefs(memberFields)
	return t, nil
}

// AnyTenantRestricted says whether some organisation is restricted at all:
// what lets a gateway that has none serve its open routes without reading a
// session.
func (s *Store) AnyTenantRestricted(ctx context.Context) bool {
	var on bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tenants WHERE restricted)`).Scan(&on); err != nil {
		return false
	}
	return on
}

// TenantRestricted says whether the organisation opens only the routes that
// name it. False for no organisation and for one that cannot be read: a
// restriction is something a tenant was given, never a default.
func (s *Store) TenantRestricted(ctx context.Context, id string) bool {
	if id == "" {
		return false
	}
	var on bool
	if err := s.db.QueryRowContext(ctx, `SELECT restricted FROM tenants WHERE id = ?`, id).Scan(&on); err != nil {
		return false
	}
	return on
}

// ListTenants returns every tenant ordered by name.
func (s *Store) ListTenants(ctx context.Context) ([]Tenant, error) {
	return s.listTenants(ctx,
		`SELECT id, name, description, enabled, business_access, session_ttl, group_mode, created_by, owner_id, fields, own_fields, own_values, member_fields, restricted, created_at, updated_at, rev
		 FROM tenants ORDER BY name ASC`)
}

// ListTenantsAdministeredBy returns the tenants the user administers, ordered
// by name - those they OWN (owner_id) or ADMIN (membership). A tenant admin
// sees exactly these; root uses ListTenants instead.
func (s *Store) ListTenantsAdministeredBy(ctx context.Context, userID string) ([]Tenant, error) {
	return s.listTenants(ctx,
		`SELECT t.id, t.name, t.description, t.enabled, t.business_access, t.session_ttl, t.group_mode, t.created_by, t.owner_id, t.fields, t.own_fields, t.own_values, t.member_fields, t.restricted, t.created_at, t.updated_at, t.rev
		 FROM tenants t
		 LEFT JOIN memberships m ON m.tenant_id = t.id AND m.user_id = ?
		 WHERE t.owner_id = ? OR (m.type = 'ADMIN' AND m.enabled = ?)
		 ORDER BY t.name ASC`, userID, userID, true)
}

func (s *Store) listTenants(ctx context.Context, query string, args ...any) ([]Tenant, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list tenants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var tenants []Tenant
	for rows.Next() {
		var t Tenant
		var ba, fields, ownFields, ownValues, memberFields string
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Enabled, &ba, &t.SessionTTL, &t.GroupMode, &t.CreatedBy, &t.OwnerID, &fields, &ownFields, &ownValues, &memberFields, &t.Restricted, &t.CreatedAt, &t.UpdatedAt, &t.Rev); err != nil {
			return nil, fmt.Errorf("store: scan tenant: %w", err)
		}
		if err := json.Unmarshal([]byte(ba), &t.BusinessAccess); err != nil {
			return nil, fmt.Errorf("store: tenant %q: bad business access: %w", t.ID, err)
		}
		t.Fields = decodeFields(fields)
		t.OwnFields, t.OwnValues = decodeFieldDefs(ownFields), decodeFields(ownValues)
		t.MemberFields = decodeFieldDefs(memberFields)
		tenants = append(tenants, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list tenants: %w", err)
	}
	return tenants, nil
}

// DeleteTenant removes a tenant (memberships cascade) and reports whether it
// existed.
func (s *Store) DeleteTenant(ctx context.Context, id string) (bool, error) {
	s.queueOIDCLogouts(ctx, OIDCLogoutTenant, false, `tenant_id = ?`, id)
	gone := false
	err := s.inTx(ctx, "delete tenant "+id, func(tx *transaction) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM tenants WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("store: delete tenant %q: %w", id, err)
		}
		n, _ := res.RowsAffected()
		gone = n > 0
		if !gone {
			return nil
		}
		if err := dropMobilePairingsOn(ctx, tx, "tenant "+id, "tenant_id = ?", id); err != nil {
			return err
		}
		return dropTenantRows(ctx, tx, id)
	})
	if gone && err == nil {
		s.sessionsChanged()
	}
	return gone && err == nil, err
}

// dropTenantRows deletes, inside the transaction that deletes a tenant, the
// rows that carry its id with no foreign key to cascade them: the sessions
// open in it, the API tokens scoped to it (their refresh tokens cascade), its
// schedules with their history, its notifications with their readers and
// pushes, and the OIDC codes and refresh tokens issued in it. Left behind, a
// session or a token would keep answering for a tenant that no longer exists,
// and a schedule would keep calling on its behalf.
//
// The sign-in history is the person's before it is the tenant's: its lines
// lose the tenant's id and stay in the account's whole history.
func dropTenantRows(ctx context.Context, ex execer, id string) error {
	for _, del := range []struct{ what, query string }{
		{"sessions", `DELETE FROM sessions WHERE tenant_id = ?`},
		{"API tokens", `DELETE FROM api_tokens WHERE tenant_id = ?`},
		{"schedule history", `DELETE FROM schedule_runs WHERE schedule_id IN (SELECT id FROM schedules WHERE tenant_id = ?)`},
		{"schedules", `DELETE FROM schedules WHERE tenant_id = ?`},
		{"notification readers", `DELETE FROM notification_recipients WHERE notification_id IN (SELECT id FROM notifications WHERE tenant_id = ?)`},
		{"notification pushes", `DELETE FROM notification_pushes WHERE notification_id IN (SELECT id FROM notifications WHERE tenant_id = ?)`},
		{"notifications", `DELETE FROM notifications WHERE tenant_id = ?`},
		{"OIDC codes", `DELETE FROM oidc_codes WHERE tenant_id = ?`},
		{"OIDC refresh tokens", `DELETE FROM oidc_refresh WHERE tenant_id = ?`},
		{"sign-in history", `UPDATE login_events SET tenant_id = '' WHERE tenant_id = ?`},
	} {
		if _, err := ex.ExecContext(ctx, del.query, id); err != nil {
			return fmt.Errorf("store: delete tenant %q: its %s: %w", id, del.what, err)
		}
	}
	return nil
}

// inTx runs fn in a transaction, committed when fn succeeds and rolled back
// otherwise.
//
// For a delete that takes several statements: the row and what hangs on it go
// together or not at all, so a failure half way never leaves a device paired
// to a tenant that is gone, or a history about a schedule nobody can name.
// what names the operation in the error a failed begin or commit returns.
func (s *Store) inTx(ctx context.Context, what string, fn func(tx *transaction) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	return nil
}

// SetTenantOwner reassigns a tenant's owner (TENANT-02 transfer). The new owner
// need not be a member; the previous owner keeps whatever membership they had.
// Reports whether the tenant existed.
func (s *Store) SetTenantOwner(ctx context.Context, tenantID, ownerID string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE tenants SET owner_id = ?, updated_at = ? WHERE id = ?`,
		ownerID, time.Now().Unix(), tenantID)
	if err != nil {
		return false, fmt.Errorf("store: set owner of tenant %q: %w", tenantID, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SaveMembership inserts or replaces the relation between a user and a tenant.
func (s *Store) SaveMembership(ctx context.Context, m Membership) error {
	if err := validMemberType(m.Type); err != nil {
		return fmt.Errorf("store: membership %s@%s: %w", m.UserID, m.TenantID, err)
	}
	// Here rather than in the handler: a membership is also written by an
	// import and by the group rules, and a window nobody stated must mean
	// "inherit" wherever it comes from.
	SanitizeBusinessAccess(&m.BusinessAccess)
	ba, err := json.Marshal(m.BusinessAccess)
	if err != nil {
		return fmt.Errorf("store: membership %s@%s: encode business access: %w", m.UserID, m.TenantID, err)
	}
	now := time.Now().Unix()
	// The values are rewritten only by a caller that states them.
	keepFields := ""
	if m.Fields != nil {
		keepFields = ", fields = excluded.fields"
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO memberships (user_id, tenant_id, type, enabled, business_access, session_ttl, fields, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, tenant_id) DO UPDATE SET
		   type = excluded.type, enabled = excluded.enabled,
		   business_access = excluded.business_access, session_ttl = excluded.session_ttl,
		   updated_at = excluded.updated_at`+keepFields,
		m.UserID, m.TenantID, m.Type, m.Enabled, string(ba), m.SessionTTL, encodeFields(m.Fields), now, now)
	if err != nil {
		return fmt.Errorf("store: save membership %s@%s: %w", m.UserID, m.TenantID, err)
	}
	s.rightsChanged(m.TenantID, m.UserID)
	return nil
}

// DeleteMembership removes a user from a tenant and reports whether the
// relation existed.
func (s *Store) DeleteMembership(ctx context.Context, userID, tenantID string) (bool, error) {
	gone := false
	err := s.inTx(ctx, "delete membership "+userID+"@"+tenantID, func(tx *transaction) error {
		res, err := tx.ExecContext(ctx,
			`DELETE FROM memberships WHERE user_id = ? AND tenant_id = ?`, userID, tenantID)
		if err != nil {
			return fmt.Errorf("store: delete membership %s@%s: %w", userID, tenantID, err)
		}
		n, _ := res.RowsAffected()
		gone = n > 0
		if !gone {
			return nil
		}
		// The groups were held AS a member of this tenant: they go with the
		// membership, whoever placed them. Left behind, they would come back
		// the day the account joins again.
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM member_groups WHERE user_id = ? AND tenant_id = ?`, userID, tenantID); err != nil {
			return fmt.Errorf("store: drop the groups of %s@%s: %w", userID, tenantID, err)
		}
		// A device paired for this tenant has nothing left to open there.
		return dropMobilePairingsOn(ctx, tx, "member "+userID+"@"+tenantID, "user_id = ? AND tenant_id = ?", userID, tenantID)
	})
	if err != nil {
		return false, err
	}
	if gone {
		s.sessionsChanged()
		s.rightsChanged(tenantID, userID)
	}
	return gone, nil
}

// GetMembership returns the relation or an error wrapping sql.ErrNoRows.
func (s *Store) GetMembership(ctx context.Context, userID, tenantID string) (Membership, error) {
	var m Membership
	var ba, fields string
	err := s.db.QueryRowContext(ctx,
		`SELECT user_id, tenant_id, type, enabled, business_access, session_ttl, fields, created_at, updated_at
		 FROM memberships WHERE user_id = ? AND tenant_id = ?`, userID, tenantID).
		Scan(&m.UserID, &m.TenantID, &m.Type, &m.Enabled, &ba, &m.SessionTTL, &fields, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return Membership{}, fmt.Errorf("store: get membership %s@%s: %w", userID, tenantID, err)
	}
	if err := json.Unmarshal([]byte(ba), &m.BusinessAccess); err != nil {
		return Membership{}, fmt.Errorf("store: membership %s@%s: bad business access: %w", userID, tenantID, err)
	}
	m.Fields = decodeFields(fields)
	return m, nil
}

// ListMembers returns the members of a tenant (membership + identity), admins
// first, then users, alphabetically inside each type. Ownership is not a
// membership type (Tenant.OwnerID) - an owner appears here only if also a member.
func (s *Store) ListMembers(ctx context.Context, tenantID string) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT m.user_id, m.tenant_id, m.type, m.enabled, m.business_access, m.session_ttl, m.fields,
		        m.created_at, m.updated_at, u.username, u.fullname, u.email, u.last_connection_at,
		        u.business_access
		 FROM memberships m
		 JOIN users u ON u.id = m.user_id
		 WHERE m.tenant_id = ?
		 ORDER BY CASE m.type WHEN 'ADMIN' THEN 0 ELSE 1 END, u.username ASC`,
		tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list members of %q: %w", tenantID, err)
	}
	defer func() { _ = rows.Close() }()
	var members []Member
	for rows.Next() {
		var m Member
		var ba, own, fields string
		if err := rows.Scan(&m.UserID, &m.TenantID, &m.Type, &m.Enabled, &ba, &m.SessionTTL, &fields,
			&m.CreatedAt, &m.UpdatedAt, &m.Username, &m.Fullname, &m.Email, &m.LastConnectionAt, &own); err != nil {
			return nil, fmt.Errorf("store: scan member: %w", err)
		}
		if err := json.Unmarshal([]byte(ba), &m.BusinessAccess); err != nil {
			return nil, fmt.Errorf("store: member %s@%s: bad business access: %w", m.UserID, tenantID, err)
		}
		m.AccountHours = decodeBusinessAccess(own)
		m.Fields = decodeFields(fields)
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list members of %q: %w", tenantID, err)
	}
	return members, nil
}

// ListUserTenants returns the tenants a user belongs to, with the membership
// type - the /api/me shape.
func (s *Store) ListUserTenants(ctx context.Context, userID string) ([]UserTenant, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.name, m.type, m.enabled AND t.enabled
		 FROM memberships m
		 JOIN tenants t ON t.id = m.tenant_id
		 WHERE m.user_id = ?
		 ORDER BY t.name ASC`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list tenants of %q: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []UserTenant
	for rows.Next() {
		var ut UserTenant
		if err := rows.Scan(&ut.TenantID, &ut.TenantName, &ut.Type, &ut.Enabled); err != nil {
			return nil, fmt.Errorf("store: scan user tenant: %w", err)
		}
		out = append(out, ut)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list tenants of %q: %w", userID, err)
	}
	return out, nil
}

// Global setting keys. Every level below (tenant, membership) inherits from
// these unless it overrides (TENANT-04/05). The data plane's "/" trap is NOT a
// setting - it is an ordinary catch-all route ordered last (ROUTE-10).
const (
	SettingBusinessAccess = "business_access"
	SettingSessionTTL     = "session_ttl"
	SettingBranding       = "branding"
	// SettingMFARequired is the gateway-wide second-factor policy (MFA-04): when
	// true, every user must enrol a TOTP before the flow completes. A per-user
	// override on the user record may force it on/off (MFARequiredForUser).
	SettingMFARequired = "mfa_required"
	// SettingTrustedBrowser is the gateway-wide trusted-browser policy (MFA-03):
	// whether users may skip the TOTP challenge on a remembered browser, and the
	// ISO-8601 duration of that trust (TrustedBrowserPolicy).
	SettingTrustedBrowser = "trusted_browser"
	// SettingSMTP is the gateway-wide outbound e-mail config (mail.Config):
	// confirmations, admin notifications, later password resets.
	SettingSMTP = "smtp"
	// SettingPagesScheme decides the flow pages' light/dark behaviour (THEME-05):
	// "" lets the visitor choose (their system to begin with, then a button that
	// remembers), "light" or "dark" imposes one and removes the button.
	//
	// Imposing is not a whim: the pages sit in FRONT of an application that may
	// only know one look. A sign-in page following the visitor's dark system,
	// handing over to a portal that is light-only, reads as two products - and
	// the integrator cannot fix it from their side.
	SettingPagesScheme = "pages_scheme"
	// SettingPageLayout is how those same pages are ARRANGED (PAGE-02) - see
	// PageLayout. Colours answer "what does it look like", this one answers
	// "where is everything", and they are set on two tabs of one screen.
	SettingPageLayout = "page_layout"
	// SettingPortal is the navigation portal (PORTAL-01): the header-or-rail
	// bar shown across the proxied applications, and the modules it lists. See
	// PortalConfig. Global, ships OFF - an installation that upgrades keeps its
	// per-route user buttons until someone builds a portal.
	SettingPortal = "portal"
	// SettingTelemetry is where this gateway's traces go and how much of them
	// (OBS-04): the collector's address, the credential as a vault reference,
	// the sampling rate and the ceiling. Delivered off, Enterprise.
	SettingTelemetry = "telemetry"
	// SettingTLS is which HTTPS doors are open and whether an authority issues
	// certificates on its own (certs.Settings). The MATERIAL lives in its own
	// table - this holds only the switches, so turning HTTPS off never risks
	// touching a private key.
	SettingTLS = "tls"
	// SettingIssuesEnabled turns on the embedded issue tracker (ISSUE-04):
	// the user-button of proxied apps gains a "Report an issue" panel and the
	// data plane accepts reports. Ships OFF; the switch lives on the Issues
	// screen, next to what it fills.
	SettingIssuesEnabled = "issues_enabled"
	// SettingAgentEnabled opens the agent endpoint (MCP-01): /mcp on the
	// control plane, where an administrator's agent reads this gateway.
	// Ships OFF, like the issue tracker and for the same reason - a surface
	// nobody asked for should not appear on an upgrade. A control-plane token
	// is still required either way; this is the switch that says the door
	// exists at all, and it lives on the Access tokens screen, next to the
	// tokens that open it.
	SettingAgentEnabled = "agent_enabled"
	// SettingTenancy records the mode this installation was FIRST started in:
	// TenancySingle (one implicit organisation, the notion never surfaces) or
	// TenancyMulti. It is chosen at startup and never changes afterwards -
	// switching would either hide live organisations or leave every account
	// belonging nowhere - so this is the memory a later boot is checked
	// against, not a knob the console turns.
	SettingTenancy = "tenancy"
	// SettingTenancyChosen marks the mode as settled: the -tenancy flag seeds
	// it on a first boot, the console owns it afterwards.
	SettingTenancyChosen = "tenancy_chosen"
	// SettingRegistration is the self-registration policy (AUTH-12): who may
	// create their own account. Ships closed.
	SettingRegistration = "registration"
	// SettingRateLimit throttles the credential endpoints (RateLimitPolicy).
	SettingRateLimit = "rate_limit"
	// SettingAPITokens is the gateway-wide personal-API-token policy (AUTH-16):
	// whether users may mint and use them. Missing = allowed.
	SettingAPITokens = "api_tokens"
	// SettingPasskeys is the gateway-wide passkey policy (AUTH-15): whether
	// users may register passkeys and sign in with them. Global, never per
	// tenant: a passkey login happens before the tenant is known.
	SettingPasskeys = "passkeys_allowed"
	// SettingMFAEmailOTP opens the second-factor-by-mail FALLBACK (MFA-02): an
	// account already enrolled in TOTP may, at the challenge, ask for a code by
	// e-mail when it cannot reach its authenticator. Ships OFF - it is a new
	// delivery path, and a code in an inbox is a weaker factor than one in an
	// app, so turning it on is a decision, not a default. It does nothing
	// unless a relay is configured and the account carries an address.
	SettingMFAEmailOTP = "mfa_email_otp"
	// SettingMFAPhoneApproval lets a sign-in be approved on the paired phone
	// (MOBILE-06), a second factor beside the code. Ships OFF: it is
	// Enterprise, and it means a phone answering for the account.
	SettingMFAPhoneApproval = "mfa_phone_approval"
	// SettingEmailSignin opens signing in with a code mailed to the address
	// (AUTH-16), INSTEAD of a password. Ships OFF, and for a reason worth
	// writing where the key is declared: it makes the mailbox the credential.
	// It is a first factor only - the second factor still runs behind it - and
	// it is never mounted on the control plane, so no mailbox opens the
	// console.
	SettingEmailSignin = "email_signin"
	// One-time guard: the theme presets have been topped up into an existing
	// install (THEME-04). Prevents resurrecting a preset the admin deleted.
	SettingThemePresetsSeeded = "theme_presets_seeded"
	// SettingConfigSeed records the configuration file this gateway was seeded
	// from and its digest (CFG-03). It is what stops a bootstrap file from
	// being replayed at every restart, quietly resurrecting what an admin
	// deleted in the console. Never exported: it describes this install's
	// history, not how it is configured.
	SettingConfigSeed = "config_seed"
	// SettingVaultSeed records the encrypted vault file this gateway ingested
	// (VAULT-03), same guard and same reason as SettingConfigSeed: a file left
	// in a compose must not be replayed at every restart.
	SettingVaultSeed = "vault_seed"
)

// SupportedLanguages is every language the flow pages can speak - the
// catalogue lives in internal/auth; keep both in sync when adding one.
var SupportedLanguages = []string{"ar", "de", "en", "es", "fr", "he", "hi", "id", "it", "ja", "ko", "nl", "pl", "pt", "ro", "ru", "sv", "th", "tr", "uk", "vi", "zh-Hans"}

// defaultBusinessAccess opens every day around the clock - restricting is an
// explicit admin act, never a default.
func defaultBusinessAccess() BusinessAccess {
	days := make([]DayRange, 7)
	for i := range days {
		days[i] = DayRange{Day: i + 1, From: "00:00", To: "23:59"}
	}
	return BusinessAccess{Timezone: "UTC", Days: days}
}

// seedDefaultSettings writes the global defaults on first start (missing keys
// only - an existing value is never overwritten).
func (s *Store) seedDefaultSettings() error {
	ba, err := json.Marshal(defaultBusinessAccess())
	if err != nil {
		return fmt.Errorf("store: seed settings: %w", err)
	}
	branding, err := json.Marshal(DefaultBranding())
	if err != nil {
		return fmt.Errorf("store: seed settings: %w", err)
	}
	trusted, err := json.Marshal(TrustedBrowserPolicy{Allowed: false, TTL: "P7D"})
	if err != nil {
		return fmt.Errorf("store: seed settings: %w", err)
	}
	layout, err := json.Marshal(DefaultPageLayout())
	if err != nil {
		return fmt.Errorf("store: seed settings: %w", err)
	}
	portal, err := json.Marshal(DefaultPortalConfig())
	if err != nil {
		return fmt.Errorf("store: seed settings: %w", err)
	}
	pwPolicy, err := json.Marshal(DefaultPasswordPolicy())
	if err != nil {
		return fmt.Errorf("store: seed settings: %w", err)
	}
	defaults := map[string]string{
		SettingBusinessAccess: string(ba),
		SettingSessionTTL:     `"PT30M"`,
		SettingBranding:       string(branding),
		SettingMFARequired:    `false`,
		SettingPasskeys:       `true`,
		SettingMFAEmailOTP:    `false`,
		SettingEmailSignin:    `false`,
		SettingTrustedBrowser: string(trusted),
		// AUTH-10: the eight characters the code used to demand in four
		// places, now in one, and raisable.
		SettingPasswordPolicy: string(pwPolicy),
		// Empty: the visitor decides, which is right until an integrator tells
		// us their application only knows one look.
		SettingPagesScheme: `""`,
		// The arrangement every version until now served: an installation that
		// upgrades must not find its pages redrawn.
		SettingPageLayout: string(layout),
		// Off: an installation that upgrades keeps its per-route user buttons
		// until an operator builds a portal.
		SettingPortal: string(portal),
		// Single until someone says otherwise at startup, with a license.
		SettingTenancy: `"` + TenancySingle + `"`,
	}
	for key, value := range defaults {
		if _, err := s.db.Exec(
			`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING`,
			key, value); err != nil {
			return fmt.Errorf("store: seed setting %q: %w", key, err)
		}
	}
	return nil
}

// Tenancy reports the mode this installation runs in, defaulting to single
// for a database written before the setting existed.
func (s *Store) Tenancy(ctx context.Context) string {
	var mode string
	if err := s.GetSetting(ctx, SettingTenancy, &mode); err != nil || mode == "" {
		return TenancySingle
	}
	return mode
}

// TenancyWasChosen reports whether the mode has been settled already - by a
// first boot or by the console. Before that, the flag gets to seed it; after,
// the console owns it.
func (s *Store) TenancyWasChosen(ctx context.Context) (bool, error) {
	var chosen bool
	if err := s.GetSetting(ctx, SettingTenancyChosen, &chosen); err != nil {
		return false, nil // absent on a database written before the setting
	}
	return chosen, nil
}

// SetTenancy records the mode and marks it as chosen. Switching is allowed in
// both directions and at any time: it is read per request, so it takes effect
// immediately and reverses just as fast. Going down to single with several
// organisations does NOT delete anything - the others stop being served, which
// is what the caller is told to confirm.
func (s *Store) SetTenancy(ctx context.Context, mode string) error {
	if mode != TenancySingle && mode != TenancyMulti {
		return fmt.Errorf("tenancy %q is not allowed: use %q or %q", mode, TenancySingle, TenancyMulti)
	}
	if err := s.SetSetting(ctx, SettingTenancy, mode); err != nil {
		return err
	}
	return s.SetSetting(ctx, SettingTenancyChosen, true)
}

// PrimaryTenant is the organisation a single-tenant installation serves: the
// FIRST one, not a hard-coded id - an installation that created its own
// organisations has no "default", and picking by id would serve none of them.
//
// Oldest first, and the SEEDED one wins a tie. Insertion order used to answer
// this, through SQLite's rowid - which PostgreSQL does not have, and which was
// standing in for the tie-break rather than for the age: created_at has a
// second's resolution, so an installation that writes its organisations in the
// same second as its boot has several rows claiming to be the oldest.
//
// The seeded organisation is what a fresh install must keep serving, so it
// takes the tie explicitly. Past that it is alphabetical, which means nothing -
// but by then every candidate was created in the same second and nothing else
// would mean more.
func (s *Store) PrimaryTenant(ctx context.Context) (Tenant, error) {
	list, err := s.listTenants(ctx,
		`SELECT id, name, description, enabled, business_access, session_ttl, group_mode, created_by, owner_id, fields, own_fields, own_values, member_fields, restricted, created_at, updated_at, rev
		 FROM tenants
		 ORDER BY created_at ASC, CASE WHEN id = ? THEN 0 ELSE 1 END, id ASC LIMIT 1`, DefaultTenantID)
	if err != nil {
		return Tenant{}, err
	}
	if len(list) == 0 {
		return Tenant{}, fmt.Errorf("store: no tenant at all, which cannot happen: one is seeded at first boot")
	}
	return list[0], nil
}

// CountTenants is what a boot checks before accepting single mode: switching
// an installation that holds several organisations down to one would hide
// live data behind an interface that no longer mentions it.
func (s *Store) CountTenants(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count tenants: %w", err)
	}
	return n, nil
}

// seedDefaultTenant creates the implicit organisation on a database that has
// none. Every installation has one from its first boot, single or multi, so
// groups and memberships always have somewhere to hang and no code path has
// to answer "what if there is no organisation".
func (s *Store) seedDefaultTenant() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM tenants`).Scan(&n); err != nil {
		return fmt.Errorf("store: seed default tenant: %w", err)
	}
	if n > 0 {
		return nil
	}
	ba, err := json.Marshal(BusinessAccess{Inherited: true})
	if err != nil {
		return fmt.Errorf("store: seed default tenant: %w", err)
	}
	now := time.Now().Unix()
	// ON CONFLICT: the count above is a question asked before the write, and
	// a second gateway seeding the same database between the two must find its
	// insert a no-op rather than a failed start. (On PostgreSQL the migration
	// lock already serialises them; this is what keeps it true without one.)
	if _, err := s.db.Exec(
		`INSERT INTO tenants (id, name, description, enabled, business_access, session_ttl, group_mode, created_by, owner_id, created_at, updated_at)
		 VALUES (?, ?, '', ?, ?, '', '', '', '', ?, ?)
		 ON CONFLICT DO NOTHING`,
		DefaultTenantID, defaultTenantName, true, string(ba), now, now); err != nil {
		return fmt.Errorf("store: seed default tenant: %w", err)
	}
	return nil
}

// GetSetting decodes the global setting stored under key into out.
func (s *Store) GetSetting(ctx context.Context, key string, out any) error {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if err != nil {
		return fmt.Errorf("store: get setting %q: %w", key, err)
	}
	if err := json.Unmarshal([]byte(value), out); err != nil {
		return fmt.Errorf("store: setting %q: bad value: %w", key, err)
	}
	return nil
}

// SettingIfSet is GetSetting for a setting that may never have been written:
// then out is left as it is (its zero value is the default) and nil comes
// back. Any other failure is returned, for the callers that must not take
// "the database did not answer" for "off".
func (s *Store) SettingIfSet(ctx context.Context, key string, out any) error {
	if err := s.GetSetting(ctx, key, out); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

// SetSetting stores a global setting as JSON under key.
func (s *Store) SetSetting(ctx context.Context, key string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("store: setting %q: %w", key, err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, string(encoded))
	if err != nil {
		return fmt.Errorf("store: set setting %q: %w", key, err)
	}
	return nil
}

// Setting is one key and its value, for SetSettings.
type Setting struct {
	Key   string
	Value any
}

// SetSettings writes several settings in ONE transaction: a screen saved in
// one request is saved whole or not at all, never half applied with an error
// in the caller's hands.
func (s *Store) SetSettings(ctx context.Context, settings ...Setting) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set settings: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, st := range settings {
		encoded, err := json.Marshal(st.Value)
		if err != nil {
			return fmt.Errorf("store: setting %q: %w", st.Key, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			st.Key, string(encoded)); err != nil {
			return fmt.Errorf("store: set setting %q: %w", st.Key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set settings: %w", err)
	}
	return nil
}

// ErrNoRows re-exports the sentinel for callers that translate absence to 404.
var ErrNoRows = sql.ErrNoRows
