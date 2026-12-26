package config

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/softwarity/meerkat/internal/edition"
	"github.com/softwarity/meerkat/internal/gateway"
	"github.com/softwarity/meerkat/internal/idp"
	"github.com/softwarity/meerkat/internal/license"
	"github.com/softwarity/meerkat/internal/routing"
	"github.com/softwarity/meerkat/internal/store"
	"github.com/softwarity/meerkat/internal/vault"
)

// Importing a configuration, in two steps: what WOULD happen, then what
// happens. The preview exists because an import is the one moment an admin can
// still change their mind, and because it is where the missing secrets are
// asked for - later, nobody remembers what ${ldap-bind} was.

// The actions a change can carry.
const (
	ActionAdd    = "add"
	ActionUpdate = "update"
	ActionSame   = "same"
	ActionRemove = "remove"
)

// Change is one object the import would touch, in the words the console shows.
type Change struct {
	// Kind is the section: route, role, authProvider, theme, setting, mailRelay.
	Kind   string `json:"kind"`
	ID     string `json:"id,omitempty"`
	Label  string `json:"label"`
	Action string `json:"action"`
	// Fields names what moved inside a setting that is updated: a setting is
	// one object holding many things (the TLS one holds every declared name),
	// and "tls updated" in a trail says nothing about which of them.
	Fields []string `json:"fields,omitempty"`
}

// MissingRef is a ${name} the document points at that the vault does not hold.
// The import goes through anyway and creates the entry EMPTY: a hole listed on
// the vault screen gets found, whereas a reference resolving to nothing is
// discovered in production, by a route that stops working.
type MissingRef struct {
	Name string `json:"name"`
	// Kind is what the entry has to be: a reference sitting in a declared
	// secret field must become a secret (encrypted at rest), anything else is
	// an ordinary value (a hostname, a header).
	Kind  string `json:"kind"`
	Scope string `json:"scope"`
	// Used is where the document references it, so the admin recognises what
	// they are being asked for.
	Used []string `json:"used,omitempty"`
}

// Plan is what an import would do. It is returned by the preview AND by the
// apply, so the console shows the same list before and after.
type Plan struct {
	Changes []Change     `json:"changes"`
	Missing []MissingRef `json:"missing"`
	// MissingFiles are the media the document NAMES and the import did not
	// receive - a package unzipped by hand, or a plain YAML, which never
	// carries a media. Listed rather than refused, and rather than silently
	// clearing the declaration: same rule as the branding's pictures, what a
	// file does not carry it does not destroy. The route stays valid and its
	// per-endpoint policies stay posed; only the document that draws them is
	// missing, and depositing the file again puts it back.
	MissingFiles []MissingFile `json:"missingFiles"`
	// Prune says whether objects absent from the file were (or would be)
	// removed. Only sections the file actually carries are ever pruned.
	Prune bool `json:"prune"`
	// NotApplied names the Enterprise parts the community image took out of
	// the document before applying it (edition.go).
	NotApplied []string `json:"notApplied,omitempty"`
	// Kept names the lines the operator kept out (keep.go): the gateway's
	// current objects stayed in their place.
	Kept []Change `json:"kept,omitempty"`
	// Unbound says what the routes ask of the OIDC clients that the import
	// could not settle: a client kept because a route still uses it, or a
	// route naming a client nobody declares (oidcBindings). Said, not refused.
	Unbound []string `json:"unbound,omitempty"`
}

// Touches reports whether the plan changes anything at all.
func (p *Plan) Touches() bool {
	for _, c := range p.Changes {
		if c.Action != ActionSame {
			return true
		}
	}
	return false
}

// MissingFile names a media the document points at without carrying it.
type MissingFile struct {
	// Kind is what the file is: "openapi" for a deposited spec, "files" for a
	// files route (ROUTE-22) that arrived without any of its files.
	Kind  string `json:"kind"`
	Route string `json:"route"`
	Name  string `json:"name"`
}

// Preview reports what importing doc would do, changing nothing.
func Preview(ctx context.Context, st *store.Store, doc *Document, prune bool) (*Plan, error) {
	return run(ctx, st, doc, prune, false, false)
}

// Switch applies doc as the WHOLE configuration - what activating a saved one
// does (CFG-02) - and PreviewSwitch says what that would change.
//
// The difference with Apply is one sentence and it is the whole feature: an
// imported FILE may legitimately be a fragment, so what it does not mention is
// left alone; an activated CONFIGURATION is a promise about the resulting
// gateway, so what it does not mention goes.
//
// The mechanism is the section headers. Apply skips a section the document
// does not carry at all (nil), which is exactly right for a fragment and
// exactly wrong here: a configuration captured from a gateway with no routes
// would leave the previous configuration's routes running, and the two
// configurations an operator switches between would quietly merge. Completing
// the document says "yes, this covers routes, and it has none of them".
//
// Organisations stay out of it, here as in Apply: they hold accounts,
// memberships and audit that no document knows about (CFG-01).
func Switch(ctx context.Context, st *store.Store, doc *Document) (*Plan, error) {
	return run(ctx, st, complete(doc), true, true, true)
}

// PreviewSwitch reports what Switch would do, changing nothing.
func PreviewSwitch(ctx context.Context, st *store.Store, doc *Document) (*Plan, error) {
	return run(ctx, st, complete(doc), true, false, true)
}

// complete materialises the sections a full configuration covers, so an
// EMPTY one is read as "none" rather than "not my business". A copy, never the
// caller's document: the same *Document is handed to the preview and then to
// the switch, and a preview that mutated it would be answering about something
// else by the time it is applied.
func complete(doc *Document) *Document {
	out := *doc
	if out.Routes == nil {
		out.Routes = []store.Route{}
	}
	if out.Roles == nil {
		out.Roles = []store.Role{}
	}
	if out.Groups == nil {
		out.Groups = []store.Group{}
	}
	if out.AuthProviders == nil {
		out.AuthProviders = []store.AuthProvider{}
	}
	if out.OIDCClients == nil {
		out.OIDCClients = []OIDCClient{}
	}
	// Themes are NOT completed, and a switch does not prune them (see run):
	// an export carries the ACTIVE theme alone - the others are colour trials
	// kept on the side - so a document can never be read as the full list of
	// themes an installation has. Reading it that way would make switching
	// between two customers' configurations delete the palettes somebody spent
	// an afternoon on.
	return &out
}

