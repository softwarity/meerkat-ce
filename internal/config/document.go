// Package config is the portable shape of a Meerkat configuration (CFG-01).
//
// What travels and what does not IS the design. A Document carries the
// infrastructure: routes, the role catalogue, the authorities people sign in
// through, the applications it is the OpenID provider of, the mail relay, the
// themes, the gateway settings. It carries no
// living object - users, organisations, memberships, sessions, certificates,
// personal tokens, the audit trail - and it never carries the vault.
//
// The rule that makes the whole thing usable: a declared secret field travels
// as its ${name} reference or not at all. An export is therefore PUBLIC by
// construction - it goes into a ticket, a mail to support or a git repository
// without anyone having to wonder what is inside. The day an export may hold a
// secret, nobody dares share one and the feature dies of its own caution. An
// OIDC client's secret is no exception: what travels is its sha256, which
// checks the secret and never gives it back (see OIDCClient).
//
// The counterpart is assumed: a document alone does not start an environment.
// Its references have to exist in the vault, which is a separate file with a
// separate life (VAULT-03) - one that is never versioned.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	yaml "go.yaml.in/yaml/v4"

	"github.com/softwarity/meerkat/internal/mail"
	"github.com/softwarity/meerkat/internal/store"
)

// Version is the document format. It is written on export and checked on
// import: a file from a future Meerkat is refused with its own version named,
// rather than half-read into something that looks like a configuration.
const Version = 1

// Document is one exportable configuration. Every section is optional: a file
// holding nothing but routes is a legitimate document, and that is what makes
// a partial import (three routes from the preprod) the same code path as a
// whole one.
type Document struct {
	Version int `json:"version"`
	// Settings are the gateway-wide settings, kept opaque on purpose: this
	// package has no business knowing what a rate-limit policy looks like, and
	// a new setting must not need a change here to travel.
	Settings map[string]json.RawMessage `json:"settings,omitempty"`
	// Roles is the global role catalogue (RBAC-01).
	Roles []store.Role `json:"roles,omitempty"`
	// Tenants and Groups travel too: an organisation and the groups it holds
	// describe WHO MAY DO WHAT, which is configuration in the same sense a
	// route is. Losing a group of 320 ticked roles on a reset is losing an
	// afternoon, not a data set.
	//
	// ACCOUNTS do not travel, and cannot: they carry credentials, MFA secrets
	// and passkeys, none of which belong in a file that is public by
	// construction. Memberships stay with them - they name accounts.
	Tenants       []store.Tenant       `json:"tenants,omitempty"`
	Groups        []store.Group        `json:"groups,omitempty"`
	Routes        []store.Route        `json:"routes,omitempty"`
	AuthProviders []store.AuthProvider `json:"authProviders,omitempty"`
	MailRelay     *mail.Config         `json:"mailRelay,omitempty"`
	Themes        []store.Theme        `json:"themes,omitempty"`
	// OIDCClients are the applications this gateway is the OpenID provider of
	// (SAUTH-05). They travel because the routes that sign people into them
	// do: a route bound to a client the gateway does not declare sends its
	// application to a provider that refuses it. See OIDCClient for the one
	// thing about them that is not public.
	OIDCClients []OIDCClient `json:"oidcClients,omitempty"`
	// Specs holds the OpenAPI files deposited on routes, by route id. It is
	// NOT part of the document: a spec is a media, like the branding's
	// pictures, and the json tag says so - Marshal encodes through JSON, so a
	// dash here is what keeps megabytes of contract out of a file people read
	// and diff. It is filled by an export and by reading a package, and it is
	// what MarshalBundle writes beside the YAML.
	Specs map[string][]byte `json:"-"`
	// Files holds the files uploaded on routes (ROUTE-22), by route id. Like
	// the specs they ride beside the document, under assets/files/<route id>/,
	// never inline.
	Files map[string][]store.RouteFile `json:"-"`
}