// Apply imports doc and returns what it did.
//
// Two rules hold the whole thing together:
//
//   - MERGE, not replace. A document may legitimately be partial (three routes
//     lifted from a preprod), so what is absent is left alone. Removing what
//     the file does not mention is opt-in (prune), and even then only for the
//     sections the file actually carries - importing a routes-only file must
//     never wipe the role catalogue.
//   - An EMPTY secret field keeps what is stored. An export never carries a
//     literal, so re-importing one's own export would otherwise erase every
//     credential on the way back in - the most expensive way imaginable to
//     learn how the format works.
func Apply(ctx context.Context, st *store.Store, doc *Document, prune bool) (*Plan, error) {
	return run(ctx, st, doc, prune, true, false)
}

// run walks the document once, deciding for every object, and writes only when
// commit is set. One traversal for both so the preview cannot drift from the
// import it describes. `whole` marks a SWITCH - the document is the whole
// configuration rather than a fragment (see Switch).
func run(ctx context.Context, st *store.Store, doc *Document, prune, commit, whole bool) (*Plan, error) {
	if doc.Empty() {
		return nil, fmt.Errorf("config: this file configures nothing " +
			"(no routes, roles, authorities, OIDC clients, mail relay, themes or settings)")
	}
	if err := check(doc); err != nil {
		return nil, err
	}
	if err := routesCompile(ctx, st, doc); err != nil {
		return nil, err
	}
	if err := tenantsCovered(ctx, st, doc); err != nil {
		return nil, err
	}
	plan := &Plan{Prune: prune, NotApplied: notOnCommunity(doc)}
	keepClients, oidcNotes, err := oidcBindings(ctx, st, doc, prune)
	if err != nil {
		return nil, err
	}
	plan.Unbound = oidcNotes

	// The vault first: the objects about to be written reference it, and a
	// route saved before its ${name} exists reloads with an unresolved reference.
	if commit {
		missing, err := missingRefs(ctx, st, doc)
		if err != nil {
			return nil, err
		}
		for _, m := range missing {
			// Empty, so the hole is visible on the vault screen and carries a
			// name the admin can search for. Never overwrites: this only runs
			// for names the vault does not have.
			if _, err := st.ReserveVaultEntry(ctx, vault.Entry{
				Name: m.Name, Kind: m.Kind, Scope: m.Scope,
				Description: "expected by an imported configuration",
			}); err != nil {
				return nil, fmt.Errorf("config: reserve vault entry %s: %w", m.Name, err)
			}
		}
		plan.Missing = missing
	}

	// The OIDC clients before the routes that sign people into them.
	if err := importOIDCClients(ctx, st, doc, plan, prune, commit, keepClients); err != nil {
		return nil, err
	}
	if err := importRoutes(ctx, st, doc, plan, prune, commit); err != nil {
		return nil, err
	}
	if err := importRoles(ctx, st, doc, plan, prune, commit); err != nil {
		return nil, err
	}
	// Organisations before the groups that name them.
	if err := importTenants(ctx, st, doc, plan, commit); err != nil {
		return nil, err
	}
	if err := importGroups(ctx, st, doc, plan, prune, commit); err != nil {
		return nil, err
	}
	if err := importProviders(ctx, st, doc, plan, prune, commit); err != nil {
		return nil, err
	}
	// Themes are never pruned by a SWITCH, whatever else it removes - see
	// complete(): the export carries the active one alone, so the section is a
	// statement about which theme to wear, never about which ones exist.
	if err := importThemes(ctx, st, doc, plan, prune && !whole, commit); err != nil {
		return nil, err
	}
	if err := importRelay(ctx, st, doc, plan, commit); err != nil {
		return nil, err
	}
	if err := importSettings(ctx, st, doc, plan, commit); err != nil {
		return nil, err
	}

	if !commit {
		missing, err := missingRefs(ctx, st, doc)
		if err != nil {
			return nil, err
		}
		plan.Missing = missing
	}
	// Lists, never null, whatever filled them: the console reads them as
	// lists, and a null there emptied the whole activation dialog.
	if plan.Changes == nil {
		plan.Changes = []Change{}
	}
	if plan.Missing == nil {
		plan.Missing = []MissingRef{}
	}
	if plan.MissingFiles == nil {
		plan.MissingFiles = []MissingFile{}
	}
	return plan, nil
}

// check refuses a document that cannot possibly apply, BEFORE anything is
// written. It is deliberately shallow - a route's predicates are compiled by
// the engine on reload, and duplicating that here would be a second truth to
// keep in step. What it catches is what a hand-written file gets wrong: an
// object with no id, a route with nothing to match on, an authority of a kind
// this Meerkat cannot drive.
func check(doc *Document) error {
	for _, r := range doc.Routes {
		switch {
		case strings.TrimSpace(r.ID) == "":
			return fmt.Errorf("config: a route has no id (%q)", r.Name)
		case strings.TrimSpace(r.Name) == "":
			return fmt.Errorf("config: route %q has no name", r.ID)
		case len(r.Predicates) == 0:
			return fmt.Errorf("config: route %q has no predicate: it would match nothing", r.Name)
		}
	}
	for _, r := range doc.Roles {
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("config: a role has no name, which is the only identity a role has")
		}
	}
	for _, p := range doc.AuthProviders {
		if strings.TrimSpace(p.ID) == "" {
			return fmt.Errorf("config: an authority has no id (%q)", p.Name)
		}
		if !store.ValidProviderKind(p.Kind) {
			return fmt.Errorf("config: authority %q is of kind %q, which this Meerkat cannot drive "+
				"(allowed: %s, %s, %s, %s)", p.Name, p.Kind,
				store.ProviderOIDC, store.ProviderLDAP, store.ProviderSAML, store.ProviderGitHub)
		}
	}
	for _, t := range doc.Themes {
		if strings.TrimSpace(t.ID) == "" {
			return fmt.Errorf("config: a theme has no id (%q)", t.Name)
		}
	}
	seen := map[string]bool{}
	for _, c := range doc.OIDCClients {
		// The store's own rules, on a copy: the id, the audience and the
		// lifetime are refused here, before anything is written, in the words
		// the console uses.
		stored := c.stored()
		if err := store.SanitizeOIDCClient(&stored); err != nil {
			return fmt.Errorf("config: OIDC client %q: %w", c.ID, err)
		}
		if seen[stored.ID] {
			return fmt.Errorf("config: OIDC client %q is listed twice: a client id is unique", stored.ID)
		}
		seen[stored.ID] = true
		switch {
		case c.SecretRef != "" && c.SecretHash != "":
			return fmt.Errorf("config: OIDC client %q carries a secretHash and a secretRef: its secret is "+
				"kept as a hash or read from a Secret, not both - drop one", c.ID)
		case c.SecretRef != "" && !c.Confidential:
			return fmt.Errorf("config: OIDC client %q is public (confidential: false) and carries a "+
				"secretRef: a public client keeps no secret - drop it, or make the client confidential", c.ID)
		case c.SecretRef != "":
			if err := store.CheckOIDCSecretRef(c.SecretRef); err != nil {
				return fmt.Errorf("config: OIDC client %q: %w", c.ID, err)
			}
		case c.SecretHash == "" && c.SecretPrefix != "":
			return fmt.Errorf("config: OIDC client %q carries a secretPrefix without its secretHash: "+
				"give both, or neither to keep the secret the gateway already has", c.ID)
		case c.SecretHash == "":
		case !c.Confidential:
			return fmt.Errorf("config: OIDC client %q is public (confidential: false) and carries a "+
				"secretHash: a public client keeps no secret - drop the hash, or make it confidential", c.ID)
		case !secretHashOK.MatchString(c.SecretHash):
			return fmt.Errorf("config: the secretHash of OIDC client %q is not a sha256: 64 lower-case "+
				"hexadecimal characters, as an export writes it", c.ID)
		}
	}
	return nil
}

// secretHashOK is what an OIDC client's secretHash is: a sha256, hex, the way
// store.HashOIDCSecret writes it - anything else could never match a secret.
var secretHashOK = regexp.MustCompile(`^[0-9a-f]{64}$`)