// OIDCClient is an OIDC client as a document carries it.
//
// Its own type rather than store.OIDCClient, and that is the point: the
// store's type never serialises the hash of the secret, and every API answer,
// trail diff and agent tool built on it relies on that. A document is the ONE
// place the hash leaves the database - so that a configuration imported
// elsewhere keeps the same secret and the application behind it keeps working
// with nothing to change - and it leaves through this type alone, where
// nobody reaches it by accident.
//
// The hash is a sha256 of 32 random bytes: it lets a gateway CHECK the secret,
// never recover it, which is what keeps the document public. The secret itself
// is shown once, when it is drawn, and travels nowhere.
type OIDCClient struct {
	ID           string `json:"id"`
	Confidential bool   `json:"confidential"`
	Audience     string `json:"audience,omitempty"`
	TokenTTL     string `json:"tokenTtl,omitempty"`
	// SecretPrefix is the start of the secret, to recognise it; SecretHash
	// its sha256, hex. Both empty for a public client, and for a confidential
	// one whose secret this document does not carry: the import then keeps
	// the secret already in place, or creates the client without one.
	SecretPrefix string `json:"secretPrefix,omitempty"`
	SecretHash   string `json:"secretHash,omitempty"`
	// SecretRef is where the secret is read instead, namespace/name/key of a
	// Kubernetes Secret: public, it names the Secret and not its value, and an
	// import on another cluster reads that cluster's. Exclusive of the hash.
	SecretRef string `json:"secretRef,omitempty"`
	// Name is what the application is called; BackchannelLogoutURI where it
	// is told that a session ended.
	Name                 string `json:"name,omitempty"`
	BackchannelLogoutURI string `json:"backchannelLogoutUri,omitempty"`
	// Upstream is the application the client is: a route on it is a route
	// of this client. Absent from a document written before 1.42: the
	// client then takes the upstream of the route that names it.
	Upstream string `json:"upstream,omitempty"`
	// DocumentURL is the address of the document a connected client was read
	// from - its id as well - and Document what was read there, so an import
	// declares it without reading anything: the gateway it lands on reads
	// the document again within the hour.
	DocumentURL string              `json:"documentUrl,omitempty"`
	Document    *store.OIDCDocument `json:"document,omitempty"`
}

// oidcClientOf is a stored client as a document carries it.
func oidcClientOf(c store.OIDCClient) OIDCClient {
	out := OIDCClient{
		ID: c.ID, Confidential: c.Confidential, Audience: c.Audience, TokenTTL: c.TokenTTL,
		SecretPrefix: c.SecretPrefix, SecretHash: c.SecretHash, SecretRef: c.SecretRef,
		Name: c.Name, BackchannelLogoutURI: c.BackchannelLogoutURI, DocumentURL: c.DocumentURL,
		Upstream: c.Upstream,
	}
	if c.Connected() {
		doc := c.Document
		out.Document = &doc
		// The document's own: read from it again, not carried twice.
		out.Name, out.BackchannelLogoutURI = "", ""
	}
	return out
}

// stored is the client as the store keeps it.
func (c OIDCClient) stored() store.OIDCClient {
	out := store.OIDCClient{
		ID: c.ID, Confidential: c.Confidential, Audience: c.Audience, TokenTTL: c.TokenTTL,
		SecretPrefix: c.SecretPrefix, SecretHash: c.SecretHash, SecretRef: c.SecretRef,
		Name: c.Name, BackchannelLogoutURI: c.BackchannelLogoutURI, DocumentURL: c.DocumentURL,
		Upstream: c.Upstream,
	}
	if c.Document != nil {
		out.Document = *c.Document
	}
	return out
}

// Empty reports whether the document would change nothing, which is what a
// file of comments and a file of empty sections both amount to.
func (d *Document) Empty() bool {
	return len(d.Settings) == 0 && len(d.Roles) == 0 && len(d.Routes) == 0 &&
		len(d.AuthProviders) == 0 && d.MailRelay == nil && len(d.Themes) == 0 &&
		len(d.Tenants) == 0 && len(d.Groups) == 0 && len(d.OIDCClients) == 0
}