// oidcBindings reads, before anything is written, what the routes will ask of
// the OIDC clients once the document is applied. Nothing is refused: a route
// naming a client that does not exist imported before clients travelled, and
// a configuration exported then (routes, no oidcClients section) must still
// apply. Two things follow instead:
//
//   - a client some route will still sign people into is never pruned, even
//     by a document that does not list it - activating an older configuration
//     would otherwise take the application's sign-in away with it;
//   - a route left naming a client nobody declares is said in the plan, which
//     is where an operator reads what an import did.
//
// Not asked on the community image: the clients are taken out of the document
// there (notOnCommunity), and the routes keep their mechanism unserved, as a
// route saved there does.
func oidcBindings(ctx context.Context, st *store.Store, doc *Document, prune bool) (map[string]bool, []string, error) {
	if !edition.Enterprise {
		return nil, nil, nil
	}
	existing, err := st.ListOIDCClients(ctx)
	if err != nil {
		return nil, nil, err
	}
	had := map[string]bool{}
	for _, c := range existing {
		had[c.ID] = true
	}
	listed := map[string]bool{}
	for _, c := range doc.OIDCClients {
		listed[strings.TrimSpace(c.ID)] = true
	}
	bound := func(r store.Route) string {
		if r.Identity == nil {
			return ""
		}
		return r.Identity.Client
	}
	// The routes there will be once the document is applied: its own, and the
	// gateway's it does not replace (all of them, unless it prunes routes).
	uses := map[string][]string{}
	carried := map[string]bool{}
	for _, r := range doc.Routes {
		carried[r.ID] = true
		if c := bound(r); c != "" {
			uses[c] = append(uses[c], r.Name)
		}
	}
	if doc.Routes == nil || !prune {
		routes, err := st.ListRoutes(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range routes {
			if c := bound(r); c != "" && !carried[r.ID] {
				uses[c] = append(uses[c], r.Name)
			}
		}
	}
	keep := map[string]bool{}
	var notes []string
	for _, client := range slices.Sorted(maps.Keys(uses)) {
		names := strings.Join(uses[client], ", ")
		switch {
		case listed[client]:
		case had[client]:
			keep[client] = true
			if prune && doc.OIDCClients != nil {
				notes = append(notes, fmt.Sprintf("OIDC client %q kept although the document does not list it: "+
					"%s still signs people into it", client, names))
			}
		default:
			notes = append(notes, fmt.Sprintf("%s signs people into the OIDC client %q, which neither the "+
				"document nor this gateway declares: declare it under OIDC / JWT", names, client))
		}
	}
	return keep, notes, nil
}

// tenantsCovered refuses a document that brings a tenant past the license,
// before anything is written: writes follow one another without a transaction,
// and a preview must say it too. Compose can leave the tenant out.
func tenantsCovered(ctx context.Context, st *store.Store, doc *Document) error {
	if len(doc.Tenants) == 0 {
		return nil
	}
	existing, err := st.ListTenants(ctx)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, t := range existing {
		known[t.ID] = true
	}
	held := len(existing)
	for _, t := range doc.Tenants {
		if known[t.ID] {
			continue
		}
		if err := license.TenantRefusal(held); err != nil {
			return fmt.Errorf("config: tenant %q: %w", t.Name, err)
		}
		held++
	}
	return nil
}

// importTenants writes the organisations a document carries.
//
// Never pruned, whatever the flag says: an organisation holds accounts,
// memberships and audit that a file knows nothing about, so removing one
// because a configuration does not mention it would delete far more than the
// configuration ever described.
//
// The owner is remapped when the file names an account this install does not
// have (OwnerID is always set, and it is a foreign key): the importer's own
// account takes it over, which is who is answering for the import anyway.
func importTenants(ctx context.Context, st *store.Store, doc *Document, plan *Plan, commit bool) error {
	if doc.Tenants == nil {
		return nil
	}
	existing, err := st.ListTenants(ctx)
	if err != nil {
		return err
	}
	known := map[string]store.Tenant{}
	for _, t := range existing {
		known[t.ID] = t
	}
	for _, t := range doc.Tenants {
		before, had := known[t.ID]
		if had {
			// Kept: the owner belongs to this install's own accounts, not to
			// the file's.
			t.OwnerID, t.CreatedBy = before.OwnerID, before.CreatedBy
		} else if !ownerKnown(ctx, st, t.OwnerID) {
			// The file names an account this install does not have. Rather than
			// refusing the whole import - or inventing a member - the
			// organisation lands ownerless-in-name-only: the first account
			// takes it, and the Danger zone can hand it over properly.
			if fallback := firstAccount(ctx, st); fallback != "" {
				t.OwnerID, t.CreatedBy = fallback, fallback
			}
		}
		// The fields a tenant defined for itself become header names on the
		// way out: a file is held to what the screen accepts.
		defs, memberDefs, err := store.SanitizeTenantOwnFields(t.OwnFields, t.MemberFields)
		if err != nil {
			return fmt.Errorf("config: tenant %q: %w", t.Name, err)
		}
		if t.OwnValues, err = store.ValidateUserValues(defs, t.OwnValues); err != nil {
			return fmt.Errorf("config: tenant %q: %w", t.Name, err)
		}
		if len(defs) == 0 {
			defs = nil
		}
		if len(memberDefs) == 0 {
			memberDefs = nil
		}
		t.OwnFields, t.MemberFields = defs, memberDefs
		action := decide(had, exportedTenant(before), exportedTenant(t))
		plan.Changes = append(plan.Changes, Change{
			Kind: "tenant", ID: t.ID, Label: t.Name, Action: action,
		})
		if commit && action != ActionSame {
			if err := st.SaveTenant(ctx, t); err != nil {
				return fmt.Errorf("config: tenant %q: %w", t.Name, err)
			}
		}
	}
	return nil
}

// importGroups writes the groups, per organisation. Pruning is scoped to the
// organisations the FILE carries: a document describing one organisation must
// not empty another's groups.
// ownerKnown reports whether this install has the account a tenant names.
func ownerKnown(ctx context.Context, st *store.Store, id string) bool {
	if id == "" {
		return false
	}
	users, err := st.ListUsers(ctx)
	if err != nil {
		return false
	}
	for _, u := range users {
		if u.ID == id {
			return true
		}
	}
	return false
}

// firstAccount is the fallback owner: on a fresh install seeded from a file,
// that is the admin account created moments earlier.
func firstAccount(ctx context.Context, st *store.Store) string {
	users, err := st.ListUsers(ctx)
	if err != nil || len(users) == 0 {
		return ""
	}
	return users[0].ID
}

func importGroups(ctx context.Context, st *store.Store, doc *Document, plan *Plan, prune, commit bool) error {
	if doc.Groups == nil {
		return nil
	}
	byTenant := map[string][]store.Group{}
	for _, g := range doc.Groups {
		byTenant[g.TenantID] = append(byTenant[g.TenantID], g)
	}
	for tenantID, groups := range byTenant {
		existing, err := st.ListGroups(ctx, tenantID)
		if err != nil {
			return err
		}
		known := map[string]store.Group{}
		for _, g := range existing {
			known[g.ID] = g
		}
		seen := map[string]bool{}
		for _, g := range groups {
			seen[g.ID] = true
			before, had := known[g.ID]
			// As the store keeps it, on both sides: a group written without
			// hours is saved as inheriting them (see exportedGroup).
			action := decide(had, exportedGroup(before), exportedGroup(g))
			plan.Changes = append(plan.Changes, Change{
				Kind: "group", ID: g.ID, Label: g.Name, Action: action,
			})
			if commit && action != ActionSame {
				if err := st.SaveGroup(ctx, g); err != nil {
					return fmt.Errorf("config: group %q: %w", g.Name, err)
				}
			}
		}
		if !prune {
			continue
		}
		for _, g := range existing {
			if seen[g.ID] {
				continue
			}
			plan.Changes = append(plan.Changes, Change{
				Kind: "group", ID: g.ID, Label: g.Name, Action: ActionRemove,
			})
			if commit {
				if _, err := st.DeleteGroup(ctx, g.ID); err != nil {
					return fmt.Errorf("config: group %q: %w", g.Name, err)
				}
			}
		}
	}
	return nil
}

// routesCompile refuses a document carrying a route the engine would not
// run, with the engine's own words, before anything is written - the check the
// console's save makes (gateway.Validate on the route with its references
// expanded). Without it a bad route was written, and the import only failed
// at the reload that followed, the document half applied.
//
// Only the routes the import ADDS or CHANGES: one a rule written since was
// saved under, and that the document carries unchanged, is this gateway's
// already, and refusing a re-import of one's own export over it would be a
// surprise nobody could act on from the file. A route whose references the
// vault cannot resolve yet is left to the reload too: the import reserves
// those entries, empty, for somebody to fill.
func routesCompile(ctx context.Context, st *store.Store, doc *Document) error {
	if len(doc.Routes) == 0 {
		return nil
	}
	existing, err := st.ListRoutes(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]store.Route, len(existing))
	for _, r := range existing {
		known[r.ID] = r
	}
	values, err := st.VaultValues(ctx, vault.ScopeInfra)
	if err != nil {
		values = nil // every route with a reference is then left to the reload
	}
	for _, r := range doc.Routes {
		before, had := known[r.ID]
		if decide(had, exportedRoute(before), exportedRoute(r)) == ActionSame {
			continue
		}
		expanded, missing, err := gateway.ExpandRoute(r, values)
		if err != nil {
			return fmt.Errorf("config: route %q: %w", r.Name, err)
		}
		if len(missing) > 0 {
			continue
		}
		if err := gateway.Validate(expanded); err != nil {
			return fmt.Errorf("config: route %q: %w", r.Name, err)
		}
	}
	return nil
}

func importRoutes(ctx context.Context, st *store.Store, doc *Document, plan *Plan, prune, commit bool) error {
	if doc.Routes == nil {
		return nil
	}
	existing, err := st.ListRoutes(ctx)
	if err != nil {
		return err
	}
	known := map[string]store.Route{}
	for _, r := range existing {
		known[r.ID] = r
	}
	// The specs already deposited here, read once: a route's file is not part
	// of the route, so a document may change one without changing the other.
	stored, err := st.RouteSpecContents(ctx)
	if err != nil {
		return err
	}
	storedFiles, err := st.RouteFileContents(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range doc.Routes {
		seen[r.ID] = true
		before, had := known[r.ID]
		// Both sides as an export writes them: the stored row carries what
		// the console's form materialised, the document only what the
		// export kept (see exportedRoute).
		action := decide(had, exportedRoute(before), exportedRoute(r))
		plan.Changes = append(plan.Changes, Change{
			Kind: "route", ID: r.ID, Label: r.Name, Action: action,
		})
		if commit && action != ActionSame {
			if err := st.SaveRoute(ctx, r); err != nil {
				return fmt.Errorf("config: route %q: %w", r.Name, err)
			}
		}
		if err := importRouteFiles(ctx, st, plan, r, doc.Files[r.ID], storedFiles[r.ID], commit); err != nil {
			return err
		}
		decl := r.Spec()
		if decl.Type != store.SpecFile {
			continue
		}
		content, carried := doc.Specs[r.ID]
		if !carried || len(content) == 0 {
			plan.MissingFiles = append(plan.MissingFiles,
				MissingFile{Kind: store.SpecKindOpenAPI, Route: r.Name, Name: decl.Filename})
			continue
		}
		specAction := ActionAdd
		if was, ok := stored[r.ID]; ok {
			specAction = ActionUpdate
			if bytes.Equal(was, content) {
				specAction = ActionSame
			}
		}
		plan.Changes = append(plan.Changes, Change{
			Kind: "route.spec", ID: r.ID, Label: r.Name + "/" + decl.Filename, Action: specAction,
		})
		if commit && specAction != ActionSame {
			if err := st.SetRouteSpec(ctx, r.ID, content); err != nil {
				return fmt.Errorf("config: route %q: %w", r.Name, err)
			}
		}
	}
	if !prune {
		return nil
	}
	for _, r := range existing {
		if seen[r.ID] {
			continue
		}
		plan.Changes = append(plan.Changes, Change{
			Kind: "route", ID: r.ID, Label: r.Name, Action: ActionRemove,
		})
		if commit {
			if _, err := st.DeleteRoute(ctx, r.ID); err != nil {
				return fmt.Errorf("config: remove route %q: %w", r.Name, err)
			}
		}
	}
	return nil
}

func importRoles(ctx context.Context, st *store.Store, doc *Document, plan *Plan, prune, commit bool) error {
	if doc.Roles == nil {
		return nil
	}
	existing, err := st.ListRoles(ctx)
	if err != nil {
		return err
	}
	known := map[string]store.Role{}
	for _, r := range existing {
		known[r.Name] = r
	}
	seen := map[string]bool{}
	// Parents before children: SaveRole refuses a parent it cannot find, and a
	// file listing them the other way round is perfectly reasonable.
	for _, r := range byDepth(doc.Roles) {
		seen[r.Name] = true
		before, had := known[r.Name]
		action := decide(had, before, r)
		plan.Changes = append(plan.Changes, Change{
			Kind: "role", ID: r.Name, Label: r.Name, Action: action,
		})
		if commit && action != ActionSame {
			if err := st.SaveRole(ctx, r); err != nil {
				return fmt.Errorf("config: role %q: %w", r.Name, err)
			}
		}
	}
	if !prune {
		return nil
	}
	// Children before parents on the way out, for the same reason.
	removable := byDepth(existing)
	for i := len(removable) - 1; i >= 0; i-- {
		r := removable[i]
		if seen[r.Name] || r.System {
			continue // a system role is not the file's to remove
		}
		plan.Changes = append(plan.Changes, Change{
			Kind: "role", ID: r.Name, Label: r.Name, Action: ActionRemove,
		})
		if commit {
			if _, err := st.DeleteRole(ctx, r.Name); err != nil {
				return fmt.Errorf("config: remove role %q: %w", r.Name, err)
			}
		}
	}
	return nil
}

func importProviders(ctx context.Context, st *store.Store, doc *Document, plan *Plan, prune, commit bool) error {
	if doc.AuthProviders == nil {
		return nil
	}
	existing, err := st.ListAuthProviders(ctx)
	if err != nil {
		return err
	}
	known := map[string]store.AuthProvider{}
	for _, p := range existing {
		known[p.ID] = p
	}
	seen := map[string]bool{}
	for _, p := range doc.AuthProviders {
		seen[p.ID] = true
		before, had := known[p.ID]
		// A secret the file does not carry is the secret already in place: an
		// export drops literals, so importing one back must not blank them.
		if had {
			// Both sides, or an authority with NO configuration at all (the
			// local accounts) would compare {} against nil and report an
			// update on every re-import of an unchanged file.
			if p.Config == nil {
				p.Config = map[string]any{}
			}
			if before.Config == nil {
				before.Config = map[string]any{}
			}
			for _, field := range idp.SecretFields(p.Kind) {
				if value, _ := p.Config[field].(string); value == "" {
					if kept, ok := before.Config[field]; ok {
						p.Config[field] = kept
					}
				}
			}
		}
		action := decide(had, before, p)
		plan.Changes = append(plan.Changes, Change{
			Kind: "authProvider", ID: p.ID, Label: p.Name, Action: action,
		})
		if commit && action != ActionSame {
			if err := st.SaveAuthProvider(ctx, p); err != nil {
				return fmt.Errorf("config: authority %q: %w", p.Name, err)
			}
		}
	}
	if !prune {
		return nil
	}
	for _, p := range existing {
		if seen[p.ID] {
			continue
		}
		plan.Changes = append(plan.Changes, Change{
			Kind: "authProvider", ID: p.ID, Label: p.Name, Action: ActionRemove,
		})
		if commit {
			if _, err := st.DeleteAuthProvider(ctx, p.ID); err != nil {
				return fmt.Errorf("config: remove authority %q: %w", p.Name, err)
			}
		}
	}
	return nil
}

// importOIDCClients writes the OIDC clients a document carries.
//
// The secret follows the rule every secret of an import follows, adapted to a
// secret that travels as its hash: a client carrying a secretHash gets exactly
// that secret, so the application keeps working with nothing to change; a
// confidential client carrying none keeps the secret it already has, or is
// created without one - the console says so on its line, and drawing one is
// the act of a person who will hand it to the application.
func importOIDCClients(ctx context.Context, st *store.Store, doc *Document, plan *Plan, prune, commit bool, keep map[string]bool) error {
	if doc.OIDCClients == nil {
		return nil
	}
	existing, err := st.ListOIDCClients(ctx)
	if err != nil {
		return err
	}
	known := map[string]store.OIDCClient{}
	for _, c := range existing {
		known[c.ID] = c
	}
	// What goes, first: an upstream has one client, so a client the document
	// renames (another id on the same upstream) can only be written once the
	// one it replaces is gone.
	carried := map[string]bool{}
	for _, in := range doc.OIDCClients {
		carried[strings.TrimSpace(in.ID)] = true
	}
	if prune {
		for _, c := range existing {
			// A client a route will still use stays (oidcBindings says so).
			if carried[c.ID] || keep[c.ID] {
				continue
			}
			plan.Changes = append(plan.Changes, Change{
				Kind: "oidcClient", ID: c.ID, Label: c.ID, Action: ActionRemove,
			})
			if commit {
				if err := st.DeleteOIDCClient(ctx, c.ID); err != nil {
					return fmt.Errorf("config: remove OIDC client %q: %w", c.ID, err)
				}
			}
		}
	}
	for _, in := range doc.OIDCClients {
		next := in.stored()
		if err := store.SanitizeOIDCClient(&next); err != nil {
			return fmt.Errorf("config: OIDC client %q: %w", in.ID, err)
		}
		before, had := known[next.ID]
		// A document written before a client carried its upstream: the one
		// it took from its route stays.
		if had && next.Upstream == "" {
			next.Upstream = before.Upstream
		}
		if next.Confidential && next.SecretHash == "" && next.SecretRef == "" {
			next.SecretPrefix = ""
			if had && before.Confidential {
				next.SecretHash, next.SecretPrefix, next.SecretRef = before.SecretHash, before.SecretPrefix, before.SecretRef
			}
		}
		action := decide(had, oidcClientOf(before), oidcClientOf(next))
		plan.Changes = append(plan.Changes, Change{
			Kind: "oidcClient", ID: next.ID, Label: next.ID, Action: action,
		})
		if !commit || action == ActionSame {
			continue
		}
		if !had {
			if _, err := st.CreateOIDCClient(ctx, next); err != nil {
				return fmt.Errorf("config: OIDC client %q: %w", next.ID, err)
			}
			continue
		}
		// An update leaves the secret alone (UpdateOIDCClient), so one the
		// document brings is set apart - which is also what makes the old one
		// stop working.
		if _, err := st.UpdateOIDCClient(ctx, next); err != nil {
			return fmt.Errorf("config: OIDC client %q: %w", next.ID, err)
		}
		switch {
		case next.Confidential && next.SecretRef != "" && next.SecretRef != before.SecretRef:
			if err := st.SetOIDCClientSecretRef(ctx, next.ID, next.SecretRef); err != nil {
				return fmt.Errorf("config: OIDC client %q: %w", next.ID, err)
			}
		case next.Confidential && next.SecretHash != "" &&
			(next.SecretHash != before.SecretHash || next.SecretPrefix != before.SecretPrefix || before.SecretRef != ""):
			if err := st.SetOIDCClientSecret(ctx, next.ID, next.SecretHash, next.SecretPrefix); err != nil {
				return fmt.Errorf("config: OIDC client %q: %w", next.ID, err)
			}
		}
	}
	return nil
}

func importThemes(ctx context.Context, st *store.Store, doc *Document, plan *Plan, prune, commit bool) error {
	if doc.Themes == nil {
		return nil
	}
	existing, err := st.ListThemes(ctx)
	if err != nil {
		return err
	}
	known := map[string]store.Theme{}
	for _, t := range existing {
		known[t.ID] = t
	}
	seen := map[string]bool{}
	for _, t := range doc.Themes {
		seen[t.ID] = true
		before, had := known[t.ID]
		// Source colours are the theme: its palettes are generated here, now,
		// so the comparison below sees what the save would store. A file
		// written before them carries tokens, and is read as the colours that
		// make them, exactly as the save would.
		//
		// Neither colours nor palettes means "the built-in one under this id",
		// which is how an untouched preset travelled before themes were
		// generated. Fill it from what this gateway ships, or from what it
		// already stores.
		switch {
		case t.Generated() || len(t.Dark) > 0 || len(t.Light) > 0:
			if err := t.Normalize(); err != nil {
				return fmt.Errorf("config: theme %q: %w", t.Name, err)
			}
		default:
			src, ok := before, had
			if !ok {
				src, ok = presetByID(t.ID)
			}
			if !ok {
				return fmt.Errorf("config: theme %q carries no colours and %q is not a "+
					"built-in palette of this Meerkat: export it again from a gateway that "+
					"has its colours", t.Name, t.ID)
			}
			t.Colors, t.Contrast, t.ColorMatch = src.Colors, src.Contrast, src.ColorMatch
			t.Dark, t.Light = src.Dark, src.Light
		}
		action := decide(had, before, t)
		plan.Changes = append(plan.Changes, Change{
			Kind: "theme", ID: t.ID, Label: t.Name, Action: action,
		})
		if commit && action != ActionSame {
			if err := st.SaveTheme(ctx, t); err != nil {
				return fmt.Errorf("config: theme %q: %w", t.Name, err)
			}
		}
		// A document carries the ACTIVE theme, so importing one means wearing
		// it: saving alone would leave the old one on the pages.
		if commit && t.Active {
			if err := st.ActivateTheme(ctx, t.ID); err != nil {
				return fmt.Errorf("config: activate theme %q: %w", t.Name, err)
			}
		}
	}
	if !prune {
		return nil
	}
	for _, t := range existing {
		if seen[t.ID] || t.Active {
			continue // never remove the theme the pages are wearing
		}
		plan.Changes = append(plan.Changes, Change{
			Kind: "theme", ID: t.ID, Label: t.Name, Action: ActionRemove,
		})
		if commit {
			if _, err := st.DeleteTheme(ctx, t.ID); err != nil {
				return fmt.Errorf("config: remove theme %q: %w", t.Name, err)
			}
		}
	}
	return nil
}

func importRelay(ctx context.Context, st *store.Store, doc *Document, plan *Plan, commit bool) error {
	if doc.MailRelay == nil {
		return nil
	}
	before := st.RawSMTP(ctx)
	next := *doc.MailRelay
	// Same rule as the authorities: an empty credential keeps the stored one.
	if next.Password == "" {
		next.Password = before.Password
	}
	if next.OAuth2.ClientSecret == "" {
		next.OAuth2.ClientSecret = before.OAuth2.ClientSecret
	}
	next = next.OnlyItsModesCredentials()
	action := decide(before.Host != "", before, next)
	plan.Changes = append(plan.Changes, Change{
		Kind: "mailRelay", Label: next.Host, Action: action,
	})
	if commit && action != ActionSame {
		if err := st.SetSetting(ctx, store.SettingSMTP, next); err != nil {
			return fmt.Errorf("config: mail relay: %w", err)
		}
	}
	return nil
}

// retiredSettings are settings a configuration used to carry and no longer
// does: a document saved before their removal still imports, and they are
// passed over rather than refused. dev_mode was the installation-wide developer
// switch, gone since the dev capability alone decides (DEV-01).
var retiredSettings = map[string]bool{"dev_mode": true}

func importSettings(ctx context.Context, st *store.Store, doc *Document, plan *Plan, commit bool) error {
	keys := make([]string, 0, len(doc.Settings))
	for key := range doc.Settings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	allowed := map[string]bool{}
	for _, key := range ExportedSettings {
		allowed[key] = true
	}
	for _, key := range keys {
		if retiredSettings[key] {
			continue
		}
		if !allowed[key] {
			return fmt.Errorf("config: %q is not a setting a configuration carries (allowed: %s)",
				key, strings.Join(ExportedSettings, ", "))
		}
		value := doc.Settings[key]
		var before json.RawMessage
		had := st.GetSetting(ctx, key, &before) == nil
		// The branding's PICTURES are not defined by a document that does not
		// carry them. A package puts them back on the way in; a plain YAML -
		// one unzipped by hand, or one edited in the console, where images are
		// deliberately not shown - carries none, and taking that for "remove
		// the logo" would erase an integrator's identity with no way back and
		// nothing on screen that ever mentioned it.
		//
		// Same rule as an empty secret field, for the same reason: what a file
		// does not carry, it does not destroy.
		if key == store.SettingBranding && had {
			merged, err := mergeBrandingImages(value, before)
			if err != nil {
				return err
			}
			value = merged
		}
		action := ActionAdd
		switch {
		case had && sameJSON(before, value):
			action = ActionSame
		case had:
			action = ActionUpdate
		}
		change := Change{Kind: "setting", ID: key, Label: key, Action: action}
		if action == ActionUpdate {
			change.Fields = changedFields(before, value)
		}
		plan.Changes = append(plan.Changes, change)
		if commit && action != ActionSame {
			// Decoded first: SetSetting re-encodes, and passing the raw bytes
			// through would store a quoted string instead of the value.
			var decoded any
			if err := json.Unmarshal(value, &decoded); err != nil {
				return fmt.Errorf("config: setting %q: %w", key, err)
			}
			if err := st.SetSetting(ctx, key, decoded); err != nil {
				return fmt.Errorf("config: setting %q: %w", key, err)
			}
		}
	}
	return nil
}

// mergeBrandingImages fills the incoming branding's empty picture fields from
// the stored one. Both sides stay opaque JSON: this package knows which FIELDS
// are pictures (imageFields) and nothing else about branding.
func mergeBrandingImages(incoming, stored json.RawMessage) (json.RawMessage, error) {
	var in, was map[string]any
	if err := json.Unmarshal(incoming, &in); err != nil {
		return nil, fmt.Errorf("config: branding: %w", err)
	}
	if err := json.Unmarshal(stored, &was); err != nil {
		// A stored value this package cannot read is not a reason to refuse an
		// import: it simply has no picture to carry over.
		return incoming, nil //nolint:nilerr // see above
	}
	out, err := json.Marshal(keepImages(in, was))
	if err != nil {
		return nil, fmt.Errorf("config: branding: %w", err)
	}
	return out, nil
}

// missingRefs lists the ${name} references the document expects and the vault does not
// hold. Configuration resolves in the INFRA scope - routes, authorities and the
// relay transport all read it - so that is where a missing entry belongs.
func missingRefs(ctx context.Context, st *store.Store, doc *Document) ([]MissingRef, error) {
	names, err := Refs(doc)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, nil
	}
	secrets := SecretRefs(doc)
	where, err := usage(doc)
	if err != nil {
		return nil, err
	}
	var out []MissingRef
	for _, name := range names {
		if _, err := st.GetVaultEntry(ctx, vault.ScopeInfra, name); err == nil {
			continue
		}
		kind := vault.KindValue
		if secrets[name] {
			kind = vault.KindSecret
		}
		out = append(out, MissingRef{
			Name: name, Kind: kind, Scope: vault.ScopeInfra, Used: where[name],
		})
	}
	return out, nil
}