// ExportedSettings are the gateway settings a configuration carries, in a
// stable order (the file must not shuffle between two exports of the same
// state). Deliberately absent:
//
//   - the mail relay, which has its own section;
//   - the signing keys and the simulation key, which are secrets - like a
//     certificate, they are generated where they are used and never travel in
//     a document that calls itself public;
//   - the internal guards (theme presets seeded, tls names seeded...), which
//     only mean something for the install that wrote them.
var ExportedSettings = []string{
	store.SettingBusinessAccess,
	store.SettingSessionTTL,
	store.SettingPasswordPolicy,
	store.SettingBranding,
	store.SettingMFARequired,
	store.SettingMFAEmailOTP,
	store.SettingMFAPhoneApproval,
	store.SettingTrustedBrowser,
	store.SettingRegistration,
	store.SettingRateLimit,
	store.SettingAPITokens,
	store.SettingPasskeys,
	store.SettingIssuesEnabled,
	store.SettingPagesScheme,
	store.SettingPageLayout,
	store.SettingPortal,
	// The companion app's menus (MOBILE-03): they name routes, which travel.
	store.SettingMobile,
	// Where traces go and how much of them (OBS-04). It travels because it
	// describes an OBSERVABILITY POSTURE rather than one machine: an
	// environment that exports its traces should export them wherever this
	// configuration lands. The collector's address is a name the target
	// environment resolves; the credential never travels, because what is
	// stored is a vault reference and the vault is a separate artifact.
	store.SettingTelemetry,
	// What an account carries beyond what this product invented (MODEL-01),
	// and the notice about the windows closing (MODEL-02). The definitions
	// travel because ROUTES travel: a route that forwards `employeeNumber`
	// lands in an environment where nothing defines it otherwise.
	store.SettingUserFields,
	// The organisations' own (MODEL-03), for the same reason: the routes
	// that name them travel, and so do the organisations holding the values.
	store.SettingTenantFields,
	// Which preferences an account carries, for the same reason again: a
	// route forwarding `currency` means nothing where it is switched off.
	store.SettingAccountPreferences,
	store.SettingExpiryDigest,
	// What the gateway will hold in memory while it proxies (PERF-02). It
	// travels because it describes the SHAPE of the installation, not its
	// hardware: an environment that answers big documents needs the same
	// ceiling wherever this configuration lands.
	store.SettingProxyLimits,
	// The TLS names and the authority that issues for them. WHICH names this
	// gateway answers to is configuration in the same sense a route's host
	// predicate is, and it travels for the same reason: a configuration landing
	// in a fresh environment should know what it serves rather than waiting for
	// someone to remember.
	//
	// The CERTIFICATES do not travel, and cannot. They hold private keys, and a
	// document that calls itself public is the last place for one - which is
	// also why they live in their own table rather than in a setting. What
	// lands with this is the intent; the material is obtained where it is used,
	// by an authority that fetches it or by a hand that imports it. The
	// external-account secret rides as a ${name} (VAULT-05), so even the
	// authority's credentials stay behind.
	store.SettingTLS,
	// The issuer of the identity JWT (AUTH-06): what every service behind the
	// gateway compares the "iss" of its tokens with. It travels for the same
	// reason the routes do - a configuration landing elsewhere must sign what
	// those services expect.
	store.SettingJWTIssuer,
}

// stampedKeys are written by the store on every save. They say WHEN an object
// was touched, not how it is configured: exporting them would make every diff
// noisy and every import a lie about the history of the install it lands in.
// The keys a COMPARISON must not see: when the row was touched, and which
// write it is on. They say something true about this installation and nothing
// about the configuration, so two identical configurations that differ in them
// are identical - otherwise re-importing a document reports every route as
// changed because the stored ones have been written since.
var stampedKeys = []string{"createdAt", "updatedAt", "rev"}

// Marshal renders the document as YAML - what an export downloads.
//
// The bytes come from the JSON encoding, so the keys are exactly the ones the
// admin API already speaks (one vocabulary, not two), and an export of the same
// state is byte-for-byte the same file: nothing is timestamped, everything is
// ordered. That is what makes a diff between two exports worth reading, and it
// is the whole reason someone can version these in git.
func Marshal(doc *Document) ([]byte, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("config: encode: %w", err)
	}
	tree, err := decodeJSON(raw)
	if err != nil {
		return nil, err
	}
	root, err := node(tidy(strip(tree, stampedKeys)))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, fmt.Errorf("config: encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("config: encode yaml: %w", err)
	}
	return buf.Bytes(), nil
}