// usage maps a reference to the objects that mention it, so the preview can say
// "${ldap-bind}, used by the Paris LDAP authority" rather than just a name.
func usage(doc *Document) (map[string][]string, error) {
	out := map[string][]string{}
	add := func(label string, values ...string) {
		for _, v := range values {
			for _, name := range vault.Refs(v) {
				if !contains(out[name], label) {
					out[name] = append(out[name], label)
				}
			}
		}
	}
	for _, r := range doc.Routes {
		raw, err := json.Marshal(r)
		if err != nil {
			return nil, fmt.Errorf("config: read route %q: %w", r.Name, err)
		}
		add(r.Name, string(raw))
	}
	for _, p := range doc.AuthProviders {
		raw, err := json.Marshal(p)
		if err != nil {
			return nil, fmt.Errorf("config: read authority %q: %w", p.Name, err)
		}
		add(p.Name, string(raw))
	}
	if r := doc.MailRelay; r != nil {
		raw, err := json.Marshal(r)
		if err != nil {
			return nil, fmt.Errorf("config: read mail relay: %w", err)
		}
		add("mail relay", string(raw))
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// decide compares an object with the one already stored. The comparison is on
// the JSON form, timestamps stripped: two objects that differ only by when they
// were saved are the same configuration.
func decide(had bool, before, after any) string {
	if !had {
		return ActionAdd
	}
	a, errA := canonical(before)
	b, errB := canonical(after)
	if errA != nil || errB != nil || a != b {
		return ActionUpdate
	}
	return ActionSame
}

// canonical renders an object the way the COMPARISON should see it: without
// the stamps, and without the difference between "absent" and "empty".
//
// That second half is not cosmetic. The export drops blank values, so a route
// stored with `filters: []` comes back from its own document with no filters
// key at all - and comparing the two raw made every such route report as
// "update" on re-import. On the screen that lists what a switch would change,
// that is worse than noise: it turns "activating this changes nothing" into a
// page of updates, and the changes that matter stop standing out.
func canonical(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return "", err
	}
	out, err := json.Marshal(drop(strip(tree, stampedKeys)))
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func sameJSON(a, b json.RawMessage) bool {
	ca, errA := canonical(a)
	cb, errB := canonical(b)
	return errA == nil && errB == nil && ca == cb
}

// presetByID finds a built-in palette by id.
func presetByID(id string) (store.Theme, bool) {
	for _, p := range store.PresetThemes() {
		if p.ID == id {
			return p, true
		}
	}
	return store.Theme{}, false
}

// importRouteFiles applies the files a document carries for a route: each one
// added or replaced, unless it is byte for byte the one already here. A files
// route that arrives with none, and has none here, is said - it would answer
// 404 to everything - and nothing is destroyed: a file a document does not
// carry is a file it does not remove.
func importRouteFiles(ctx context.Context, st *store.Store, plan *Plan, r store.Route,
	carried, stored []store.RouteFile, commit bool) error {
	if len(carried) == 0 {
		if _, files, _ := routing.FilesOf(r.Filters); files && len(stored) == 0 {
			plan.MissingFiles = append(plan.MissingFiles, MissingFile{Kind: "files", Route: r.Name, Name: "*"})
		}
		return nil
	}
	have := map[string]string{}
	for _, f := range stored {
		have[f.Name] = f.SHA
	}
	for _, f := range carried {
		sum := sha256.Sum256(f.Data)
		action := ActionAdd
		if was, ok := have[f.Name]; ok {
			action = ActionUpdate
			if was == hex.EncodeToString(sum[:]) {
				action = ActionSame
			}
		}
		plan.Changes = append(plan.Changes, Change{Kind: "route.file", ID: r.ID, Label: r.Name + "/" + f.Name, Action: action})
		if commit && action != ActionSame {
			if _, err := st.SetRouteFile(ctx, r.ID, f.Name, f.Data); err != nil {
				return fmt.Errorf("config: route %q: %w", r.Name, err)
			}
		}
	}
	return nil
}

// byDepth orders roles parents-first. A role whose parent is not in the list is
// treated as top-level: the parent already exists, or the save will say so.
func byDepth(roles []store.Role) []store.Role {
	byName := map[string]store.Role{}
	for _, r := range roles {
		byName[r.Name] = r
	}
	depth := func(r store.Role) int {
		d, seen := 0, map[string]bool{r.Name: true}
		for r.Parent != "" && !seen[r.Parent] {
			seen[r.Parent] = true
			parent, ok := byName[r.Parent]
			if !ok {
				break
			}
			d++
			r = parent
		}
		return d
	}
	out := make([]store.Role, len(roles))
	copy(out, roles)
	sort.SliceStable(out, func(i, j int) bool { return depth(out[i]) < depth(out[j]) })
	return out
}

// changedFields lists the top-level fields that differ between two encodings
// of one setting, sorted. A setting that is not an object has none to name.
func changedFields(before, after json.RawMessage) []string {
	var a, b map[string]json.RawMessage
	if json.Unmarshal(before, &a) != nil || json.Unmarshal(after, &b) != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for k, v := range b {
		seen[k] = true
		if old, ok := a[k]; !ok || !sameJSON(old, v) {
			out = append(out, k)
		}
	}
	for k := range a {
		if !seen[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