// leadingKeys open a mapping, in this order, before the alphabet takes over.
// A route that starts at "access" because A comes first is a file nobody wants
// to read; one that starts at id, name, what it is and where it goes, is.
//
// One list covers both levels because the names do not overlap: only the root
// has sections, only an object has an id. The sections come first (routes are
// what people open the file for, settings are the long tail), then the keys
// that identify an object.
var leadingKeys = []string{
	"version", "routes", "roles", "authProviders", "oidcClients", "mailRelay", "themes", "settings",
	"id", "name", "kind", "type", "enabled", "order", "upstream", "host",
}

// node renders a tree as YAML nodes rather than handing the tree to the
// encoder, which is what buys the key order: a Go map has none, and the
// encoder would fall back to sorting.
func node(v any) (*yaml.Node, error) {
	switch t := v.(type) {
	case map[string]any:
		n := &yaml.Node{Kind: yaml.MappingNode}
		for _, k := range ordered(t) {
			value, err := node(t[k])
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Value: k}, value)
		}
		return n, nil
	case []any:
		n := &yaml.Node{Kind: yaml.SequenceNode}
		for _, item := range t {
			value, err := node(item)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, value)
		}
		return n, nil
	}
	var n yaml.Node
	if err := n.Encode(v); err != nil {
		return nil, fmt.Errorf("config: encode %v: %w", v, err)
	}
	return &n, nil
}

// ordered lists a mapping's keys: the identifying ones first, then the rest
// alphabetically - arbitrary, but the same from one export to the next.
func ordered(m map[string]any) []string {
	rank := map[string]int{}
	for i, k := range leadingKeys {
		rank[k] = i + 1
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := rank[keys[i]], rank[keys[j]]
		switch {
		case a != 0 && b != 0:
			return a < b
		case a != 0:
			return true
		case b != 0:
			return false
		}
		return keys[i] < keys[j]
	})
	return keys
}

// tidy drops what carries no information: an empty string, a null, an empty
// list or object. Thirty routes each spelling out `mfaRequired: ""` and
// `tags: null` is a file nobody reads, and a diff nobody can use.
//
// A false and a zero STAY. `enabled: false` is a statement about a route, and
// making the reader deduce it from an absent line is exactly the kind of
// cleverness that costs someone an evening.
//
// Settings are left untouched: they are opaque here, and a setting whose value
// is legitimately "" or an empty list must keep saying so - dropping the key
// would mean "this file says nothing about it", which is a different thing.
func tidy(v any) any {
	root, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for key, section := range root {
		if key == "settings" {
			continue
		}
		root[key] = drop(section)
	}
	return root
}

func drop(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, item := range t {
			item = drop(item)
			if blank(item) {
				delete(t, k)
				continue
			}
			t[k] = item
		}
		return t
	case []any:
		for i, item := range t {
			t[i] = drop(item)
		}
		return t
	}
	return v
}

// blank is "no information", deliberately NOT "zero value": see tidy.
func blank(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case map[string]any:
		return len(t) == 0
	case []any:
		return len(t) == 0
	}
	return false
}

// Unmarshal reads a document from YAML or JSON. One path reads both, because
// YAML is a superset of JSON: a body copied out of the admin API imports as it
// stands, with nothing to convert first.
//
// Unknown fields are refused. A configuration file is written by hand, and a
// typo silently ignored is the worst outcome there is: the import succeeds, the
// setting is not there, and the gateway behaves in a way nobody asked for.
func Unmarshal(data []byte) (*Document, error) {
	var tree any
	if err := yaml.Unmarshal(data, &tree); err != nil {
		return nil, fmt.Errorf("config: this is neither YAML nor JSON: %w", err)
	}
	if tree == nil {
		return nil, fmt.Errorf("config: the file is empty")
	}
	tree, err := normalize(tree)
	if err != nil {
		return nil, err
	}
	legacyProviderPolicy(tree)
	pageFields := legacyPageFields(tree)
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("config: read: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var doc Document
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("config: %s", readable(err))
	}
	for i, fields := range pageFields {
		if i < len(doc.Routes) {
			store.LiftPageFields(&doc.Routes[i], fields)
		}
	}
	// The oidc mechanism's former claims, into the Identity section.
	for i := range doc.Routes {
		doc.Routes[i].Identity.Fold()
	}
	if doc.Version > Version {
		return nil, fmt.Errorf("config: this file is version %d, and this Meerkat reads up to %d: "+
			"upgrade the gateway, or export the configuration again from the older one",
			doc.Version, Version)
	}
	return &doc, nil
}

// legacyPageFields takes out the page field list a route carried before 1.32
// (ui.userInfo.fields: which facts a page shows, under which names) and hands
// it back by route position, for store.LiftPageFields once the document is
// read. The page now shows what the route's Identity section declares, under
// its names: a file kept in a repository from an older export still imports,
// and says the same thing.
func legacyPageFields(tree any) map[int]map[string]string {
	root, ok := tree.(map[string]any)
	if !ok {
		return nil
	}
	list, ok := root["routes"].([]any)
	if !ok {
		return nil
	}
	out := map[int]map[string]string{}
	for i, item := range list {
		route, _ := item.(map[string]any)
		ui, _ := route["ui"].(map[string]any)
		info, _ := ui["userInfo"].(map[string]any)
		raw, had := info["fields"]
		if !had {
			continue
		}
		delete(info, "fields")
		fields, _ := raw.(map[string]any)
		names := map[string]string{}
		for f, n := range fields {
			name, _ := n.(string)
			names[f] = name
		}
		out[i] = names
	}
	return out
}

// legacyProviderPolicy reads an authority written before its second-factor
// policy became an exemption: mfaRequired "no" said Meerkat's factor was not
// asked, which is mfaExempt true; "" and "yes" let Meerkat's rules decide,
// which is mfaExempt false. A file kept in a repository from an older export
// still imports, instead of being refused for a field this build renamed. A
// file that carries both says what it means with the new one.
func legacyProviderPolicy(tree any) {
	root, ok := tree.(map[string]any)
	if !ok {
		return
	}
	list, ok := root["authProviders"].([]any)
	if !ok {
		return
	}
	for _, item := range list {
		p, ok := item.(map[string]any)
		if !ok {
			continue
		}
		old, had := p["mfaRequired"]
		if !had {
			continue
		}
		delete(p, "mfaRequired")
		if _, set := p["mfaExempt"]; !set {
			p["mfaExempt"] = old == store.PolicyNo
		}
	}
}

// readable turns the encoding/json wording into something an admin staring at
// their own file can act on.
func readable(err error) string {
	msg := err.Error()
	if strings.HasPrefix(msg, "json: unknown field ") {
		return "unknown field " + strings.TrimPrefix(msg, "json: unknown field ") +
			" - a configuration file only holds: version, settings, roles, tenants, groups, routes, " +
			"authProviders, oidcClients, mailRelay, themes"
	}
	return msg
}

// decodeJSON reads JSON into a plain tree, keeping whole numbers whole: a port
// that went through float64 would come out of YAML as 587 or 5.87e+02
// depending on the encoder's mood, and a configuration file has to be stable.
func decodeJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return nil, fmt.Errorf("config: read back: %w", err)
	}
	return numbers(tree), nil
}

// numbers turns json.Number back into int64 or float64. json.Number is a
// string underneath, and YAML would quote it.
func numbers(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, item := range t {
			t[k] = numbers(item)
		}
		return t
	case []any:
		for i, item := range t {
			t[i] = numbers(item)
		}
		return t
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	}
	return v
}

// strip removes the given keys anywhere in the tree.
func strip(v any, keys []string) any {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range keys {
			delete(t, k)
		}
		for k, item := range t {
			t[k] = strip(item, keys)
		}
		return t
	case []any:
		for i, item := range t {
			t[i] = strip(item, keys)
		}
		return t
	}
	return v
}

// normalize makes a YAML tree JSON-encodable. YAML allows keys that JSON does
// not (a number, a list); rather than stringifying them and pretending, say
// where the odd key is, since the admin wrote it themselves.
func normalize(v any) (any, error) {
	switch t := v.(type) {
	case map[string]any:
		for k, item := range t {
			out, err := normalize(item)
			if err != nil {
				return nil, err
			}
			t[k] = out
		}
		return t, nil
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			key, ok := k.(string)
			if !ok {
				return nil, fmt.Errorf("config: %v is not a usable key: a configuration "+
					"file only has text keys", k)
			}
			item, err := normalize(item)
			if err != nil {
				return nil, err
			}
			out[key] = item
		}
		return out, nil
	case []any:
		for i, item := range t {
			out, err := normalize(item)
			if err != nil {
				return nil, err
			}
			t[i] = out
		}
		return t, nil
	}
	return v, nil
}
