import { HttpClient, HttpParams } from '@angular/common/http';
import { Service, inject } from '@angular/core';
import { Observable, defer, firstValueFrom, from, map, switchMap } from 'rxjs';

// The developer tunnel (DEV-11), Infra, Plug. Mirrors admin.plugAnswer.
export interface PlugSetting {
  enabled: boolean;
  // What a developer types: the PUBLISHED address, which the gateway cannot
  // see through a NodePort, a LoadBalancer or a published port.
  host?: string;
  port?: number;
}

// How the runtime publishes the tunnel's port, as far as it can see: what
// sits in front of it (a k3d mapping, a firewall) is not part of it.
export interface PlugExposure {
  source?: 'kubernetes' | 'swarm' | 'docker';
  kind: 'loadbalancer' | 'nodeport' | 'clusterip' | 'published' | 'none';
  service?: string;
  host?: string;
  port?: number;
  pending?: boolean;
  why?: string;
}

export interface PlugState extends PlugSetting {
  exposure: PlugExposure;
  // What the commands carry when nothing is typed: the recorded address,
  // else what the runtime publishes, else the defaults.
  address: { host: string; port: number };
  enterprise: boolean;
  status: { state: 'off' | 'unavailable' | 'running' | 'absent'; why?: string; port?: string };
  version?: string;
  defaultPort: number;
  dataOrigin: string;
  // The profile the commands name: the application's name, cut down to what
  // plug accepts.
  profile: string;
}

// Application, Plug (DEV-13): whether the tunnel is open, and who holds the
// developer capability with the keys they deposited (by fingerprint). Mirrors
// admin.plugPeople.
export interface PlugPeople {
  enabled: boolean;
  // One key per workstation: plug keeps a key pair per profile.
  developers: { username: string; fullname?: string; keys: { fingerprint: string; comment?: string }[] }[];
}

// One plug run (DEV-13), merged over the gateway's replicas. Mirrors
// admin.plugSession.
export interface PlugSession {
  id: string;
  who?: string;
  fullname?: string;
  // The SHA256 fingerprint of the key, and the name the developer gave the
  // machine it came from (the comment of the deposited line).
  key?: string;
  workstation?: string;
  from?: string;
  version?: string;
  since: string;
  // The cluster names it serves; empty for a client that only consumes.
  names: { name: string; parked?: boolean; ports?: string[] }[];
  // How many gateway replicas hold part of it.
  nodes: number;
  // What the run does, said by plug 2.30.0 and later: 'serve' (plug -s) or
  // 'client' (plug -c); absent from an older plug, which says nothing.
  mode?: 'serve' | 'client';
  // A --dockerrun: the session is the container's.
  docker?: boolean;
}

// Where this gateway's traces and pushed counters go (OBS-04, OBS-06).
// Mirrors store.TelemetryConfig.
export interface TelemetryConfig {
  // Anything leaves for the collector at all; WHAT leaves is the two below.
  enabled: boolean;
  // The spans. Which routes produce any is each route's own answer.
  traces: boolean;
  // The counters the Metrics screen draws, pushed over OTLP to the same collector.
  metrics?: boolean;
  // The collector's BASE address; the /v1/traces path is added by the
  // exporter, so pasting a vendor's full endpoint is not a second one.
  endpoint: string;
  // Values may be vault references (`${name}`): a collector's api key reaches it
  // without ever being stored here, returned by this API or drawn on a screen.
  headers?: Record<string, string>;
  // The share of journeys THIS GATEWAY OPENS that get recorded. A journey a
  // caller already decided about is not ours to decide again.
  sample: number;
  // The ceiling on journeys recorded per second, whoever decided. It is the
  // budget, and the only thing that bounds a caller who sets the sampling flag
  // on every request. 0 means no ceiling.
  maxPerSecond: number;
  // The gateway's OWN steps in the traces it records - the identity handed to
  // an upstream, each query to the store. Off by default: it never adds a
  // trace, but it deepens every recorded one.
  gatewayDetail?: boolean;
  // The signed-in caller on the spans: the account's and the organisation's
  // ids and names. Off by default - it is personal data in the collector.
  caller?: boolean;
  // The data plane's audit, sent to the collector as logs: the accounts'
  // sign-ins and refusals, and the audited endpoints' calls (AUD-03, AUD-04).
  audit?: boolean;
  // The console's audit too: its changes and its sign-ins.
  auditConsole?: boolean;
  // Both logs written in OpenTelemetry's JSON format, on the same outputs,
  // for an agent to read...
  logs?: boolean;
  // ...or pushed to the collector over OTLP. One or the other.
  logsPush?: boolean;
  // One line per request on standard output, typed "access": a switch of
  // its own, applied live on every node, needing no collector.
  accessLog?: boolean;
  // What an audit event says it audits: the attribute and the value
  // template; '' is audit and {servicename}, the service behind the route
  // (first label of its upstream's host), or meerkat. A line without the
  // attribute is a log.
  auditStreamKey?: string;
  auditStream?: string;
}

export interface TelemetrySetting extends TelemetryConfig {
  // Audit events a full queue had to drop since the gateway started.
  auditLost?: number;
  // Pushed log lines dropped since the gateway started.
  logsLost?: number;
  // A LITERAL header value is stored: something authenticates to the collector
  // that this payload does not carry. A reference travels, so it does not
  // raise this - the field tells the two states apart by it (VAULT-05).
  headerSet?: boolean;
  // Read-only: which image is running is decided by what was deployed.
  enterprise: boolean;
  // Whether spans are actually leaving RIGHT NOW, which is not the same
  // question as whether somebody ticked the box: an address that was refused
  // leaves the setting on and the pipe shut.
  exporting: boolean;
  // The same question for the counters.
  pushingMetrics: boolean;
}

// One shape everywhere: these mirror the Go types (routing.Spec, store.Route,
// routing.CatalogEntry) - the console never invents its own model.
export interface Spec {
  type: string;
  args?: Record<string, unknown>;
}

// Where a route's OpenAPI spec comes from (SVC-06). Two sources, one at a
// time, and the difference is LIVING or FROZEN: an upstream spec is re-read on
// every screen that needs it, a deposited file moves only when someone
// deposits a new one. For a file, path is the single segment the gateway
// serves it under inside the route's own prefix, and filename is where it came
// from - the name it takes inside an exported package.
export interface RouteSpecSource {
  type: 'upstream' | 'file';
  path: string;
  filename?: string;
}

// API-route options (ROUTE-02): the OpenAPI spec this route exposes, and the
// per-endpoint access control (RBAC-07) posed on that spec's operations.
export interface RouteAPIOptions {
  spec?: RouteSpecSource;
  security?: EndpointSecurity;
  // Audited operations (AUD-04). Absent here, the editor's save erased them.
  audit?: EndpointAudit[];
  // The roles the spec declares, each mapped onto a catalogue role: declared
  // name to catalogue name. Read-only here: it is written on the Endpoint
  // security screen (PUT /api/routes/{id}/role-map), and the route editor
  // only reads it to show what Auth forward sends.
  roleMap?: Record<string, string>;
}

// What comes back from depositing a file: what the spec turned out to be,
// where it is served now, and whether the upstream already answers there.
export interface SpecDeposit {
  title?: string;
  version?: string;
  format: string;
  operations: number;
  path: string;
  url: string;
  filename: string;
  shadows?: number;
}

// A unified access rule (RBAC-06/07), used as a route-wide default and as a
// per-endpoint override, on two crossed axes. level says what BELONGING is
// required and roles filters on what the caller holds in the ACTIVE
// organisation; named users are the exception, passing whatever the level
// asks. Whatever is set here, the upstream still applies its own rules
// afterwards - Meerkat gates IN ADDITION to the service, never instead of it,
// which is why the open end of the scale is called delegated.
export type AccessLevel = '' | 'auth' | 'tenant' | 'tenants' | 'mapped' | 'capabilities' | 'deny';

export interface Access {
  level?: AccessLevel;
  tenants?: string[];
  roles?: string[];
  // The 'capabilities' level: what the account must hold, one of them. Posed
  // on a whole route only, never on an endpoint or a limit.
  capabilities?: Capability[];
  // Narrows tenantAdmin to the administrators of these tenants (ids).
  adminTenants?: string[];
  users?: string[];
}

export type Capability = 'root' | 'infraAdmin' | 'appAdmin' | 'dev' | 'tenantAdmin';

// One bound on how much a route or an operation carries (ROUTE-08, QUOTA-01).
//
// The word is PER, not FOR: `per` says what the counter is keyed on and the
// budgets make themselves, one per caller. `applies` says who the rule is
// about, in the same vocabulary as an access rule - which is what turns a role
// into a pricing tier without inventing a concept. Several are true at once,
// and the first one exceeded answers 429.
export interface RateLimit {
  per: 'route' | 'user' | 'token' | 'tenant' | 'ip';
  requests: number;
  // ISO 8601, like the route timeouts: PT1M, PT1H, P1D.
  window: string;
  applies?: Access;
  // What happens to a request over the limit. Absent is 'block'.
  policy?: RatePolicy;
  // With 'throttle': the longest a request is held, ISO 8601 (PT5S when absent).
  maxWait?: string;
}

// block refuses with 429; throttle holds the request until there is room, then
// serves it; log serves it and only counts it as over.
export type RatePolicy = 'block' | 'throttle' | 'log';

// What one rate limit of a route did to the requests over it, on the gateway
// that answered, since the route was last loaded there.
export interface LimitHealth {
  blocked?: number;
  slowed?: number;
  noted?: number;
  since: number;
}

// One method+path override (RBAC-07): the access fields are inlined next to the
// operation coordinates. method is an upper-case verb or '*'.
export interface EndpointPolicy extends Access {
  method: string;
  path: string;
  // Poses no access rule: the route's applies. An entry without it and without
  // access fields is the deliberate reopening to the upstream.
  inherit?: boolean;
  // What this one operation may carry (QUOTA-05), on top of the route's own
  // bounds. Chosen operation by operation and never a default over the whole
  // inventory: a bound is a counter per (operation, caller).
  limits?: RateLimit[];
}

// Per-operation overrides posed on a route's OpenAPI operations (RBAC-07). The
// whole-route default is the route's own Access (Route.access), not here.
export interface EndpointSecurity {
  endpoints?: EndpointPolicy[];
}

// The endpoint-security screen's save body: the route's base Access (the "whole
// route" default) plus the per-operation overrides.
export interface RouteSecurity {
  access: Access;
  endpoints: EndpointPolicy[];
}

// One operation projected from the route's OpenAPI spec (Swagger 2.0 or 3.x),
// reduced to what the endpoint-security editor needs.
export interface OpenAPIOperation {
  method: string;
  path: string;
  operationId?: string;
  summary?: string;
  tags?: string[];
  // What the APPLICATION requires, as its spec says it (the scopes of a
  // security requirement). Absent, the spec says nothing about it. Shown, never
  // enforced: the application checks it itself, Meerkat does not.
  upstream?: UpstreamAccess;
}

// public: the spec opens it explicitly; authenticated: a valid token is
// enough; roles: one of the listed roles (the union over the requirements).
export interface UpstreamAccess {
  access: 'public' | 'authenticated' | 'roles';
  roles?: string[];
}

// The body of PUT /api/routes/{id}/role-map: the catalogue roles to create
// first (skipped when one already exists), then the mapping that replaces the
// route's. A declared role absent from the map is not forwarded.
export interface RoleMapSave {
  roleMap: Record<string, string>;
  create: { name: string; tags: string[] }[];
}

// What the endpoint-security editor loads: the API metadata, the live operation
// list fetched from the upstream, and the currently saved security to overlay.
// An audited operation (AUD-04): its calls become audit events sent to the
// collector, with the caller, the fields named here and, on request, the body.
export interface AuditField {
  name: string;
  from: 'path' | 'query' | 'header' | 'body';
  key: string;
}
export interface EndpointAudit {
  method: string;
  path: string;
  description?: string;
  fields?: AuditField[];
  body?: boolean;
  mask?: string[];
}

export interface RouteOperations {
  title?: string;
  version?: string;
  format: string;
  // What every operation path below starts with: the part of the route's own
  // prefix a request still carries. It is IN those paths - they are the
  // coordinate the gateway compares - and it is the same on every one, so a
  // screen says it once rather than in every row.
  prefix?: string;
  // The route's base Access (the "whole route" default).
  access: Access;
  operations: OpenAPIOperation[];
  audit?: EndpointAudit[];
  security?: EndpointSecurity;
  // Every distinct role the spec declares, sorted, and the saved mapping of
  // each onto a catalogue role.
  declaredRoles?: string[];
  roleMap?: Record<string, string>;
  // The spec's tag list, in its order, with what each tag is for: the
  // sections the operations are grouped in, as a swagger does.
  tags?: OpenAPITag[];
}

export interface OpenAPITag {
  name: string;
  description?: string;
}

// The injected <meerkat-user-button> web component. The two-word position's
// FIRST word is the anchored edge - it decides where the menu opens.
export interface UserButtonOptions {
  enabled: boolean;
  height?: number; // px, default 24
  position?: string; // default top-right
  shape?: '' | 'round' | 'square';
  name?: '' | 'before' | 'after'; // username placement ('' = hidden)
  // Gaps from the anchored corner's edges, px (default 12 each).
  padX?: number;
  padY?: number;
  // Show it even when the page is framed (default: it stays out - a frame
  // means a portal, and the portal carries its own chrome).
  inFrame?: boolean;
}

// Four corners; the menu opens away from the anchored edge.
export const USER_BUTTON_POSITIONS = ['top-left', 'top-right', 'bottom-left', 'bottom-right'];

// How the target application consumes a color scheme: the button always
// reflects the choice on CSS color-scheme; on top, an attribute (name +
// light/dark values) or a class pair can be driven.
export interface SchemeConfig {
  // The gateway applies the visitor's choice to the page (through the
  // mechanism) and offers the switch. Off, the page is left alone and the
  // account button and the portal bar wear `chrome`.
  driven?: boolean;
  // '' follows the visitor's system. Read only when not driven.
  chrome?: '' | 'light' | 'dark';
  // How a driven page takes the choice: '' is the CSS color-scheme alone.
  mechanism?: '' | 'attribute' | 'add-attribute' | 'class' | 'script';
  tag?: string;
  attribute?: string;
  light?: string;
  dark?: string;
  // The localStorage key the application remembers its own theme under; the
  // gateway clears it so the app cannot restore it over the chosen scheme.
  // Master switch: without it the gateway leaves the app's storage alone.
  storageOverride?: boolean;
  storage?: string;
  // What to write under that key per scheme (defaults: light / dark).
  storageLight?: string;
  storageDark?: string;
  storageAuto?: string;
  // This application knows light and dark and nothing else: the visitor's auto
  // is resolved before it reaches it, and the switch offers two positions.
  noAuto?: boolean;
  // The body of function(colorScheme) the agent calls on every change, for the
  // application whose switch is none of the shapes above. Read only when
  // mechanism is 'script'.
  script?: string;
}

// Puts the user's effective role names on the page - as classes (default) or
// one attribute on a chosen tag (default body), or as a <meta> tag.
export interface RolesConfig {
  enabled: boolean;
  mechanism?: '' | 'class' | 'attribute' | 'meta';
  tag?: string;
  attribute?: string;
}

// The user facts a UI route may stamp on its pages; each one's attribute or
// meta name is configurable (data-<field> / meerkat-<field> by default).
export const PAGE_USER_FIELDS = [
  'username',
  'userid',
  'fullname',
  'email',
  'tenant',
  'tenantid',
  'timezone',
  'currency',
  'locale',
] as const;

// Exposes the signed-in user's identity to the page - the SELECTED fields
// land as attributes on a chosen tag (default body) or as <meta> tags.
export interface UserInfoConfig {
  enabled: boolean;
  mechanism?: '' | 'attribute' | 'meta';
  tag?: string;
}

// How a route carries the language, and how a page of it follows a change.
// ONE mechanism: the list held transports only, where cumulating meant
// something; it now decides the page's behaviour too, and declaring both "the
// language is in the path" and "the application applies it itself" declares
// two contradictory answers to the same question.
//
//   accept  Accept-Language alone (always sent anyway); the page reloads
//   custom  plus the `header` header;                   the page reloads
//   query   plus the `param` parameter (default lg);    the page reloads
//   path    plus /<locale> after what the route matched; the page navigates
//   script  Accept-Language alone; onChange applies it in place, no reload
export type LocaleMechanism = 'accept' | 'custom' | 'query' | 'path' | 'script';

export interface LocalesConfig {
  mechanism?: LocaleMechanism;
  header?: string;
  param?: string;
  // The languages THIS route's UI is written in - the only place a language
  // is declared. The gateway's own offer (the sign-in page, the account menu)
  // is the union of what its routes say here.
  speaks?: string[];
  // The "script" mechanism's body: JavaScript run with the person's language
  // in `locale`, whenever it changes and once when a page loads. It applies
  // the language IN PLACE - reloading is not allowed.
  onChange?: string;
}

// One block of a UI route's own CSS or JavaScript: written here (code) or a
// file uploaded on the route (file), placed at the start or the end of the
// head or at the end of the body, in the list's order within each place.
export type InjectionPosition = 'head-start' | 'head-end' | 'body-end';
export type InjectionLoad = '' | 'defer' | 'async' | 'module';
export interface Injection {
  kind: 'css' | 'js';
  code?: string;
  file?: string;
  position: InjectionPosition;
  load?: InjectionLoad;
  // Kept on the route and out of the page.
  disabled?: boolean;
}

// UI-route options: color-scheme interaction, roles/user-info injections,
// user button, and free CSS/JS blocks injected into the pages.
// An address a UI route's pages asked for outside its prefix, folded to its
// first segment (GET /api/routes/{id}/strays).
export interface RouteStray {
  path: string;
  example: string;
  count: number;
  landedOn?: string;
  status: number;
  last: string;
}

export interface RouteUIOptions {
  scheme?: SchemeConfig;
  roles?: RolesConfig;
  userInfo?: UserInfoConfig;
  userButton: UserButtonOptions;
  // The route's own CSS and JavaScript, in order (see Injection).
  injections?: Injection[];
  // The application writes its addresses from the root although the route
  // strips a prefix: the gateway puts the prefix back in its links and calls.
  rootPaths?: boolean;
  // The app's menu label: when set, the route shows in the user's apps menu
}

// The signed-in user's facts a route may forward to its upstream service;
// each header name is configurable, the field name itself is the default.
// Remote-User always carries the username besides (cross-server standard).
export const IDENTITY_FIELDS = [
  'username',
  'userid',
  'fullname',
  'tenant',
  'tenantid',
  'email',
  'timezone',
  'currency',
  'locale',
  'roles',
  // What the account holds among the capabilities a route may ask for (a
  // list, like roles): what an administration page reads to know what to offer.
  'capabilities',
] as const;

// One caller fact forwarded to the upstream, optionally renamed (as = the
// target header/claim name). asJson only bears on the multi-valued 'roles':
// true renders a JSON array, false a comma-separated string.
export interface IdentityAttr {
  field: string;
  as?: string;
  // Shapes the ROLES this route sends, as a pipeline (roles only):
  // {{.Roles | .Keep "tag:BILLING" | cutHead "ROLE_" | join ","}}. Empty sends the
  // plain list, comma-separated.
  expr?: string;
}

// mechanism picks the transport: '' (off), headers (one per attribute), jwt
// (unsigned) or signed-jwt, the token carried by Authorization: Bearer. ttl is
// the token lifetime (ISO-8601); algorithm is the signed-jwt signature (Lot 2).
//
// oidc is the other way round: nothing rides on the request, the application
// signs its users in through Meerkat as an OpenID Connect client. client names
// the OIDC client it signs in as; its tokens say what Identity declares.
// ttl and algorithm do not apply: the client carries the token lifetime.
export interface IdentityForward {
  mechanism?: IdentityMechanism;
  attributes?: IdentityAttr[];
  ttl?: string;
  // The tokens' aud (jwt, signed-jwt); absent means the route's name.
  audience?: string;
  algorithm?: string;
  client?: string;
  // Values every caller gets, the same for all: a header or a claim.
  fixed?: FixedValue[];
  // The tokens' iss (jwt, signed-jwt, oidc); absent means the gateway's own.
  issuer?: string;
}

export type IdentityMechanism = '' | 'headers' | 'jwt' | 'signed-jwt' | 'oidc';

// One value a route sends for every caller: the header or the claim, and what
// it holds.
export interface FixedValue {
  name: string;
  value: string;
}

// The claims the gateway writes in a route's JWT: no fact and no fixed value
// may take their name.
export const JWT_RESERVED_CLAIMS = ['iss', 'sub', 'aud', 'exp', 'iat', 'nbf', 'jti'];

// The claims the provider writes itself: a route may not set them. sub is not
// among them, a route may fix it.
export const OIDC_RESERVED_CLAIMS = [
  'iss',
  'aud',
  'exp',
  'iat',
  'nbf',
  'nonce',
  'azp',
  'auth_time',
  'at_hash',
  'jti',
  'client_id',
  'scope',
] as const;

// An application that signs in through Meerkat (the OIDC provider). id is the
// client_id, chosen once and never changed. A confidential client keeps a
// secret; its clear value is only ever in the answer that created or
// regenerated it, secretPrefix is what recognises it afterwards. routes are
// the routes bound to it, sent by the server. A client declares no return
// address: the server accepts one under acceptedUnder (https://host/prefix/,
// read from the enabled routes bound to the client), and wholeHostRoutes
// names those covering a whole host.
export interface OIDCClient {
  id: string;
  confidential: boolean;
  secretPrefix?: string;
  // Where the secret is read instead of kept: namespace/name/key of a
  // Kubernetes Secret the application's deployment writes.
  secretRef?: string;
  audience?: string;
  tokenTtl?: string;
  createdAt?: number;
  updatedAt?: number;
  // The routes of its upstream that use it: mechanism oidc signs people in,
  // jwt or signed-jwt forwards a token and has the client told of sign-outs.
  routes?: { id: string; name: string; mechanism?: string }[];
  acceptedUnder?: string[];
  wholeHostRoutes?: string[];
  // What the application is called, beside its id.
  name?: string;
  // The application the client is: where its routes forward to. A route on
  // this upstream is a route of this client; one client an upstream.
  upstream?: string;
  // Where the application is told that a session ended: a path on the
  // upstream, or a whole address. Empty: it is told nothing.
  backchannelLogoutUri?: string;
  // A client connected from the document its application publishes: where
  // the document is read, what it says, when it was last read, and why the
  // last reading failed.
  documentUrl?: string;
  document?: OIDCDocument;
  documentReadAt?: number;
  documentError?: string;
  // The document's redirect addresses that no route of the client serves.
  redirectsOutside?: string[];
}

// What a client's document says (store.OIDCDocument).
export interface OIDCDocument {
  clientId?: string;
  clientName?: string;
  redirectUris?: string[];
  postLogoutRedirectUris?: string[];
  backchannelLogoutUri?: string;
  backchannelLogoutSessionRequired?: boolean;
  tokenEndpointAuthMethod?: string;
  grantTypes?: string[];
  responseTypes?: string[];
  scope?: string;
}

// A document read before anything is declared.
export interface OIDCDocumentRead {
  url: string;
  document: OIDCDocument;
  route?: string;
  issuer?: string;
  discovery?: string;
  known?: boolean;
}

// What declaring a client is sent beyond the client itself.
export interface OIDCClientCreate extends OIDCClient {
  secret?: string;
  // The routes of the upstream to turn to the oidc mechanism at once.
  signInRoutes?: string[];
}

// A Secret the applications behind the routes read: the keys they read in
// it, never a value, and those routes.
export interface OIDCSecretSource {
  namespace: string;
  name: string;
  keys: string[];
  routes: string[];
}

// What creating a client or regenerating its secret answers: the client, and
// the secret in clear, this once.
export interface OIDCClientSecret {
  client: OIDCClient;
  secret?: string;
  // Routes turned to the oidc mechanism with the declaration, and those
  // asked for that were not, each with why.
  switchedRoutes?: string[];
  notSwitched?: string[];
}

// A sign-in tried for a person (oidcprovider.Trial): the route that lets them
// in (absent when none does), the routes that refuse them, and the claims of
// the tokens and of userinfo, unsigned.
export interface OIDCTrial {
  route?: { id: string; name: string };
  refused: { id: string; name: string }[];
  idToken?: Record<string, unknown>;
  accessToken?: Record<string, unknown>;
  userinfo?: Record<string, unknown>;
}

// What an upstream would receive for a fictional caller, given a (possibly
// unsaved) identity config: the headers, or the bearer token with its decoded
// claims and, for signed-jwt, the key material that verifies it.
export interface IdentityPreview {
  mechanism: string;
  headers?: { name: string; value: string }[];
  token?: string;
  claims?: Record<string, unknown>;
  algorithm?: string;
  kid?: string;
  publicPem?: string;
  // What a UI route's pages would carry, when asked for.
  page?: { roles: string[]; fields: { field: string; name: string; value: string }[] };
}

// A vault entry (VAULT-01): a named value the configuration references by
// ${name}. A secret is encrypted at rest and its value NEVER comes back from the
// server (hasValue says it holds one); a plain value is readable.
export interface VaultEntry {
  name: string;
  kind: 'value' | 'secret';
  // The scope the entry belongs to: 'infra', 'app', or 'tenant:<id>'. A name
  // is unique PER SCOPE, so a tenant may shadow a global entry (GitHub's org
  // vs repo model). Routes resolve infra, settings app, a tenant its own
  // entries then the app ones.
  scope: string;
  value?: string;
  hasValue: boolean;
  // A secret this gateway's master key cannot open: after a migration under
  // another key every name is listed and none resolves. Never the value.
  unreadable?: boolean;
  description?: string;
  tags?: string[];
  createdAt: number;
  updatedAt: number;
  // A REMINDER date (unix seconds, day-aligned, 0/absent = none): the day this
  // entry's secret is known to lapse at its source. It disables nothing - the
  // reference keeps resolving - it only feeds the daily digest.
  expiresAt?: number;
  // The reminder date has come: the value is known to have lapsed at its source.
  expired?: boolean;
  // Inherited from a wider scope: visible so one knows what ${name} resolves to,
  // but only shadowable, not editable.
  readOnly?: boolean;
  // Where the entry is referenced ("route: api"), so a leftover is obvious.
  usedBy?: string[];
}

// ── the configuration as a file (CFG-01/03/05) ───────────────────────────────

// One KIND of thing an export carries, and how much of it. Shown before the
// download: the question is "what nature of information am I handing over",
// not "which objects" - that is what the file itself answers.
export interface ConfigSection {
  kind: 'route' | 'role' | 'authProvider' | 'oidcClient' | 'theme' | 'mailRelay' | 'setting' | 'image';
  count: number;
  // Settings only: their storage keys, which the console turns into what they
  // are about - "12 settings" says nothing.
  keys?: string[];
  // Images only: what they weigh. An export is text except for this.
  bytes?: number;
}

// Where an installation keeps its state (STORE-05), for the restore procedure
// the console prints with the REAL paths of this gateway.
export interface BackupInfo {
  dataDir: string;
  dbFile: string;
  keyFile?: string;
  // The master key comes from the environment and never touches this
  // directory: the safer setup, and one to know before copying a snapshot.
  keyFromEnv: boolean;
  size?: number;
  // What this gateway runs on: a copy of the same kind is a backup, of the
  // other kind a migration.
  dialect: DatabaseKind;
  // What the runtime says this gateway is deployed with: the procedures are
  // written for it, with its names.
  platform: Platform;
  // The copy a migration is in the middle of, remembered by the database it
  // left: where it went, never its password.
  lastCopy?: LastCopy;
}

export type PlatformName = 'kubernetes' | 'openshift' | 'swarm' | 'compose' | 'docker' | 'binary';

// This gateway's deployment, as its runtime describes it.
export interface Platform {
  name: PlatformName;
  // A Helm release manages it - seen on the pod, or assumed when the pod
  // could not be read.
  helm?: boolean;
  helmAssumed?: boolean;
  release?: string;
  namespace?: string;
  // The Deployment, the Swarm service, the compose service, the container.
  workload?: string;
  // The Swarm stack, or the compose project.
  stack?: string;
  // A compose project's files and directory, and its container.
  files?: string[];
  dir?: string;
  container?: string;
  why?: string;
}

// The last copy into a PostgreSQL server.
export interface LastCopy {
  host: string;
  port: number;
  database: string;
  user: string;
  sslmode?: string;
  // Unix seconds.
  at: number;
  tables: number;
  rows: number;
  by?: string;
}

export type DatabaseKind = 'sqlite' | 'postgres';

// A PostgreSQL server to copy into, one field each: assembled into a URL by
// the gateway, where a password holding an @ is escaped properly.
export interface DatabaseTarget {
  host: string;
  port: number;
  database: string;
  user: string;
  password: string;
  sslmode: string;
}

// A PostgreSQL server, as it answered a test.
export interface DatabaseProbe {
  version: string;
  // The SSL mode that connected.
  sslmode: string;
  ssl: boolean;
  empty: boolean;
  schema: number;
  canCreate: boolean;
}

// One account linked to an authority, as it last described it.
export interface LinkedPerson {
  providerId: string;
  externalId: string;
  userId: string;
  username: string;
  fullname?: string;
  groups?: string[];
  createdAt: number;
  lastSeenAt?: number;
}

// What a directory says about one person.
export interface DirectoryPerson {
  subject: string;
  username: string;
  email?: string;
  fullname?: string;
  groups: string[];
}

// A database copied into a PostgreSQL server: where, and every table counted
// on both sides.
export interface DatabaseCopy {
  target: string;
  tables: { table: string; source: number; target: number }[];
  rows: number;
}

// One object an import would touch.
export interface ConfigChange {
  kind: 'route' | 'role' | 'authProvider' | 'oidcClient' | 'theme' | 'setting' | 'mailRelay' | 'tenant' | 'group';
  id?: string;
  label: string;
  action: 'add' | 'update' | 'same' | 'remove';
  // What moved inside an updated object (a comparison, an import's setting).
  fields?: string[];
}

// A ${name} the file points at that this vault does not hold. The import creates
// it EMPTY rather than refusing, so the hole is visible instead of being
// discovered in production.
export interface ConfigMissingRef {
  name: string;
  kind: 'value' | 'secret';
  scope: string;
  used?: string[];
}

export interface ConfigPlan {
  changes: ConfigChange[];
  missing: ConfigMissingRef[];
  // The media the document names and the import did not receive: a spec or
  // the files of a route, which a plain YAML never carries.
  missingFiles?: { kind: string; route: string; name: string }[];
  prune: boolean;
  // What the community image leaves out of the document: its Enterprise parts.
  notApplied?: string[];
  // What the routes ask of the OIDC clients that the import could not settle:
  // a client kept because a route still uses it, or one nobody declares.
  unbound?: string[];
  // The lines kept out of an apply: what the gateway held stayed for them.
  kept?: ConfigChange[];
}

// ── composing one configuration from two (CFG-08) ────────────────────────────

// One side of a composition: what runs, a saved configuration, a restore
// point, a git location, or a file: its text, or a package in base64.
export interface ComposeSource {
  source: 'running' | 'configuration' | 'point' | 'remote' | 'file';
  id?: string;
  document?: string;
  package?: string;
}

// One choice of the recipe. A path is kind:id (the object whole), kind:id/a.b
// (a field), kind:id/a.b[element] (one element of a list, named by its value
// or its canonical JSON), setting:key/..., or mailRelay/field.
export interface ComposePick {
  path: string;
  // left, right, none (out of the result) or unset (a field cleared).
  from?: 'left' | 'right' | 'none' | 'unset';
  // add or drop, for one element of a list.
  op?: 'add' | 'drop';
  // The element keys of a list in the wanted order.
  order?: string[];
}

// A right object that IS a left object under another id: the left id is kept.
export interface ComposePair {
  kind: string;
  left: string;
  right: string;
}

// The recipe with its two sources: what is sent at each click, and what an
// agent can replay.
export interface ComposeBody {
  left: ComposeSource;
  right: ComposeSource;
  pairs?: ComposePair[];
  picks?: ComposePick[];
  // What Save and Push call the result; the location Push goes to; 'zip' for
  // the package.
  name?: string;
  remoteId?: string;
  // The revision the right side was read at: a push names it, and is refused
  // if the location moved since.
  remoteRev?: string;
  format?: 'yaml' | 'zip';
  // For save: refresh the configuration that already carries the name.
  replace?: boolean;
}

export interface ComposeReport {
  // What the composition added by itself: named by an object in the result
  // and not in it otherwise, taken from the side that has it.
  pulled: { kind: string; id: string; by: string[]; from: 'left' | 'right'; hard?: boolean }[];
  // A reference nothing in the result declares; hard = the store would refuse.
  missing: { kind: string; key: string; by: string[]; via: string; hard: boolean; leftOut?: boolean }[];
  // Paths of the recipe that resolve nowhere.
  unresolved: string[];
  // A left-only and a right-only object of the same kind and name.
  pairs: { kind: string; left: string; right: string; label: string }[];
}

// A document as the compose screen reads it: the sections, each a list of
// objects (settings a map of them, the relay one object), pictures out,
// defaults and stamps dropped.
export type ComposeDocument = Record<string, unknown>;

export interface ComposeLeaves {
  // The vault entries it names: their values never travel.
  refs: string[];
  // The secrets held in clear on this gateway, which a document never carries.
  literals: { holder: string; id?: string; label: string; field: string }[];
  // Whether it has images: a plain file loses them, a package carries them.
  images: boolean;
}

export interface ComposeAnswer {
  left: ComposeDocument;
  right: ComposeDocument;
  result: ComposeDocument;
  leftName: string;
  rightName: string;
  // The object-level comparison of the two sides.
  changes: ConfigChange[];
  report: ComposeReport;
  // Which routes carry a deposited spec and files, per side and in the
  // result: they ride beside the document, never in it.
  // What rides beside each route, per side: its spec and files, with their
  // content's hashes so a rewritten file shows.
  media: Record<'left' | 'right' | 'result', Record<string, { spec?: boolean; files?: number; specSum?: string; fileSums?: Record<string, string> }>>;
  // What the result does not carry once on a filesystem.
  leaves: ComposeLeaves;
  // The revision the right side was read at, when it is a git location.
  rightRev?: string;
  // What applying the result would do to this gateway, or why it cannot be said.
  plan?: ConfigPlan;
  planError?: string;
}

// What an encrypted vault import did. Names only: this answers about secrets,
// so it says what happened to them and never what they are.
export interface VaultImportReport {
  created: string[];
  filled: string[];
  replaced: string[];
  unchanged: string[];
  // Already hold a different value, and were LEFT ALONE.
  conflicts: string[];
  // Belong to a scope the caller does not administer, or to an unknown tenant.
  skipped: string[];
}

// One algorithm's public signing key, as shown in the signing-keys dialog.
export interface SigningKey {
  algorithm: string;
  kid: string;
  publicPem: string;
}

// The gateway's identity signing keys: where the JWKS is served and the public
// key per algorithm for backends that prefer a static key.
// One certificate of a trusted authority's bundle.
export interface AuthorityCert {
  subject: string;
  issuer: string;
  notAfter: number;
  isCa: boolean;
  fingerprint: string;
}

// An authority the gateway trusts when it calls an upstream in HTTPS: its
// PEM, and what that PEM holds.
export interface TrustedAuthority {
  id: string;
  name: string;
  pem: string;
  // Where it was taken from when the cluster published it ("clusterissuer/
  // company-ca", "openshift/service-ca"); absent when imported by hand.
  source?: string;
  createdAt: number;
  updatedAt: number;
  certificates: AuthorityCert[];
}

// An authority the cluster publishes (SSL-09), found by the gateway: a file
// Kubernetes or OpenShift mounts, a cert-manager issuer, a trust-manager
// Bundle. An issuer's certificates are learnt only when it is taken.
export interface PlatformAuthority {
  ref: string;
  source: 'openshift' | 'cert-manager' | 'trust-manager' | 'cluster';
  name: string;
  ready: boolean;
  why?: string;
  certificates: AuthorityCert[];
  // What it signs here, indicative: the routes in https whose upstream it
  // signed (refused: the gateway turns them away today), and the services the
  // platform records it signed.
  signs: { kind: 'route' | 'service'; name: string; routeId?: string; refused?: boolean; names?: string[] }[];
  // It signs a route refused today: picked in advance.
  preselect?: boolean;
}

// A route in http whose service answers in https, with a certificate the
// gateway now accepts, at `to`.
export interface HttpsSwitch {
  routeId: string;
  name: string;
  from: string;
  to: string;
}

export interface PlatformAuthorities {
  // False where there is no cluster to ask: no search is offered.
  kubernetes: boolean;
  found: PlatformAuthority[];
  // Why a source offers nothing: absent, or not granted by the chart.
  notes: { source: string; why: string; absent?: boolean }[];
  // The routes in https refused today whose certificate comes from an
  // authority the cluster does not publish: to import by hand.
  unmatched: { routeId: string; name: string; why: string }[];
}

export interface SigningKeys {
  jwksPath: string;
  // The discovery document beside it, which names the issuer and the JWKS.
  discoveryPath: string;
  // The internal plane's port, where both live.
  internalPort: string;
  // The internal plane as the runtime names it (a Kubernetes Service's FQDN,
  // a Swarm or compose service); absent when no runtime could be asked.
  internalOrigin?: string;
  // The "iss" of every token Meerkat signs: one of issuers, or "meerkat"
  // while the application plane has no public name.
  issuer: string;
  // What it may be: the application plane's public addresses, declared in
  // Domains & TLS. Empty until one is declared.
  issuers: string[];
  keys: SigningKey[];
  // The OpenID provider's discovery document under the issuer, for an
  // application; absent while the issuer is not an address.
  publicDiscovery?: string;
}

export interface Route {
  id: string;
  name: string;
  // The revision this route was READ at. Sent back on save so the server can
  // refuse a write built on a version somebody else has replaced - a screen
  // opened five minutes ago carries over the blocks it does not edit, and
  // without this it carries over the copy it loaded, over whatever was written
  // since. Absent on a route being created.
  rev?: number;
  order: number;
  enabled: boolean;
  // The route's base security (RBAC-06): unified rule (authenticated + users +
  // roles, OR-combined). Empty = delegated to the upstream. Edited in the
  // route's Security section and as the "whole route" default of endpoint-security.
  access: Access;
  // A route is always a service; isUi unlocks the UI extras on top.
  isUi: boolean;
  // Whether this gateway reports on what this route answers (OBS-04). Three
  // states: absent is "not said", which reads as traced; false takes the route
  // out of the telemetry altogether.
  telemetry?: boolean;
  // The journey starts IN THE PAGE rather than at the gateway: the
  // OpenTelemetry bundle is injected into this route's pages. UI routes only,
  // and off unless somebody asked - it injects code into an application.
  telemetryUi?: boolean;
  // This route's own value of the audit attribute; absent follows the
  // installation's template.
  auditStream?: string;
  // Why the RUNNING gateway is not serving it, or absent. Read-only, filled by
  // the server: a route that does not compile is left out rather than taking
  // the whole table down, and this is where it says so.
  problem?: string;
  upstream: string;
  predicates: Spec[];
  filters: Spec[];
  api?: RouteAPIOptions;
  ui?: RouteUIOptions;
  identity?: IdentityForward;
  locales?: LocalesConfig;
  // How long this upstream may take (ROUTE-07), as ISO-8601 durations chosen
  // from a list. Absent means the installation's defaults.
  timeouts?: { connect?: string; response?: string };
  // When to stop calling an upstream that stopped answering (ROUTE-09). Off
  // unless somebody turned it on.
  breaker?: { enabled?: boolean; trip?: number; cool?: string };
  // How much this route may carry (ROUTE-08). Several bounds at once, each
  // keyed on something different, all true together.
  limits?: RateLimit[];
}

// Whether a route is actually answering (SVC-04), as the gateway knows it -
// from watching real answers, not from a prober of its own. Per node: it is
// the gateway that was asked which replies.
// The gateway's own log (OBS-03): the last lines the node that answered
// wrote, structured whatever its output format.
export type LogLevel = 'debug' | 'info' | 'warn' | 'error';

export interface LogEntry {
  seq: number;
  time: string;
  level: LogLevel;
  message: string;
  traceId?: string;
  attrs?: Record<string, unknown>;
}

export interface LogLevelState {
  level: LogLevel;
  // The level the gateway started with, and when `level` goes back to it.
  startup: LogLevel;
  until?: string;
}

export interface LogsAnswer extends LogLevelState {
  // Which gateway answered: the lines are its own.
  node: string;
  last: number;
  entries: LogEntry[];
}

export interface RouteHealth {
  state: 'closed' | 'open' | 'probe';
  // Whether a breaker is armed. A route with none can still be failing, and
  // showing the same thing for "healthy" and "nobody is watching" would be
  // worse than showing nothing.
  armed: boolean;
  failures?: number;
  lastStatus?: number;
  lastError?: string;
  lastAt?: number;
  lastOkAt?: number;
  // Whether the service behind the route is there: from the runtime's replica
  // count when it counts the service (degraded when some replicas are ready,
  // not all), a TCP connect otherwise, and down whenever the circuit is open.
  // Absent while unknown, and for a route with no upstream.
  // One per rate limit of the route, in their order.
  limits?: LimitHealth[];
  target?: 'up' | 'degraded' | 'down';
  targetWhy?: string;
  targetAt?: number;
  // The runtime's count and the images its replicas run, for a service it
  // counts. Never for an external host.
  replicas?: Replicas;
  // A developer's machine answers for the target (plug): who, and since when
  // (unix seconds). It is then not connected to at all.
  served?: ServedBy;
}

export interface ServedBy {
  who?: string;
  since?: number;
}

export interface Replicas {
  ready: number;
  wanted: number;
  source: string;
  // One per distinct image, most replicas first: two is a rollout.
  images?: RuntimeImage[];
}

export interface RuntimeImage {
  ref: string;
  tag?: string;
  digest?: string;
  count: number;
  ready: number;
}

export interface Param {
  name: string;
  kind: 'string' | 'stringList' | 'int' | 'bool';
  required?: boolean;
  default?: unknown;
  doc?: string;
  // What the field starts on when the brick is ADDED. A starting point, not a
  // default: the server applies none of them, so a required argument stays
  // required and the value is visible rather than assumed.
  initial?: unknown;
  // A closed set of accepted values: the console offers the list, the server
  // checks against the same one.
  options?: string[];
}

// The norm or the page a brick's explanation ends on - a link rather than a
// paragraph paraphrasing a specification.
export interface BrickRef {
  label: string;
  url: string;
}

export interface CatalogEntry {
  kind: 'predicate' | 'filter';
  type: string;
  // The long form, shown on the brick once it is POSED (the short doc is what
  // one reads to pick it from the palette). Absent when the short line says
  // everything there is to say.
  details?: string;
  ref?: BrickRef;
  phase?: 'request' | 'response' | 'terminal';
  doc: string;
  params: Param[];
}

// Route probe (ROUTE-15): a fictional request replayed through the LIVE
// routing table: matching only, no upstream is ever contacted.
export interface RouteProbeRequest {
  method?: string;
  path?: string;
  query?: Record<string, string>;
  host?: string;
  headers?: Record<string, string>;
  cookies?: Record<string, string>;
  remoteAddr?: string;
  // Pins the clock for the time predicates (RFC3339; absent = now).
  at?: string;
  // Canary draw in [0,1) for weight predicates.
  lottery?: number;
}

// One predicate's answer about the probed request.
export interface RouteProbeVerdict {
  type: string;
  args?: Record<string, unknown>;
  matched: boolean;
}

// One route's answer, in snapshot order (first match wins).
export interface RouteProbeStep {
  routeId: string;
  name: string;
  matched: boolean;
  predicates: RouteProbeVerdict[];
  // The route's SECURITY, which takes part in choosing it: a caller it turns
  // away falls through to the next route matching the same paths.
  rule: boolean;
  ruleReason?: string;
}

// Who the probe pretends to be. A route's rule is part of the match, so the
// same request lands elsewhere depending on who asks. Empty = anonymous.
export interface RouteProbeAs {
  username?: string;
  tenantId?: string;
  roles?: string[];
  memberships?: string[];
  signedIn?: boolean;
}

export interface RouteProbeResult {
  request: RouteProbeRequest;
  steps: RouteProbeStep[];
  winnerId?: string;
  winnerName?: string;
  targetId?: string;
  outcome: 'match' | 'intercepted' | 'missed' | 'none';
}

// Identity - mirrors the Go types (store.User, store.Tenant, store.Member).
// Superpowers (root/dev/tenantCreator) are cross-cutting user flags;
// tenant administration is either tenant ownership (Tenant.ownerId) or the
// ADMIN membership type - ownership is decoupled from membership (TENANT-02).
export interface User {
  id: string;
  // The revision the gateway holds: sent back with a write, which is refused
  // when the account moved since it was read.
  rev?: number;
  username: string;
  fullname: string;
  email: string;
  enabled: boolean;
  root: boolean;
  dev: boolean;
  tenantCreator: boolean;
  // Split administration (RBAC-05): routing plane vs application identity.
  infraAdmin: boolean;
  appAdmin: boolean;
  locale: string;
  timezone: string;
  // ISO 4217 code ('EUR'), '' for none: chosen on the profile when Infra >
  // Model switches the currency on (AccountPreferences).
  currency?: string;
  // Per-user second-factor policy (MFA-04): '' inherits the global setting,
  // 'true'/'false' force it for this user.
  mfaRequired: string;
  createdAt: number;
  updatedAt: number;
  lastConnectionAt: number;
  // Read-only: whether a LOCAL password exists at all. An account born at an
  // authority has none, so there is nothing to reset - only one to set.
  hasPassword?: boolean;
  // The account owes a password change at its next sign-in: set by an admin,
  // by a reset, or by the expiry rule (AUTH-10). Cleared when they change it.
  mustChangePassword?: boolean;
  // The custom identity fields' values, by name (Infra > Model defines them).
  fields?: Record<string, string>;
  // The validity window, unix seconds, 0 or absent = no bound on that side.
  // Days, not instants: valid until the 31st works all of the 31st.
  validFrom?: number;
  validUntil?: number;
  // The account's own working hours (TENANT-04, Enterprise): set, they replace
  // the gateway's and the organisation's, a membership's own replacing them in
  // turn; inherited means none of its own. Root is never held to one.
  businessAccess?: BusinessAccess;
}

// One completed sign-in, as the gateway records it (method: password | totp |
// passkey; country is best-effort from a fronting CDN's geo header).
export interface LoginEvent {
  id: string;
  method: string;
  label: string;
  ip: string;
  // The proxy the address was believed from, when it is not the address
  // itself ("203.0.113.5 via 10.42.0.15").
  peer?: string;
  country: string;
  at: number;
  // The tenant the session entered, when it entered one. A line whose method
  // is 'tenant' is a switch into it, not a sign-in.
  tenantId?: string;
  tenantName?: string;
}

// A phone or tablet paired with an account through the companion app
// (Enterprise), in the tenant its session was in.
export interface PairedPhone {
  id: string;
  tenantId?: string;
  platform: string; // ios | android
  format: string; // phone | tablet
  name: string;
  model?: string;
  appVersion?: string;
  state: string; // pending | active
  createdAt: number;
  confirmedAt?: number;
  seenAt?: number;
  notifications: boolean;
  approves: boolean;
  // Paired through a phone test address (MOBILE-08): the address it used,
  // and once that address is closed, when (RFC 3339). The pairing stays.
  testAddress?: string;
  testClosedAt?: string;
}

function pairingsBase(userId: string, tenantId: string): string {
  const user = encodeURIComponent(userId);
  return tenantId
    ? `/api/tenants/${encodeURIComponent(tenantId)}/members/${user}/pairings`
    : `/api/users/${user}/pairings`;
}

// One allowed window on one weekday (1=Monday ... 7=Sunday). Hours are
// wall-clock in the timezone; the server evaluates in UTC. A day may appear
// several times (split days); an absent day is closed.
export interface DayRange {
  day: number;
  from: string;
  to: string;
}

export interface BusinessAccess {
  inherited: boolean;
  timezone?: string;
  days?: DayRange[];
  dateFrom?: string;
  dateTo?: string;
}

export interface Tenant {
  id: string;
  name: string;
  description: string;
  enabled: boolean;
  businessAccess: BusinessAccess;
  sessionTTL: string;
  // Group mode (RBAC-03), a per-tenant call: '' defaults to cumulative,
  // MULTIPLE cumulates every group's roles, SINGLE makes the member pick one.
  groupMode: string;
  // Whoever is signed in under it opens only the routes whose access names
  // it. Root or an app-admin only.
  restricted?: boolean;
  // The organisation's own fields' values (MODEL-03), by name. Written by root
  // or an app-admin only: the services behind the gateway trust them.
  fields?: Record<string, string>;
  // The fields this tenant defines for itself, and their values: written by
  // its own administrators, sent on every route that forwards the identity
  // (Enterprise, several tenants). Left out of a save, they are kept.
  ownFields?: UserFieldDef[];
  ownValues?: Record<string, string>;
  // The fields it defines for each member, filled on the membership.
  memberFields?: UserFieldDef[];
  // Audit: who created the tenant (id + display names, the latter GET-only).
  createdBy: string;
  // The current owner (TENANT-02): always set, transferable in the Danger zone,
  // and INDEPENDENT of membership - an owner need not be a member. ownerName is
  // display-only (GET-computed).
  ownerId: string;
  createdByName?: string;
  ownerName?: string;
  createdAt: number;
  updatedAt: number;
}

// Ownership is no longer a membership type (Tenant.ownerId) - memberships are
// ADMIN (administer) or USER (belong).
export type MemberType = 'ADMIN' | 'USER';

export interface Membership {
  userId: string;
  tenantId: string;
  type: MemberType;
  enabled: boolean;
  businessAccess: BusinessAccess;
  sessionTTL: string;
  // Values of the tenant's memberFields; left out, a save keeps them.
  fields?: Record<string, string>;
  createdAt?: number;
  updatedAt?: number;
}

export interface Member extends Membership {
  username: string;
  fullname: string;
  email: string;
  lastConnectionAt: number;
  // The account's own working hours (TENANT-04): what the member's inherited
  // hours fall back on before the organisation's.
  accountHours?: BusinessAccess;
}

export interface UserTenant {
  tenantId: string;
  tenantName: string;
  type: MemberType;
  enabled: boolean;
}

// A role in the GLOBAL catalogue (RBAC-01) - hierarchical, created at the
// application level.
//
// THE NAME IS THE IDENTITY. There is no id beside it: an access rule names
// roles by name, a JWT carries names, and a generated id only made a
// configuration document unreadable and incomparable between installations.
export interface Role {
  name: string;
  description: string;
  // The role ABOVE, by name. "" for a top-level role.
  parent: string;
  tags: string[];
  system: boolean;
  createdAt: number;
  updatedAt: number;
  // Carried back on a save so a write built on a version somebody has replaced
  // is refused.
  rev?: number;
  // What uses it: the routes and schedules whose rules name it, read off the
  // configuration by the gateway. Never written - a save ignores it.
  usedBy?: RoleUse[];
}

export interface RoleUse {
  kind: 'route' | 'schedule';
  id: string;
  name: string;
}

// A per-tenant group (RBAC-02): a named bundle of catalogue roles, managed by
// the tenant admin.
export interface Group {
  id: string;
  tenantId: string;
  name: string;
  description: string;
  // The catalogue roles it grants, BY NAME.
  roles: string[];
  // Its own working hours (TENANT-04, Enterprise), held only when its
  // organisation is in exclusive mode; inherited means none of its own.
  businessAccess?: BusinessAccess;
  createdAt: number;
  updatedAt: number;
}

export interface Me {
  user: User;
  tenants: UserTenant[];
  // True when the user administers at least one tenant - as its owner (even
  // without a membership) or an ADMIN member. Drives the tenant-admin role CSS.
  tenantAdmin?: boolean;
  // What this installation is, for the fallback path: normally the gateway has
  // already stamped both on <body> before Angular started.
  tenancy?: 'single' | 'multi';
  primaryTenant?: string;
}

// One saved configuration (CFG-01/02). `document` is the portable file itself
// and only travels on the detail call - the console shows it and downloads it,
// it never parses it.
export interface SavedConfiguration {
  id: string;
  name: string;
  description?: string;
  document?: string;
  active: boolean;
  createdAt: number;
  updatedAt: number;
  // What is inside, counted: three configurations named after customers say
  // nothing about what separates them.
  contents?: ConfigSection[];
  // The git location this one came from and goes back to (CFG-07), and the
  // revision it last met there. Remembered rather than asked for at every pull
  // and push: without it, "has the repository moved since this was read?" has
  // no answer, and a push is one wrong choice in a dialog away from another
  // customer's directory.
  remoteId?: string;
  remoteRev?: string;
  remoteAt?: number;
}

// One named git location (CFG-07): a repository, a branch, and a directory
// inside it. The directory is what lets several of these share one repository,
// one per customer platform, and what makes a location name exactly one
// configuration.
//
// `tokenRef` is a vault reference (${name}), never a token: a reference is
// public, a literal never is.
export interface ConfigRemote {
  id: string;
  name: string;
  // The forge picked when it was set up, '' for one from before the choice.
  provider?: string;
  url: string;
  branch: string;
  dir: string;
  tokenRef?: string;
  // The HTTP basic username beside the token, "" for the forge's default.
  // GitHub ignores it, GitLab wants oauth2, Bitbucket refuses anything but
  // x-token-auth - and all three report a wrong one as an authentication
  // failure, which is why it is a field.
  tokenUser?: string;
  authorName?: string;
  authorEmail?: string;
  createdAt: number;
  updatedAt: number;
  // The configurations bound to it, so deleting one can say what it unbinds.
  bound?: string[];
}

// What a forge wants, served by the gateway so that the form says it before
// anybody clicks Check (and so the server's own refusal says the same thing).
export interface ConfigForge {
  id: string;
  name: string;
  hosts?: string[];
  user: string;
  userFixed?: boolean;
  needs: string;
  create?: string;
  note?: string;
  // What the form is built from: its own host (editable for a self-hosted
  // kind), what is typed after it, and how the token is made - create may
  // carry {host} and {path}.
  host?: string;
  hostEditable?: boolean;
  path?: string;
  steps?: string[];
}

// The answer of a location's check: whether it answers, and whether it already
// holds a configuration. A failure is one sentence, written by whoever knows
// why - and when the credential was the problem, that sentence already carries
// what the forge wants.
export interface ConfigRemoteCheck {
  ok: boolean;
  holds?: boolean;
  revision?: string;
  error?: string;
}

// One moment of the gateway's configuration (CFG-06). Nobody asks for a point
// and nobody names one - it has an hour, an author, and the words the audit
// trail used for the change that produced it.
export interface RestorePoint {
  id: string;
  at: number;
  actorId?: string;
  actorName?: string;
  label?: string;
  digest: string;
  // The saved configuration whose document is byte for byte this one: how the
  // tape shows where a name was taken.
  savedAs?: string;
  // The LATEST point holding what the gateway serves: where it is now.
  current?: boolean;
  // ANY point holding it - a state the gateway is already in, so going back to
  // it would change nothing.
  live?: boolean;
  // When this exact state was FIRST recorded, if this is not the first time.
  // Going back produces one by definition, and two identical lines with
  // nothing to tell them apart is what makes a tape look broken.
  sameAs?: number;
}

// What the edition screen reads, and what the fallback path uses to stamp
// <body> when no server stamp did.
//
// ONE boolean, not a feature list: Meerkat is sold per production instance, so
// the only question is which image is running. The `features`/`known` arrays
// that used to be here outlived the registry they came from - the server
// stopped sending them, `applyEdition` kept iterating `e.known`, and every
// Enterprise control stayed dimmed on the Enterprise image because the class
// it waited for (`ee-multi-tenant`) had no one left to write it.
// A custom identity field's definition (Infra > Model). The values live on an
// account; this is the shape a form asks for and a route may forward.
// 'multichoice' holds several of its choices as one line, "FR,ES", in the
// list's order; 'list' holds values typed freely, the same way, in the order
// typed.
export type UserFieldKind = 'text' | 'number' | 'date' | 'choice' | 'multichoice' | 'list' | 'bool';

// One of the other addresses of an account, and whether the person proved it
// is theirs (confirmed) or an administrator typed it and nobody has yet.
export interface OtherEmail {
  email: string;
  confirmed: boolean;
}

export interface UserFieldDef {
  name: string;
  label?: string;
  kind: UserFieldKind;
  choices?: string[];
}

// The preferences an account carries (Infra > Model): one switch each. On,
// the person chooses the value on their profile, and routes forward it.
export interface AccountPreferences {
  timezone: boolean;
  currency: boolean;
}

// A new account, and how its owner gets in (AUTH-25): the one-time password,
// or the invitation mailed to email.
export interface CreatedUser {
  user: User;
  password?: string;
  invited?: boolean;
  email?: string;
  validHours?: number;
}

// A password reset: the one-time password, or the link mailed to email.
export interface PasswordReset {
  password?: string;
  sent?: boolean;
  email?: string;
  validHours?: number;
}

// One release ahead of this gateway, and what installing it would do.
export interface UpdateRelease {
  version: string;
  built?: string;
  migrates?: boolean;
  notes?: string;
  outOfLicense?: boolean;
}

// The gateways serving this installation, as each describes itself, the
// database they share and what the license says of their number.
export interface InfraInstance {
  id: string;
  host: string;
  version: string;
  started: string;
  ready: boolean;
  reason?: string;
  self?: boolean;
}

export interface InfraService {
  address: string;
  routes: { id: string; name: string }[];
  ui: boolean;
  state: 'up' | 'degraded' | 'down' | 'unknown';
  why?: string;
  at?: number;
  ready?: number;
  wanted?: number;
  // A developer's machine answers for it (plug).
  served?: ServedBy;
}

export interface Infrastructure {
  instances: InfraInstance[];
  services: InfraService[];
  versions: string[];
  database: { kind: 'embedded' | 'postgres'; location: string; schema?: number };
  synced: boolean;
  enterprise: boolean;
  plan?: string;
  covers?: number;
  over?: { since: string; noticeAt: string };
}

// What the update check found (CONSOLE-16).
export interface Updates {
  enabled: boolean;
  checkedAt?: string;
  error?: string;
  releases: UpdateRelease[];
  licenseUntil?: string;
}

export interface Edition {
  enterprise: boolean;
  // Where the applications answer - never the console's own origin.
  dataOrigin: string;
  // The internal plane's port: where the services behind the gateway reach
  // the JWKS and the scheduler's API, inside the cluster.
  internalPort: string;
  // The same plane as the runtime names it; absent when it could not tell.
  internalOrigin?: string;
  // Every name the runtime resolves to it, the advertised one first.
  internalNames?: string[];
  // Which runtime named it: kubernetes, openshift, swarm, compose, docker.
  internalSource?: string;
  tenancy: 'single' | 'multi';
  primaryTenant: string;
  hiddenTenants: number;
  tenancyLocked: boolean;
  tenancyLockWhy?: string;
  // How many saved configurations this image keeps, 0 for no limit.
  configurationCap: number;
  // The Enterprise rows of FEATURES.md (CONSOLE-14).
  features?: { id: string; status: 'done' | 'partial' | 'planned' | 'retired'; edition: string }[];
  // The evaluation image's notice, absent from both shipped images. Not a
  // flag: the sentence itself, which the License screen shows in place of the
  // perpetual-licence wording.
  notice?: string;
  // The verified license in force (Enterprise image only), where it comes
  // from - mounted by the deployment (MEERKAT_LICENSE_FILE) or pasted here -
  // and why the one held is refused.
  license?: License;
  licenseSource?: 'file' | 'console';
  licenseProblem?: string;
  // What goes past the license's ceilings, each said in a sentence.
  licenseOver?: string[];
  // An administrator can mail a person their way in - an invitation, a reset
  // link (AUTH-25) - and, when not, why.
  mailReady?: boolean;
  mailWhy?: string;
}

// How a caller of the internal plane is recognised: by nothing (its token,
// ServiceAccount or address name it when they can), by a Meerkat token, or by
// its pod's ServiceAccount token, which the cluster checks.
export type InternalAccessMode = 'none' | 'token' | 'cluster';

// Who may call the scheduler's API on the internal plane.
export interface InternalAccess {
  mode: InternalAccessMode;
  // The identities let in, in the mode's form; empty is everyone.
  callers: string[];
  // The modes this platform offers: cluster only on Kubernetes.
  modes: InternalAccessMode[];
  // What the gateway runs on, as discovery names it.
  platform: string;
  // Whether this reader may change it.
  editable: boolean;
}

// Application mail (NOTIF-06): the services behind the gateway send e-mail
// through the relay, from the internal plane. 404 on the community image.
export interface AppMail {
  enabled: boolean;
  access: InternalAccess;
  // The bound of one message, bodies and attachments together, in bytes.
  maxBytes: number;
  // A plain address is refused: accounts of this gateway only.
  accountsOnly: boolean;
  // Where the services send, on the internal plane.
  path: string;
  // Whether a relay is configured: without one, nothing leaves.
  relay: boolean;
  tokens: MailToken[];
  minBytes: number;
  limitBytes: number;
}

// The identity API: the services behind the gateway list its accounts and its
// tenants, from the internal plane.
export interface IdentityApi {
  enabled: boolean;
  access: InternalAccess;
  // Where the services read, on the internal plane.
  users: string;
  tenants: string;
}

export interface AppMailWrite {
  enabled: boolean;
  access: { mode: InternalAccessMode; callers: string[] };
  maxBytes: number;
  accountsOnly: boolean;
}

// One theme token an HTML body may carry, and what it is worth now.
export interface MailToken {
  name: string;
  value: string;
  color?: boolean;
}

// One message, as a service writes it.
export interface AppMailMessage {
  to: string[];
  subject: string;
  text?: string;
  html?: string;
  replyTo?: string;
  fromName?: string;
}

// What a mode's list can offer: the workloads, the tokens, the ServiceAccounts.
export interface InternalAccessCandidates {
  mode: InternalAccessMode;
  candidates: string[];
  // Why nothing could be listed: the list stays free to type.
  unavailable?: string;
}

// The notifications (NOTIF-05): three levels decide whether a tenant receives
// them - root (with a switch for the whole gateway), the application admin and
// the tenant admin - and each one can only take away.
export type NotifyLevel = 'root' | 'app-admin' | 'tenant-admin';
// on: allowed by the reader's level and received; off: turned off by it;
// offBelow: allowed by it, turned off below; offAbove: turned off above.
export type NotifyState = 'on' | 'off' | 'offBelow' | 'offAbove';

export interface NotifyTenant {
  id: string;
  name: string;
  state: NotifyState;
  offBy?: NotifyLevel;
  // The first level below the reader's that turned it off, whatever the
  // reader decided: what allowing it again finds.
  belowBy?: NotifyLevel;
  effective: boolean;
}

export interface NotifySettings {
  enabled: boolean;
  // The reader's level; '' for a reader who decides nothing.
  level: 'root' | 'app-admin' | '';
  tenants: NotifyTenant[];
  // One tenant: the screen shows one switch and never names it.
  single: boolean;
  cap: number;
  defaultCap: number;
  access: InternalAccess;
  // Where the services publish, on the internal plane.
  path: string;
  editable: boolean;
  rootEditable: boolean;
  accessEditable: boolean;
}

// One level's decision: the tenants it turns off, allows again, or forces on
// (clearing what the levels below decided). The switch and the cap: root's.
export interface NotifySettingsWrite {
  enabled?: boolean;
  cap?: number;
  off: string[];
  on: string[];
  force: string[];
}

// A tenant's switch, as its administrator sees it.
export interface TenantNotify {
  state: NotifyState;
  offBy?: NotifyLevel;
  effective: boolean;
}

export type NotificationLevel = 'info' | 'success' | 'warning' | 'error';

// One notification a service sent, as the console lists it.
export interface SentNotification {
  id: string;
  tenantId: string;
  sender: string;
  senderVia: string;
  // The id its sender gave it, required. `id` above is the gateway's own,
  // for this console.
  ref: string;
  level: NotificationLevel;
  title: Record<string, string>;
  body: Record<string, string>;
  detailUrl?: string;
  detailRoute?: string;
  // The audience its sender named: roles and members, neither for everyone.
  audienceRoles?: string[];
  audienceUsers?: string[];
  // Where the sender's service is called at each acknowledgement.
  onAck?: { url: string; route?: string };
  // How the reader's browser calls each action, and the JSON it sends.
  actions?: { label: Record<string, string>; url: string; route?: string; method?: string; body?: unknown }[];
  meta?: Record<string, string>;
  mail?: boolean;
  recipients: number;
  reads: number;
  createdAt: number;
  expiresAt: number;
  withdrawnAt?: number;
  // How it ended before its time, withdrawnAt being when: withdrawn, or
  // replaced by a later notification of its sender (replacedBy).
  endedAs?: 'withdrawn' | 'replaced';
  replacedBy?: string;
  // Sent to practise: labelled EXERCISE wherever it shows.
  exercise?: boolean;
  // Asked of its readers: one acknowledgement closes it (single), or every
  // reader's (all). How many gave theirs, when it was closed, and by whom
  // when one closed it for everyone.
  ack?: NotificationAck;
  ackCompleteAt?: number;
  acknowledged: number;
  ackBy?: { id: string; username: string; name?: string };
  // Where it shows: web, mobile or both. Sent on the mobile channel, the
  // phone's link and its pushes to the paired phones counted by state.
  channels?: ('web' | 'mobile')[];
  mobileUrl?: string;
  pushes?: Partial<Record<PushState, number>>;
}

// The states of one push to a paired phone, in the order they are shown.
export const PUSH_STATES = ['accepted', 'pending', 'sending', 'gone', 'failed', 'cancelled'] as const;
export type PushState = (typeof PUSH_STATES)[number];

export type NotificationAck = 'single' | 'all';

// A route a notification's link may lead to, named the way a service names
// it: the service, and the path that service starts at.
export interface NotifyRoute {
  route: string;
  name: string;
  ui: boolean;
  service: string;
  base?: string;
  // The public address base leads to.
  public?: string;
  // Why an action, or a detail, leading here would be refused.
  problem?: string;
  detailProblem?: string;
}

// What a notification to one tenant may name, for the builder on its page.
export interface NotifyCompose {
  tenant: string;
  levels: NotificationLevel[];
  roles: { name: string; description?: string }[];
  members: { username: string; fullname?: string }[];
  routes: NotifyRoute[];
  mail: boolean;
  // The notification can also go to the paired phones now; why not, when not.
  mobile: boolean;
  mobileOff?: string;
  maxActions: number;
  path: string;
}

// What a publication answers.
export interface NotifyPublished {
  id: string;
  recipients: number;
  // Paired phones it is pushed to.
  devices?: number;
  existing?: boolean;
}

// One recipient of a notification: who was told, and when they read it.
export interface NotificationReader {
  userId: string;
  username: string;
  fullname?: string;
  readAt?: number;
  hiddenAt?: number;
  ackedAt?: number;
  // This reader's mail, when one was asked: pending, sending, accepted (by
  // the relay), failed (with the relay's code), unknown, cancelled or
  // noaddress.
  mail?: 'pending' | 'sending' | 'accepted' | 'failed' | 'unknown' | 'cancelled' | 'noaddress';
  mailCode?: number;
}

// What the License screen shows of a license: never the file itself.
export interface License {
  id?: string;
  licensee: string;
  plan?: string;
  // Its ceilings, absent for none.
  tenants?: number;
  instances?: number;
  issuedAt: string;
  updatesUntil: string;
  // Whether this build falls within the updates paid for; absent on a build
  // with no date.
  covered?: boolean;
  // This gateway does not honour it, and licenseOver says why: it is an
  // evaluation until that changes.
  lapsed?: boolean;
  // The date ends the license itself: a test license.
  ends?: boolean;
}

// One field's before/after inside an audit event (from/to are the decoded JSON
// values - string, number, boolean, or a nested object/array).
export interface AuditChange {
  field: string;
  from: unknown;
  to: unknown;
}

// One recorded administrative mutation (the audit trail): who (actor), what
// (action + target), and the field-level diff.
export interface AuditEvent {
  id: string;
  at: number;
  actorId: string;
  actorName?: string;
  // The control-plane token that acted, when one did (MCP-03): an agent holds
  // a token minted on somebody's account, so the account alone would read as
  // if that person had done it by hand.
  actorToken?: string;
  action: string;
  target: string;
  targetId?: string;
  targetName?: string;
  tenantId?: string;
  // The organisation's current name, joined on read.
  tenantName?: string;
  changes?: AuditChange[];
  detail?: string;
  // The address the gateway resolved, on the security half (a sign-in, a
  // refusal, a factor added). Absent on a change.
  ip?: string;
  // The TCP peer when it is not ip: the proxy whose X-Forwarded-For named it.
  peer?: string;
  // On an audited call of the data plane (target 'endpoint', AUD-04).
  data?: EndpointCall;
}

// One audited call: the operation, what was asked and answered, and what the
// operation names.
export interface EndpointCall {
  route: string;
  method: string;
  operation: string;
  path: string;
  status: number;
  traceId?: string;
  roles?: string[];
  fields?: Record<string, string>;
  // The caller's custom fields and their tenant's, a list for a multiple choice.
  user?: Record<string, string | string[]>;
  tenant?: Record<string, string | string[]>;
  // The JSON request body, masked fields replaced.
  body?: string;
  bodyOmitted?: string;
}

export interface AuditSettings {
  retentionDays: number;
  choices: number[];
  endpointRetentionDays: number;
  endpointChoices: number[];
  // Calls a full queue had to drop since the gateway started.
  endpointDropped: number;
}

// The two halves of the trail: what was changed, and who got in and how.
export type AuditKind = 'admin' | 'security';

// One live session, as the Sessions screen lists it (CONSOLE-08).
export interface LiveSession {
  id: string;
  userId: string;
  username: string;
  plane: 'data' | 'admin';
  tenantId?: string;
  tenantName?: string;
  createdAt: number;
  expiresAt: number;
  ip?: string;
  agent?: string;
  label?: string;
  pending?: string;
  // The caller's own console session: it is signed out from the menu, not here.
  current?: boolean;
}

// Filters for the audit trail (all optional). since/until are unix seconds.
export interface AuditQuery {
  kind?: AuditKind;
  actor?: string;
  target?: string;
  // Every target kind but this one: 'account' is the console's own trail.
  notTarget?: string;
  targetId?: string;
  since?: number;
  until?: number;
  limit?: number;
}

// One captured console line inside an issue report.
export interface IssueConsoleEntry {
  level: string;
  at?: string;
  text: string;
}

// One team note on an issue.
export interface IssueComment {
  id: string;
  authorId?: string;
  author?: string;
  at: number;
  text: string;
}

export type IssueStatus = 'open' | 'in-progress' | 'closed';

// One user-filed report from the injected user-button panel (ISSUE-01): the
// description plus the context captured with it. Lists come back light -
// console/comments ride on the detail read only, the screenshot streams from
// its own endpoint (hasScreenshot tells whether to ask).
export interface Issue {
  id: string;
  createdAt: number;
  updatedAt: number;
  reporterId?: string;
  reporterName?: string;
  tenantId?: string;
  tenantName?: string;
  status: IssueStatus;
  description: string;
  url?: string;
  userAgent?: string;
  viewport?: string;
  screen?: string;
  dpr?: number;
  language?: string;
  console?: IssueConsoleEntry[];
  comments?: IssueComment[];
  hasScreenshot: boolean;
}

// A control-plane API token as listed (never carries the secret out).
// A control-plane token's perimeter (MCP-02). It can only ever TAKE AWAY: the
// token acts with its owner's capabilities, and "readonly" rogne them. This is
// what makes handing one to an agent survivable, and it is checked on the
// server for the whole control plane - the REST API and the agent endpoint
// alike, since the same token opens both.
// The narrowest first, which is also the order a form offers them in.
// `schedules` opens the scheduled calls and nothing else: a service's
// credential sits in a deployment manifest, often another team's repository,
// and a read-only token there would hand whoever finds it the whole
// configuration.
export type TokenScope = 'schedules' | 'notifications' | 'mail' | 'identity' | 'readonly' | 'full';

// The second axis: what a token may act ON. It MASKS its owner's capabilities
// rather than adding a rights model of its own - a gateway token minted by

export interface AdminToken {
  id: string;
  name: string;
  prefix: string;
  scope: TokenScope;
  // Comma-separated CIDR ranges, empty for anywhere. Judged on the TCP peer,
  // so it only means something when agents reach the port directly.
  fromCidrs?: string;
  // The registered agent this token was issued to (MCP-07), empty for one
  // minted by hand. A token with one is a CONNECTION, listed and cut off under
  // MCP rather than here.
  clientId?: string;
  clientName?: string;
  enabled: boolean;
  createdAt: number;
  expiresAt: number; // 0 = never
  lastUsedAt: number;
}

// An account's token for the APPLICATIONS (AUTH-09), as the Access tokens
// screen lists everyone's to an application administrator.
export interface DataToken {
  id: string;
  name: string;
  prefix: string;
  scope: TokenScope;
  fromCidrs?: string;
  tenantName?: string;
  groupName?: string;
  enabled: boolean;
  createdAt: number;
  expiresAt: number;
  lastUsedAt: number;
  ownerId: string;
  ownerName: string;
}

// The one-time creation response: the clear token travels exactly once.
export interface AdminTokenCreated {
  id: string;
  name: string;
  prefix: string;
  token: string; // mk_... shown once
  scope: TokenScope;
  fromCidrs?: string;
  expiresAt: number;
}

// TLS (SSL-01 to SSL-03, SSL-05). A certificate reaches Meerkat through one of
// four doors, and none of them is optional: a public site renews itself from an
// authority, an air-gapped room signs offline, a laboratory wants one click,
// and a company hands over what it already bought.
export interface CertInfo {
  subject: string;
  issuer: string;
  serial: string;
  algo: string;
  keyType: string;
  dnsNames: string[];
  ipAddresses: string[];
  notBefore: number;
  notAfter: number;
  selfSigned: boolean;
  chain: number;
}

export interface CsrInfo {
  subject: string;
  dnsNames: string[];
  ipAddresses: string[];
  keyType: string;
}

// One piece of material in the pool. Its names are its own (info.dnsNames,
// info.ipAddresses); it is made or imported once, then placed on the console,
// the application, or both. Neither is a certificate in reserve.
export interface Certificate {
  id: string;
  console: boolean;
  app: boolean;
  // The internal plane's HTTPS door.
  internal: boolean;
  // 'import' | 'self-signed' | 'csr' | 'acme' | 'file' | 'cert-manager'
  source: string;
  // A certificate read from the file system: the files it is read from.
  certPath?: string;
  keyPath?: string;
  // One cert-manager issued at the gateway's request: its Secret, and when
  // cert-manager renews it.
  secretName?: string;
  renewsAt?: number;
  info: CertInfo;
  createdAt: number;
  updatedAt: number;
  // A signing request with no answer yet: it holds a key and serves nothing.
  pending: boolean;
  csr?: CsrInfo;
  // An order to an authority (source 'acme'): its authority, the names it
  // already answered, and - for a name not issued yet - where the request
  // stands: 'requesting', or 'failed' with the authority's own error.
  authority?: string;
  authorityName?: string;
  waiting?: boolean;
  issued?: string[];
  status?: string;
  error?: string;
  // The planes it is placed on and not served with, the door's mode wanting
  // other names (SSL-14): a public certificate behind a proxy, a cluster one
  // where the gateway serves the public names.
  unused?: string[];
}

// Where a certificate is served. Optional on the creation doors; replace takes
// the certificates already answering for one of the same names off that door.
export interface CertPlacement {
  console?: boolean;
  app?: boolean;
  internal?: boolean;
  replace?: boolean;
}

// An issuer cert-manager offers this gateway's namespace.
export interface CertManagerIssuer {
  kind: 'ClusterIssuer' | 'Issuer';
  name: string;
  // What signs: ca, acme, selfSigned, vault, venafi.
  type?: string;
  ready: boolean;
  why?: string;
}

// Whether the gateway can ask cert-manager for its internal certificate, for
// which names, and of whom; why not when it cannot.
export interface CertManagerView {
  available: boolean;
  why?: string;
  issuers: CertManagerIssuer[];
  names: string[];
  secret?: string;
}

// A certificate a runtime mounted in this container, as the file system door
// offers it: what it is, never what it holds.
export interface MountedCert {
  path: string;
  keyPath?: string;
  names: string[];
  subject: string;
  issuer: string;
  notAfter: number;
}

export interface MountedPki {
  mount: string;
  certificates: MountedCert[];
}

// A placement refused: who is in the way, on which door, for which names.
export interface CertConflict {
  id: string;
  plane: 'console' | 'app' | 'internal';
  names: string[];
}

// A generation form. Days only applies to a self-signed one.
export interface CertRequest extends CertPlacement {
  names: string[];
  commonName?: string;
  organization?: string;
  keyType?: string;
  days?: number;
}

// An ACME authority: one account certificates are asked of (SSL-05). Set up
// in the TLS screen's drawer; each one is a way in of Add certificate.
export interface AcmeAuthority {
  id: string;
  name: string;
  // A known provider fixes the directory; 'custom' carries its own.
  provider: string;
  directoryUrl: string;
  email?: string;
  // The root that signs the authority's OWN https certificate, for a private one.
  rootCa?: string;
  eabKeyId?: string;
  // A vault reference, or '' when a literal is held (eabSecretSet).
  eabHmacKey?: string;
  acceptTos: boolean;
  eabSecretSet?: boolean;
  // The names its orders ask for: what deleting it would orphan.
  uses?: string[];
}

// A provider the drawer offers by name, and what it needs.
export interface AcmeProvider {
  id: string;
  label: string;
  directory: string;
  terms: string;
  needsEab: boolean;
  where?: string;
  note?: string;
}

// What the supervisor last managed to do, which is not always what was asked.
export interface TlsState {
  // The doors that are actually open. They follow from the certificates.
  console: boolean;
  app: boolean;
  acme: boolean;
  problems: string[];
  consoleAddr: string;
  consolePlainAddr: string;
  appAddr: string;
  appPlainAddr: string;
  // The internal plane's doors: what the services behind the gateway call.
  internal: boolean;
  internalAddr: string;
  internalPlainAddr: string;
  // The redirect can be off while the setting is on: nothing valid to present
  // stands it down.
  redirecting: boolean;
  // Per plane, whether its plain door listens on the loopback only,
  // switched off (SSL-15).
  plainLoopback?: Record<string, boolean>;
}

// There is no "switch HTTPS on" here, and the absence is the design: a
// certificate placed on a plane is what opens its door, and taking it off is
// what closes it.
export interface TlsSettings {
  // Force the application's plain port over to HTTPS. The console's plain port
  // is never redirected: it is what a broken certificate gets repaired from.
  redirect: boolean;
  // Strict-Transport-Security on every HTTPS answer of the application plane,
  // in seconds; absent or 0 sends nothing.
  hstsMaxAge?: number;
  state: TlsState;
  // Where the runtime publishes this gateway's ports, inside -> outside
  // (JSON keys are strings). Absent ports are not published.
  published?: { ports?: Record<string, number>; source?: string; why?: string };
  // Each plane as the runtime names it, and what the operator said about the
  // console's and the application's (SSL-14).
  doors: { console: DoorView; app: DoorView; internal: DoorView };
  // Per plane, the doors switched off: 'http' only (SSL-15).
  closed: Record<string, 'http'[]>;
  // Which of the console's doors received requests in the last
  // trafficWindow seconds, cluster-wide, and from whom last.
  consoleTraffic: { plane: string; scheme: 'http' | 'https'; peer: string; at: number }[];
  trafficWindow: number;
}

// One plane on the Domains & TLS screen (SSL-14). Who serves its public
// names - this gateway, or a proxy in front - and which they are, full names
// only; where a proxy reaches the gateway from (none: a private network); how
// the runtime names the plane; and the declared names no certificate covers.
export interface DoorView {
  proxied: boolean;
  names: string[];
  proxyAddresses: string[];
  // names is left out when the runtime has none.
  runtime: { origin?: string; names?: string[]; source?: string; why?: string };
  uncovered: string[];
}

// What a door says, as it is saved.
export interface DoorSettings {
  proxied: boolean;
  names: string[];
  proxyAddresses: string[];
}

// Trusted-browser policy (MFA-03): whether a user may skip the TOTP challenge
// on a remembered browser, and for how long (ISO-8601 duration).
export interface TrustedBrowserPolicy {
  allowed: boolean;
  ttl: string;
}

// Outbound e-mail config: the password is WRITE-ONLY ('' on PUT keeps the
// stored one; passwordSet says whether one exists).
// The mail RELAY (infra plane): transport only. The password is write-only.
// One authority people may sign in through (AUTH-19). Config is kind-specific
// and may hold ${name} vault references, so a client secret or a bind password
// never has to sit in it. The 'local' kind is the accounts held HERE (AUTH-24):
// seeded, unique, without configuration - disabling it is what closes password
// sign-in on the data plane, and it never affects this console.
export interface AuthProvider {
  id: string;
  kind: 'local' | 'oidc' | 'ldap' | 'saml' | 'github';
  name: string;
  enabled: boolean;
  order: number;
  config: Record<string, unknown>;
  // People arriving through this authority skip Meerkat's own second factor:
  // the authority is trusted to have asked for one.
  mfaExempt: boolean;
  passkeys: string;
  // A first arrival creates a PENDING account. Every authority answers it,
  // the LOCAL one included - there the arrival is the sign-up form. Tri-state
  // like the policies beside it: '' follows the application-wide default,
  // 'yes' and 'no' decide for this door whatever that default says.
  autoCreate: string;
  // The anti-robot check, LOCAL authority only: it guards a public form.
  captcha?: boolean;
  createdAt?: number;
  updatedAt?: number;
  // Read-only: what has to be registered on the authority's side.
  callbackUrl?: string;
  // Read-only: the secret fields holding a stored LITERAL. The value is not in
  // this payload - a reference comes back inside config, a literal never does,
  // so this is the only sign that one is set at all.
  secretsSet?: string[];
}

// One rule turning what an authority SAYS into access here (RBAC-10). It is
// declared IN a tenant and can only grant what belongs to it, which is what
// keeps an authority (infra) from deciding what anyone may do (application).
//
// external is the authority's own group name, verbatim; empty means "anyone
// who signs in through this authority", which is how an organisation with its
// own directory is expressed. groupId empty grants the membership alone.
export interface GroupRule {
  id: string;
  tenantId: string;
  providerId?: string;
  external?: string;
  groupId?: string;
  createdAt?: number;
  // Read-only, for the table to read as a sentence rather than as ids.
  providerName?: string;
  groupName?: string;
}

// One authority a person can sign in through, and what it last said about
// them. groups holds the AUTHORITY's own names, verbatim: nothing of ours is
// derived from them yet, and an admin cannot map what they cannot see.
export interface ExternalIdentity {
  providerId: string;
  providerName: string;
  providerKind: string;
  externalId: string;
  groups?: string[];
  createdAt: number;
  lastSeenAt?: number;
}

// The whole answer to "how can this person get in": the authorities linked to
// the account, and whether a local password would open anything at all.
export interface UserIdentities {
  identities: ExternalIdentity[];
  // The local-accounts authority is enabled (AUTH-24). Where it is disabled,
  // setting a password is a promise nobody can keep.
  localSignIn: boolean;
}

// Where a secret already sits, for the server to move it into the vault
// itself. The console sends a NAME, never a value: this is the one path that
// works for a literal it never received (bootstrap file, earlier save).
export interface SecretLocation {
  holder: 'authprovider' | 'mailrelay' | 'tls' | 'telemetry';
  id: string;
  field: string;
}

// The client-credentials grant that mints the SMTP token.
export interface MailOAuth2 {
  tokenUrl?: string;
  clientId?: string;
  clientSecret?: string;
  scope?: string;
}

// The gateway's own bounds while it proxies (PERF-02). One number today, and
// an object anyway - the next bound belongs beside this one.
// What the runtime says exists beside this gateway (SVC-02), asked at the
// moment a route is created: an upstream typed by hand is where the typos
// live, and none of them show up until traffic does.
export interface DiscoveredService {
  // The identity: the full service name.
  name: string;
  // What actually RESOLVES to it from inside the network, best first - a
  // stack service answers to its short alias ("mongodb") as well as its full
  // name ("neo_mongodb"), and the short one is what people write.
  names?: string[];
  // What a route STORES, when the platform has longer than the short name:
  // name.ns.svc on Kubernetes, stack_service on Swarm. A CA constrained to
  // cluster names certifies the qualified name, never the bare one.
  full?: string;
  ports?: { target: number; published?: number }[];
  networks?: string[];
  // The DECLARED state: running against asked for. Zero of zero is a service
  // deliberately stopped, which is not the same as a broken one.
  ready: number;
  wanted: number;
  // Ready and wanted were really counted; false for a Kubernetes service whose
  // pods this gateway may not read (another namespace): unknown, not 0/0.
  counted?: boolean;
  // False only when this gateway's own networks are KNOWN and the service
  // shares none of them: then NO name resolves from here, short or full.
  reachable?: boolean;
  suggested?: string;
}

export interface Discovery {
  source: string;
  services: DiscoveredService[];
  // The networks this gateway is on, when it could find out - which is what
  // decides reachability, a stack boundary not being one. Empty means it
  // could not: the list is then the cluster's inventory, not what this
  // gateway can reach.
  reach?: string[];
  // Why nothing answered, naming what would make it work. Empty when it did.
  unavailable?: string;
  // Kubernetes: the namespace listed, and every namespace this gateway may
  // read - absent when the deployment grants only its own (SVC-02).
  namespace?: string;
  namespaces?: string[];
}

export interface ProxyLimits {
  // MiB a body-rewriting filter may hold in memory. A bigger answer is
  // forwarded untouched.
  bodyRewriteMiB: number;
  // What every route waits unless it says otherwise (ROUTE-07). An
  // installation's numbers: what counts as a slow service depends on the
  // network it sits on, which no constant in a binary can know.
  timeouts?: { connect?: string; response?: string };
}

// The switch that closes an installation to its visitors (LIFE-05).
//
// The reason is a KEY from a closed list, never free text: the unavailable
// page is read in twenty-two languages, and a sentence typed here would be one of
// them. `until` is optional - zero means "we are not saying when", which the
// page reads as soon. `since` is stamped by the server when it goes on and
// kept while it stays on: changing the reason does not restart the clock,
// because the question the console has to be able to ask is "how long has this
// been on".
export type UnavailableReason = '' | 'maintenance' | 'upgrade' | 'incident';

export interface Maintenance {
  enabled: boolean;
  reason?: UnavailableReason;
  // How long it should take, as an ISO-8601 duration chosen from a list
  // (PT1H, PT4H, P1D...). The server turns it into `until` and hands both
  // back: this one is what was decided and is shown again unchanged, that one
  // is when it lands.
  for?: string;
  until?: number;
  since?: number;
}

export interface MailRelay {
  host: string;
  port: number;
  security: string;
  username: string;
  password?: string;
  passwordSet?: boolean;
  // How the relay is authenticated: '' or 'password', 'oauth2' (XOAUTH2, the
  // only way into Microsoft 365), or 'none' (the relay recognises the gateway
  // by its address). Modes with their own fields, never one generic form.
  auth?: string;
  oauth2?: MailOAuth2;
  // A LITERAL client secret is stored (the value is not in this payload).
  oauth2SecretSet?: boolean;
  // The sender ADDRESS: part of the relay, because a provider only accepts the
  // account it authenticated. Empty sends as the account when that is itself
  // an address.
  from: string;
  // Read-only here: the display name belongs to the application settings.
  fromName?: string;
  // What the recipient will read, name and address combined.
  sender?: string;
  // The daily notice about accounts whose access window is closing (MODEL-02).
  // Absent on a PUT means "leave it alone", never "switch it off".
  digest?: ExpiryDigest;
  // The GATEWAY's own clock, read-only: the notice's hour is its local time.
  serverTime?: string;
  serverZone?: string;
}

export interface ExpiryDigest {
  enabled: boolean;
  hour: number;
  days: number;
}

// The APPLICATION's side of outbound e-mail: the display NAME the recipient
// reads. The address travels with the relay in the infra plane (see MailRelay);
// the read-only fields tell this page what the sender resolves to and whether
// mail can go out at all.
export interface SMTPSettings {
  fromName: string;
  relayHost?: string;
  relayFrom?: string;
  sender?: string;
  relayConfigured?: boolean;
}

// The password policy (AUTH-10), counted in characters of each kind. The
// server bounds these on save - a length nobody can type would lock every
// account out of its own password change.
export interface PasswordPolicy {
  minLength: number;
  minLower: number;
  minUpper: number;
  minDigits: number;
  minSpecial: number;
  // How many previous passwords may not be reused (0 = reuse allowed).
  history: number;
  // Force a change after that many days (0 = never), checked at sign-in.
  expiryDays: number;
  // How long a password an administrator issued works (0 = no limit).
  temporaryHours?: number;
}

export interface Settings {
  businessAccess: BusinessAccess;
  sessionTTL: string;
  // Gateway-wide second-factor policy (MFA-04) - tenants/members may override.
  mfaRequired: boolean;
  // Second-factor-by-mail fallback (MFA-02): an enrolled user may ask for a
  // one-time code by e-mail. Needs a relay; shows only for accounts with an
  // address that already set up an authenticator.
  mfaEmailOtp: boolean;
  /** A sign-in may be approved on a phone, in every edition (MOBILE-06). */
  mfaPhoneApproval: boolean;
  /** The gateway's last check of the push relay the approval goes through. */
  phoneRelay?: PhoneRelayState;
  /** Sign in with a code mailed to the address, instead of a password (AUTH-16). */
  emailSignin: boolean;
  // Gateway-wide passkey policy (AUTH-15) - global, the login precedes the tenant.
  passkeysAllowed: boolean;
  // Personal API tokens allowed (AUTH-16).
  apiTokens: boolean;
  trustedBrowser: TrustedBrowserPolicy;
  // Throttling of the credential endpoints (SEC-10); 0 attempts disables.
  rateLimit: {
    loginAttempts: number;
    loginWindow: string;
    totpAttempts: number;
    // Password-reset requests per address and window, a counter of its own;
    // never off (0 reads as the default, 5).
    resetAttempts?: number;
    // Failed sign-ins on one account, from any address, before the sign-in
    // page asks for the picture code too; 0 disables. Never a lockout.
    accountAttempts?: number;
  };
  // What a NEW password must satisfy (AUTH-10). Zero means the rule is not
  // asked for, and a rule that is not asked for is not shown either: the
  // checklist on the sign-up, reset and profile pages is drawn from this.
  passwordPolicy: PasswordPolicy;
  // Outbound e-mail (NOTIF-01): confirmations, admin notifications.
  smtp: SMTPSettings;
  // /register open for local accounts (requires a configured SMTP).
  selfRegistration: boolean;
  // How long a mailed confirmation link lives - a sign-up's and a new
  // address's: 24, 48 or 168 hours.
  confirmHours: number;
  // The built-in anti-robot check on /register (default on).
  selfRegisterCaptcha: boolean;
  // Read-only: how many authorities are enabled, the local accounts included
  // (AUTH-24). Zero means nobody can sign in to the data plane.
  authoritiesEnabled?: number;
  // The APPLICATION's locale pool: routes pick from it, the flow pages speak

  // The flow pages' look: '' lets the visitor decide (their system, then a
  // button that remembers), 'light' or 'dark' imposes one.
  pagesScheme?: '' | 'light' | 'dark';
  // How those pages are ARRANGED (PAGE-02). Colours answer what it looks
  // like, this one answers where everything is.
  pageLayout?: PageLayout;
  // The navigation portal (PORTAL-01): the header-or-rail bar shown across the
  // proxied applications, and the modules it lists. Off until built.
  portal?: PortalConfig;
}

// One of the built-in arrangements. `side` is which edge the brand takes and
// only means anything to the two layouts made of halves (split, drawer) - the
// server clears it on the others.
export interface PageLayout {
  name: string;
  side?: string;
}

// The navigation portal (PORTAL-01). `layout` says which surface carries the
// PARENTS: 'header' puts them in a top strip (children in a rail), 'rail' puts
// them in a rail (children in a top strip). `side` is which edge the rail
// takes. Modules bind to UI routes and inherit their access; a caller sees only
// the ones its rights allow. Mirrors store.PortalConfig.
export interface PreviewTemplate {
  key: string;
  label: string;
  // "mail" renders in ONE pane: a message is built from light colours only.
  kind: 'page' | 'mail';
  // Which filter toggle shows or hides it.
  category: string;
}

// One filter toggle above the preview. Served with the templates so the console
// draws the groups it is told about rather than a copy that can drift.
export interface PreviewCategory {
  key: string;
  label: string;
  icon: string;
}

export interface PreviewCatalogue {
  templates: PreviewTemplate[];
  categories: PreviewCategory[];
}

// One editable string of a built-in page (I18N-05).
export interface LocaleString {
  key: string;
  // What is rendered today: the override if there is one, the shipped wording
  // otherwise.
  value: string;
  // What the product ships IN THIS LANGUAGE - shown beside an edited value so
  // a reset can be judged before it is done. Empty when the language ships no
  // wording of its own for this key.
  embedded: string;
  // The English wording. A key name is not a sentence, so this is what a
  // translator fills against, and what the field shows as a placeholder.
  reference: string;
  overridden: boolean;
  // No wording in this language, ours or theirs: the page shows the English
  // one there. Left to translate, not broken.
  missing: boolean;
  // What KIND of string this is - title, message, label, hint, error. The
  // server sorts by it; the screen puts a heading on each run.
  group: string;
  // How many screens render this string. More than one means correcting it
  // here corrects it there: the catalogue holds one copy and the screens
  // share it.
  screens: number;
}

export interface LocaleStrings {
  code: string;
  // Which template these belong to, or "all".
  scope: string;
  strings: LocaleString[];
}

export interface LocaleView {
  code: string;
  // The language's own name, never translated.
  name: string;
  embedded: boolean;
  edited: boolean;
  holes: number;
}

export interface PortalConfig {
  // What the catalogue is drawn as: nothing, a flat menu, or the bar. The list
  // below survives a change of mode - moving from a menu to a bar is a
  // rendering decision, not a reason to retype the applications.
  mode: 'none' | 'links' | 'portal';
  layout: 'header' | 'rail';
  side: 'left' | 'right';
  // How a HEADER entry renders: the glyph alone, the text alone, or both. The
  // rail always shows icon and label - a rail with one or the other is cryptic.
  display: 'icon' | 'label' | 'both';
  // Write the branding app name next to the data-plane logo (only meaningful
  // when a logo is set).
  showAppName?: boolean;
  // Takes the branding logo OUT of the bar - it is drawn by default.
  hideLogo?: boolean;
  // 0 (as drawn) to 50 (circle), in percent of the logo's box.
  logoRadius?: number;
  entries?: PortalEntry[];
}

// The last check of the push relay (MOBILE-06): read only, written by the
// gateway every few minutes while the phone approval is on.
export interface PhoneRelayState {
  ok: boolean;
  at: string;
  problem?: string;
}

// The mobile portal (MOBILE-03): the menu of the companion app, one list per
// format. An entry is a PAGE: a UI route, whose access decides who sees it,
// and a path inside it.
export interface MobileEntry {
  routeId: string;
  path?: string;
  label?: string;
  icon?: string;
  disabled?: boolean;
}

export interface MobileFormat {
  enabled: boolean;
  entries?: MobileEntry[];
}

export interface MobilePortal {
  phone: MobileFormat;
  tablet: MobileFormat;
}

// The phone test address (MOBILE-08): a temporary public address through a
// Cloudflare quick tunnel, for a gateway with no public name, open for a
// duration chosen among `durations` (minutes). Only the companion app's
// traffic is accepted on it. `allowed` false says why in `why`.
export interface MobileTestAddress {
  allowed: boolean;
  why?: string;
  durations: number[];
  defaultMinutes: number;
  open: boolean;
  address?: string;
  openedAt?: string; // RFC 3339
  expiresAt?: string; // RFC 3339
  openedBy?: string;
}

// A test push to one's own paired devices: what the relay said of each.
export interface MobilePushTest {
  devices: number;
  instance: string;
  results: { device: string; name?: string; platform: string; status: 'accepted' | 'gone' | 'rejected' | 'retry'; code?: string }[];
}

// A top-level module: a full application (a route), which may gather children
// shown in the secondary surface. label/icon override what the route offers.
// `icon` is an SVG string (from the icon bank), not a font name.
// A top-level entry: a MODULE (routeId set, no children) or a CONTAINER (no
// routeId, a label, and its modules in children). A container opens its first
// module the visitor may open, and is not offered when they may open none.
export interface PortalEntry {
  routeId?: string;
  icon?: string;
  label?: string;
  description?: string;
  // Turned off for everyone but kept in the config (not served).
  disabled?: boolean;
  // A module's: the bar draws over its pages instead of moving them clear,
  // the application making the room itself.
  overlay?: boolean;
  children?: PortalSubEntry[];
}

// A sub-module of a parent, shown in the secondary surface.
export interface PortalSubEntry {
  routeId: string;
  icon?: string;
  label?: string;
  description?: string;
  disabled?: boolean;
  overlay?: boolean;
}

// One icon as the picker gets it from the backend catalogue: a Material
// Symbols name and its SVG (viewBox + path). The chosen svg is what gets stored
// on a module.
export interface BankIcon {
  name: string;
  svg: string;
}

// Global application identity shown on the flow pages (THEME-02) - one per
// gateway, whatever theme is active. Logo is a data URI ('' = built-in mark).
// What the respond editor gets back while someone types (one of the two
// fields is set).
export interface VersionPreview {
  extracted?: string;
  matches?: boolean;
  error?: string;
}

export interface RespondPreview {
  output?: string;
  error?: string;
  caller?: Record<string, unknown>;
}

// The picture behind the built-in pages (THEME-06). It belongs to the branding
// and not to a theme: a photograph of a building is the application's identity,
// and it must survive the colour trials a theme is. `dim` lays that much of the
// surface colour over it, which is what keeps the sign-in card readable on a
// picture that was never cut for it.
export interface Background {
  // The light-scheme picture, and the one shown in both schemes when `both`.
  image?: string;
  fit?: 'cover' | 'contain' | 'tile';
  dim?: number;
  // `both` reuses the light picture for the dark scheme; the dark fields below
  // are then ignored. Off means the dark scheme gets its own picture/fit/dim.
  both?: boolean;
  imageDark?: string;
  fitDark?: 'cover' | 'contain' | 'tile';
  dimDark?: number;
}

export type LogoSize = '' | 'large' | 'xlarge';

export interface Branding {
  // Removes the "powered by Meerkat" line from the served pages. A choice the
  // white-label feature grants the right to make - the server refuses it
  // without, rather than saving something that does nothing.
  hideMark?: boolean;
  // How a person reaches the administrators: an e-mail address (stored as
  // mailto:) or an http(s) address. Offered on the refused and waiting pages.
  contact?: string;
  appName: string;
  tagline: string;
  logo: string;
  // How big the logo is drawn on the built-in pages. Empty is the normal
  // 56px box; a wide wordmark needs more room than a square mark does.
  logoSize?: LogoSize;
  // The browser-tab icon. Empty means "use the logo", which is what the
  // gateway serves on /meerkat/favicon.
  favicon?: string;
  background?: Background;
}

// Theme of the SHARED flow pages (login, select-tenant, OTP... - THEME-04).
// Several saved, one active; dark and light palettes are independent.
export interface Theme {
  id: string;
  name: string;
  active: boolean;
  // Flat design: turns off the decorative flow-page effects (glows + app-name
  // gradient) in one switch (THEME-04). Absent on older payloads -> treat as
  // false (full effects).
  flat: boolean;
  // The source colours (THEME-04), the way Material Theme Builder makes a
  // theme: primary required, the others derived when absent. A theme typed
  // token by token before they existed has none, and keeps its tokens.
  colors?: ThemeColors;
  contrast?: 'standard' | 'medium' | 'high';
  colorMatch?: boolean;
  // The typefaces (THEME-09): families the gateway ships, absent for the
  // system's.
  fonts?: ThemeFonts;
  // GENERATED from the colours by the gateway on save (whatever is sent here
  // for a theme with colours is ignored).
  dark: Record<string, string>;
  light: Record<string, string>;
  createdAt: number;
  updatedAt: number;
}

// A file uploaded on a route (ROUTE-22), its content left on the gateway.
export interface RouteFile {
  name: string;
  contentType: string;
  size: number;
  sha: string;
  updatedAt: number;
}

// A relative path, each segment encoded and the slashes kept.
function encodePath(p: string): string {
  return p.split('/').map(encodeURIComponent).join('/');
}

export interface ThemeFonts {
  display?: string;
  body?: string;
  code?: string;
}

// The typefaces a theme may choose, and the faces that draw them.
export interface FontCatalogue {
  families: { family: string; kind: 'sans' | 'serif' | 'mono'; category: string }[];
  css: string;
}

export interface ThemeColors {
  primary: string;
  secondary?: string;
  tertiary?: string;
  error?: string;
  neutral?: string;
  neutralVariant?: string;
}

@Service()
export class ApiService {
  private readonly http = inject(HttpClient);

  catalog(): Observable<CatalogEntry[]> {
    return this.http.get<CatalogEntry[]>('/api/catalog');
  }

  listRoutes(): Observable<Route[]> {
    return this.http.get<Route[]>('/api/routes');
  }

  // ONE route, as the gateway has it now. What a screen asks for when the live
  // channel says that route moved (CONSOLE-13): reloading the whole list to
  // learn about one line is what a list of two hundred makes expensive, and the
  // write names which line it touched.
  getRoute(id: string): Observable<Route> {
    return this.http.get<Route>(`/api/routes/${encodeURIComponent(id)}`);
  }

  // The portal icon picker's search over the embedded Material Symbols
  // catalogue (PORTAL-01): the backend filters and returns each match's SVG.
  searchIcons(q: string, limit = 120): Observable<BankIcon[]> {
    const params = new URLSearchParams({ q, limit: String(limit) });
    return this.http.get<BankIcon[]>(`/api/portal/icons?${params.toString()}`);
  }

  putRoute(route: Route): Observable<Route> {
    return this.http.put<Route>(`/api/routes/${encodeURIComponent(route.id)}`, route);
  }

  // Persist a new route order (first-match-wins, so order is significant).
  reorderRoutes(ids: string[]): Observable<{ reordered: number }> {
    return this.http.post<{ reordered: number }>('/api/routes/reorder', ids);
  }

  // Renders a respond template against the gateway's witness caller: either the
  // bytes an application would receive, or the error the save would raise.
  // What a version pattern extracts from a sample, and whether it falls in the
  // range - answered by the ENGINE. Go's regexps are RE2 and refuse the
  // lookarounds JavaScript allows, so working it out here would promise a match
  // the gateway turns down at save.
  versionPreview(args: Record<string, unknown>, sample: string): Observable<VersionPreview> {
    return this.http.post<VersionPreview>('/api/routes/version-preview', {
      args,
      sample,
    });
  }

  respondPreview(body: string): Observable<RespondPreview> {
    return this.http.post<RespondPreview>('/api/routes/respond-preview', {
      body,
    });
  }

  deleteRoute(id: string): Observable<void> {
    return this.http.delete<void>(`/api/routes/${encodeURIComponent(id)}`);
  }

  // Replay a fictional request through the live matcher (ROUTE-15): every
  // route's verdict in order, and the one that would take it.
  probeRoutes(request: RouteProbeRequest, as?: RouteProbeAs): Observable<RouteProbeResult> {
    return this.http.post<RouteProbeResult>('/api/routes/probe', {
      request,
      as,
    });
  }

  // The Endpoints screen (RBAC-07, QUOTA-05): the spec is fetched and parsed server-side,
  // so the console gets a flat operation list, never raw OpenAPI.
  getRouteOperations(id: string): Observable<RouteOperations> {
    return this.http.get<RouteOperations>(`/api/routes/${encodeURIComponent(id)}/operations`);
  }

  // Deposits a spec file on a route (SVC-06). The body is the file itself,
  // JSON or YAML - the two forms the specification admits - and the server
  // parses it before storing anything: what is not a spec is refused here
  // rather than found later in an empty swagger. The deposit switches the
  // route to that file in the same move.
  depositRouteSpec(id: string, file: File, path: string): Observable<SpecDeposit> {
    const params = new HttpParams().set('filename', file.name).set('path', path);
    return this.http.put<SpecDeposit>(`/api/routes/${encodeURIComponent(id)}/spec`, file, {
      params,
    });
  }

  // The files a route in the "files" mode serves (ROUTE-22).
  listRouteFiles(id: string): Observable<RouteFile[]> {
    return this.http.get<RouteFile[]>(`/api/routes/${encodeURIComponent(id)}/files`);
  }

  putRouteFile(id: string, name: string, file: Blob): Observable<RouteFile> {
    return this.http.put<RouteFile>(`/api/routes/${encodeURIComponent(id)}/files/${encodePath(name)}`, file);
  }

  // Renames a file or corrects its type; an empty field keeps the value.
  updateRouteFile(id: string, name: string, change: { name?: string; contentType?: string }): Observable<RouteFile> {
    return this.http.patch<RouteFile>(`/api/routes/${encodeURIComponent(id)}/files/${encodePath(name)}`, change);
  }

  deleteRouteFile(id: string, name: string): Observable<void> {
    return this.http.delete<void>(`/api/routes/${encodeURIComponent(id)}/files/${encodePath(name)}`);
  }

  // Drops the deposited file AND the declaration naming it: a route left
  // pointing at a file that is gone is the dangling reference this feature is
  // built to avoid.
  deleteRouteSpec(id: string): Observable<void> {
    return this.http.delete<void>(`/api/routes/${encodeURIComponent(id)}/spec`);
  }

  // Saves the route's base Access ("whole route") plus the per-operation
  // overrides. No override and an empty Access clears security entirely.
  // The route's audited operations (AUD-04); an empty list stops auditing it.
  saveRouteAudit(id: string, endpoints: EndpointAudit[]): Observable<{ endpoints: EndpointAudit[] }> {
    return this.http.put<{ endpoints: EndpointAudit[] }>(`/api/routes/${encodeURIComponent(id)}/audit`, { endpoints });
  }

  saveRouteSecurity(id: string, security: RouteSecurity): Observable<RouteSecurity> {
    return this.http.put<RouteSecurity>(`/api/routes/${encodeURIComponent(id)}/security`, security);
  }

  // Maps the roles the route's spec declares onto catalogue roles, creating
  // the ones asked for first (that part needs the right to write roles).
  saveRoleMap(id: string, body: RoleMapSave): Observable<{ roleMap: Record<string, string>; created?: string[] }> {
    return this.http.put<{ roleMap: Record<string, string>; created?: string[] }>(
      `/api/routes/${encodeURIComponent(id)}/role-map`,
      body,
    );
  }

  // Identity signing keys (signed-jwt): the gateway-wide public keys backends
  // verify against, and their JWKS location. The private halves never leave.
  getSigningKeys(): Observable<SigningKeys> {
    return this.http.get<SigningKeys>('/api/identity/signing-keys');
  }

  // Rotate every algorithm's pair; the old public keys linger in the JWKS for a
  // grace window so in-flight tokens keep verifying.
  renewSigningKeys(): Observable<SigningKeys> {
    return this.http.post<SigningKeys>('/api/identity/signing-keys/renew', null);
  }

  // The issuer the gateway signs with, and the discovery document names.
  setIssuer(issuer: string): Observable<SigningKeys> {
    return this.http.put<SigningKeys>('/api/identity/issuer', { issuer });
  }

  // The OIDC clients (the provider's applications), each with the routes bound
  // to it. Writes are Enterprise: the community image refuses them by name.
  oidcClients(): Observable<OIDCClient[]> {
    return this.http.get<OIDCClient[]>('/api/oidc/clients');
  }

  // secret is the application's own when it imposes one: kept as a hash, and
  // then not sent back. Absent, one is drawn and comes back this once.
  createOidcClient(c: OIDCClientCreate): Observable<OIDCClientSecret> {
    return this.http.post<OIDCClientSecret>('/api/oidc/clients', c);
  }

  // The document an application publishes about itself, read and not kept.
  readOidcDocument(url: string): Observable<OIDCDocumentRead> {
    return this.http.post<OIDCDocumentRead>('/api/oidc/document', { url });
  }

  // A connected client's document, read again.
  refreshOidcClient(id: string): Observable<OIDCClient> {
    return this.http.post<OIDCClient>(`/api/oidc/clients/${encodeURIComponent(id)}/refresh`, null);
  }

  // The secret is untouched by an update: only regenerating changes it.
  // signInRoutes, when said, are all the routes of the upstream that sign
  // people in through the client: one left out lets the mechanism go. The
  // answer names in notSwitched those that could not follow.
  updateOidcClient(c: OIDCClient & { signInRoutes?: string[] }): Observable<OIDCClient & { notSwitched?: string[] }> {
    return this.http.put<OIDCClient & { notSwitched?: string[] }>(`/api/oidc/clients/${encodeURIComponent(c.id)}`, c);
  }

  // secretRef instead of secret: read from that key of a Kubernetes Secret.
  regenerateOidcClientSecret(id: string, secret?: string, secretRef?: string): Observable<OIDCClientSecret> {
    const body = secretRef ? { secretRef } : secret ? { secret } : null;
    return this.http.post<OIDCClientSecret>(`/api/oidc/clients/${encodeURIComponent(id)}/secret`, body);
  }

  // The Secrets the applications behind the routes read, with their keys.
  oidcSecretSources(): Observable<OIDCSecretSource[]> {
    return this.http.get<OIDCSecretSource[]>('/api/oidc/secrets');
  }

  // A sign-in tried on someone's behalf, nothing issued: what the application
  // would get. user by id or username, tenant optional (the only membership).
  tryOidcSignIn(id: string, user: string, tenant: string): Observable<OIDCTrial> {
    return this.http.post<OIDCTrial>(`/api/oidc/clients/${encodeURIComponent(id)}/try`, { user, tenant });
  }

  // Refused (409, naming them) while a route uses the client.
  deleteOidcClient(id: string): Observable<void> {
    return this.http.delete<void>(`/api/oidc/clients/${encodeURIComponent(id)}`);
  }

  // ── mail relay (infra plane) ───────────────────────────────────────────────

  authProviders(): Observable<AuthProvider[]> {
    return this.http.get<AuthProvider[]>('/api/auth-providers');
  }

  // The address a callback is built from ('.../login/'), so the editor can show
  // the full URL while the identifier is still being typed. Only the server
  // knows it: the callback lands on the DATA plane, and this console is served
  // by the admin port.
  authCallbackBase(): Observable<{ origin: string; base: string }> {
    return this.http.get<{ origin: string; base: string }>('/api/auth-providers/callback-base');
  }

  saveAuthProvider(p: AuthProvider): Observable<AuthProvider> {
    return this.http.put<AuthProvider>(`/api/auth-providers/${encodeURIComponent(p.id)}`, p);
  }

  deleteAuthProvider(id: string): Observable<void> {
    return this.http.delete<void>(`/api/auth-providers/${encodeURIComponent(id)}`);
  }

  // Tries the configuration without signing anyone in.
  // Who came in through an authority, with the groups each reported at their
  // last sign-in - any kind.
  authProviderPeople(id: string): Observable<LinkedPerson[]> {
    return this.http.get<LinkedPerson[]>(`/api/auth-providers/${encodeURIComponent(id)}/people`);
  }

  // What a directory says about someone, without their password.
  lookupAuthProvider(id: string, username: string): Observable<DirectoryPerson> {
    return this.http.post<DirectoryPerson>(`/api/auth-providers/${encodeURIComponent(id)}/lookup`, { username });
  }

  checkAuthProvider(id: string): Observable<{ ok: boolean; kind: string; name: string }> {
    return this.http.post<{ ok: boolean; kind: string; name: string }>(
      `/api/auth-providers/${encodeURIComponent(id)}/check`,
      {},
    );
  }

  // The issue tracker's switch (ISSUE-04), read and written from the Issues
  // screen: while off, the user-button hides the entry and the data plane
  // refuses reports.
  issuesSetting(): Observable<{ enabled: boolean }> {
    return this.http.get<{ enabled: boolean }>('/api/settings/issues');
  }

  saveIssuesSetting(enabled: boolean): Observable<{ enabled: boolean }> {
    return this.http.put<{ enabled: boolean }>('/api/settings/issues', {
      enabled,
    });
  }

  // What bounds the gateway's own appetite while it proxies (PERF-02). Its own
  // endpoint under the infra perimeter rather than a field of the application
  // settings: deciding how much memory the proxy may spend is not an
  // application administrator's call.
  // What the runtime can route to (SVC-02).
  // namespace: another Kubernetes namespace than the gateway's own, among
  // those the answer names (SVC-02).
  services(namespace = ''): Observable<Discovery> {
    return this.http.get<Discovery>('/api/services', { params: namespace ? { namespace } : {} });
  }

  // Which routes are answering (SVC-04). Keyed by route id.
  routeHealth(): Observable<Record<string, RouteHealth>> {
    return this.http.get<Record<string, RouteHealth>>('/api/routes/health');
  }

  // The lines after `after` (a line number), at most `limit` of them.
  logs(after = 0, limit?: number): Observable<LogsAnswer> {
    const params: Record<string, number> = { after };
    if (limit) params['limit'] = limit;
    return this.http.get<LogsAnswer>('/api/logs', { params });
  }

  setLogLevel(level: LogLevel): Observable<LogLevelState> {
    return this.http.put<LogLevelState>('/api/logs/level', { level });
  }

  proxyLimits(): Observable<ProxyLimits> {
    return this.http.get<ProxyLimits>('/api/settings/proxy');
  }

  saveProxyLimits(limits: ProxyLimits): Observable<ProxyLimits> {
    return this.http.put<ProxyLimits>('/api/settings/proxy', limits);
  }

  maintenance(): Observable<Maintenance> {
    return this.http.get<Maintenance>('/api/settings/maintenance');
  }

  saveMaintenance(m: Maintenance): Observable<Maintenance> {
    return this.http.put<Maintenance>('/api/settings/maintenance', m);
  }

  // Issue reports (ISSUE-03), scoped server-side: root and infra/app admins
  // see everything, a tenant admin their tenants' reports.
  listIssues(status?: IssueStatus | ''): Observable<Issue[]> {
    let params = new HttpParams();
    if (status) params = params.set('status', status);
    return this.http.get<Issue[]>('/api/issues', { params });
  }

  getIssue(id: string): Observable<Issue> {
    return this.http.get<Issue>(`/api/issues/${encodeURIComponent(id)}`);
  }

  setIssueStatus(id: string, status: IssueStatus): Observable<Issue> {
    return this.http.put<Issue>(`/api/issues/${encodeURIComponent(id)}/status`, { status });
  }

  addIssueComment(id: string, text: string): Observable<Issue> {
    return this.http.post<Issue>(`/api/issues/${encodeURIComponent(id)}/comments`, { text });
  }

  deleteIssue(id: string): Observable<void> {
    return this.http.delete<void>(`/api/issues/${encodeURIComponent(id)}`);
  }

  mailRelay(): Observable<MailRelay> {
    return this.http.get<MailRelay>('/api/settings/mail-relay');
  }

  // An empty password keeps the stored one.
  saveMailRelay(relay: MailRelay): Observable<MailRelay> {
    return this.http.put<MailRelay>('/api/settings/mail-relay', relay);
  }

  // Tries the relay ON SCREEN without saving it: the config travels in the
  // body. A blank password falls back to the stored one, and the sender comes
  // from the application settings.
  // kind picks WHICH message to render ("" = the bare relay probe), locale the
  // language it speaks. Both are ignored by the server when empty.
  testMailRelay(
    relay: MailRelay,
    to: string,
    kind = '',
    locale = '',
  ): Observable<{ sent: string }> {
    return this.http.post<{ sent: string }>('/api/settings/mail-relay/test', {
      ...relay,
      to,
      kind,
      locale,
    });
  }

  // ── the configuration as a file ────────────────────────────────────────────

  // ── several configurations, one active (CFG-01/02) ─────────────────────────
  //
  // Every one of these is a COPY. Only activate() touches what the gateway
  // serves - which is why it is the only one that returns a plan.

  // ── the tape: a restore point per change (CFG-06) ──────────────────────────

  configHistory(): Observable<RestorePoint[]> {
    return this.http.get<RestorePoint[]>('/api/config/history');
  }

  // A point as the text it is - it never carried a picture.
  restorePointDocument(id: string): Observable<string> {
    return this.http.get(`/api/config/history/${id}`, { responseType: 'text' });
  }

  restorePointPlan(id: string): Observable<ConfigPlan> {
    return this.http.get<ConfigPlan>(`/api/config/history/${id}/plan`);
  }

  restoreConfigPoint(id: string): Observable<ConfigPlan> {
    return this.http.post<ConfigPlan>(`/api/config/history/${id}/restore`, {});
  }

  // The one crossing from the tape to the shelf: a moment gets a name.
  saveRestorePoint(id: string, name: string): Observable<SavedConfiguration> {
    return this.http.post<SavedConfiguration>(
      `/api/config/history/${id}/save?name=${encodeURIComponent(name)}`,
      {},
    );
  }

  configurations(): Observable<SavedConfiguration[]> {
    return this.http.get<SavedConfiguration[]>('/api/configurations');
  }

  configuration(id: string): Observable<SavedConfiguration> {
    return this.http.get<SavedConfiguration>(`/api/configurations/${id}`);
  }

  renameConfiguration(id: string, name: string, description = ''): Observable<SavedConfiguration> {
    return this.http.put<SavedConfiguration>(`/api/configurations/${id}`, {
      name,
      description,
    });
  }

  deleteConfiguration(id: string): Observable<void> {
    return this.http.delete<void>(`/api/configurations/${id}`);
  }

  // Replaces one configuration's document with an uploaded file, applying
  // nothing. This is what importing under a name that already exists means -
  // the console asks first, because the name is all anyone sees in the list.
  replaceConfigurationDocument(id: string, file: Blob): Observable<SavedConfiguration> {
    return this.http.put<SavedConfiguration>(`/api/configurations/${id}/document`, file);
  }

  // A configuration as TEXT to read and edit: the same file, with the pictures
  // taken out. Not the export - that one has to stand on its own elsewhere, so
  // it carries everything.
  configurationDocument(id: string): Observable<string> {
    return this.http.get(`/api/configurations/${id}/document`, {
      responseType: 'text',
    });
  }

  currentDocument(): Observable<string> {
    return this.http.get('/api/config/document', { responseType: 'text' });
  }

  exportConfiguration(id: string): Observable<string> {
    return this.http.get(`/api/configurations/${id}/export`, {
      responseType: 'text',
    });
  }

  // ── composing one configuration from two (CFG-08) ──────────────────────────

  // The preview: two documents in, one out, nothing stored.
  composePreview(body: ComposeBody): Observable<ComposeAnswer> {
    return this.http.post<ComposeAnswer>('/api/configurations/compose', body);
  }

  // The result made current: a switch, confirmed line by line first.
  composeApply(body: ComposeBody): Observable<ConfigPlan> {
    return this.http.post<ConfigPlan>('/api/configurations/compose/apply', body);
  }

  // The result on the shelf under a name, applied to nothing.
  composeSave(body: ComposeBody): Observable<SavedConfiguration> {
    return this.http.post<SavedConfiguration>('/api/configurations/compose/save', body);
  }

  // The result as a file: a YAML, or the package with its assets.
  composeExport(body: ComposeBody): Observable<Blob> {
    return this.http.post('/api/configurations/compose/export', body, { responseType: 'blob' });
  }

  // The result committed to the git location read on the right, saved nowhere.
  composePush(body: ComposeBody): Observable<{ name: string; rev: string; files: number }> {
    return this.http.post<{ name: string; rev: string; files: number }>('/api/configurations/compose/push', body);
  }

  // ── git locations (CFG-07) ─────────────────────────────────────────────────

  configRemotes(): Observable<ConfigRemote[]> {
    return this.http.get<ConfigRemote[]>('/api/config-remotes');
  }

  // What each forge wants. Read from the gateway rather than written into this
  // file: the same table answers a refused credential server-side, and two
  // copies of it would drift the day a forge changes its mind.
  configForges(): Observable<{ forges: ConfigForge[]; generic: ConfigForge }> {
    return this.http.get<{ forges: ConfigForge[]; generic: ConfigForge }>(
      '/api/config-remotes/forges',
    );
  }

  saveConfigRemote(body: Partial<ConfigRemote>, id?: string): Observable<ConfigRemote> {
    const payload = {
      name: body.name ?? '',
      url: body.url ?? '',
      branch: body.branch ?? '',
      dir: body.dir ?? '',
      tokenRef: body.tokenRef ?? '',
      tokenUser: body.tokenUser ?? '',
      authorName: body.authorName ?? '',
      authorEmail: body.authorEmail ?? '',
    };
    return id
      ? this.http.put<ConfigRemote>(`/api/config-remotes/${id}`, payload)
      : this.http.post<ConfigRemote>('/api/config-remotes', payload);
  }

  deleteConfigRemote(id: string): Observable<void> {
    return this.http.delete<void>(`/api/config-remotes/${id}`);
  }

  // Proves the repository answers and the credential is accepted. Writes
  // nothing - so a wrong token is found on the screen that sets it.
  checkConfigRemote(id: string): Observable<ConfigRemoteCheck> {
    return this.http.post<ConfigRemoteCheck>(`/api/config-remotes/${id}/check`, {});
  }

  // ── snapshots (STORE-05) ───────────────────────────────────────────────────

  backupInfo(): Observable<BackupInfo> {
    return this.http.get<BackupInfo>('/api/backup/info');
  }

  // A coherent copy of the whole database, taken while the gateway runs. Blob,
  // not text: this is a binary file and reading it as a string would corrupt it.
  snapshot(format?: DatabaseKind): Observable<Blob> {
    return this.http.get('/api/backup', { responseType: 'blob', params: format ? { format } : {} });
  }

  // The whole database into a PostgreSQL server, the gateway paused (the move
  // to a cluster). The URL is used for the copy and kept nowhere.
  // What a target server says before anything is copied. Reads only.
  checkDatabase(target: DatabaseTarget): Observable<DatabaseProbe> {
    return this.http.post<DatabaseProbe>('/api/backup/check', target);
  }

  copyDatabase(target: DatabaseTarget): Observable<DatabaseCopy> {
    return this.http.post<DatabaseCopy>('/api/backup/copy', target);
  }

  // Dismisses the remembered copy.
  forgetCopy(): Observable<void> {
    return this.http.delete<void>('/api/backup/last-copy');
  }

  // ── vault ──────────────────────────────────────────────────────────────────

  listVault(): Observable<VaultEntry[]> {
    return this.http.get<VaultEntry[]>('/api/vault');
  }

  // Creates or replaces an entry. On an existing SECRET, an empty value keeps
  // the stored one (the console never receives it, so it cannot resend it).
  saveVaultEntry(
    entry: Partial<VaultEntry> & { name: string; scope: string },
  ): Observable<VaultEntry> {
    const { name, scope, ...body } = entry;
    return this.http.put<VaultEntry>(
      `/api/vault/${encodeURIComponent(scope)}/${encodeURIComponent(name)}`,
      body,
    );
  }

  // Moves a secret the SERVER holds into a new vault entry and points the field
  // at it. Nothing sensitive travels either way: the request names a location,
  // the answer names an entry.
  stashSecret(
    at: SecretLocation,
    name: string,
    description = '',
    expiresAt = 0,
  ): Observable<{ name: string; scope: string; ref: string }> {
    return this.http.post<{ name: string; scope: string; ref: string }>('/api/vault/stash', {
      ...at,
      name,
      description,
      expiresAt,
    });
  }

  // The vault as an ENCRYPTED file (VAULT-03). A POST, because a passphrase has
  // no business being in a URL where it would land in logs and history.
  exportVault(passphrase: string): Observable<string> {
    return this.http.post('/api/vault/export', { passphrase }, { responseType: 'text' });
  }

  importVault(file: string, passphrase: string, overwrite: boolean): Observable<VaultImportReport> {
    return this.http.post<VaultImportReport>('/api/vault/import', {
      passphrase,
      file: JSON.parse(file),
      overwrite,
    });
  }

  // Refused with 409 while the configuration still references the entry.
  deleteVaultEntry(scope: string, name: string): Observable<void> {
    return this.http.delete<void>(
      `/api/vault/${encodeURIComponent(scope)}/${encodeURIComponent(name)}`,
    );
  }

  // Previews an identity config WITHOUT saving it (the editor's draft). The
  // caller values are the server's fixed sample: only the shape is ours.
  previewIdentity(
    routeName: string,
    identity: IdentityForward,
    page?: { roleMap?: Record<string, string> },
  ): Observable<IdentityPreview> {
    return this.http.post<IdentityPreview>('/api/identity/preview', {
      routeName,
      identity,
      ...(page ? { page: true, roleMap: page.roleMap } : {}),
    });
  }

  logout(): Observable<unknown> {
    return this.http.post('/logout', null, { responseType: 'text' });
  }

  // ── identity ───────────────────────────────────────────────────────────────

  me(): Observable<Me> {
    return this.http.get<Me>('/api/me');
  }

  // What this installation is: edition, unlocked features, mode. One endpoint,
  // so a locked control on one screen and a hidden entry on another cannot
  // disagree.
  userFields(): Observable<{ fields: UserFieldDef[] }> {
    return this.http.get<{ fields: UserFieldDef[] }>('/api/model/user-fields');
  }

  // `routes` names the routes the change was carried to: a field added is
  // ticked on every route that declares facts, a field removed leaves them.
  saveUserFields(fields: UserFieldDef[]): Observable<{ fields: UserFieldDef[]; routes?: string[] }> {
    return this.http.put<{ fields: UserFieldDef[]; routes?: string[] }>('/api/model/user-fields', {
      fields,
    });
  }

  accountPreferences(): Observable<AccountPreferences> {
    return this.http.get<AccountPreferences>('/api/model/account-preferences');
  }

  // `routes` names the routes the change was carried to, as for the fields.
  saveAccountPreferences(
    preferences: AccountPreferences,
  ): Observable<{ preferences: AccountPreferences; routes?: string[] }> {
    return this.http.put<{ preferences: AccountPreferences; routes?: string[] }>(
      '/api/model/account-preferences',
      preferences,
    );
  }

  // The same model for an organisation (MODEL-03): defined beside the
  // account's, filled on the tenant's General screen.
  tenantFields(): Observable<{ fields: UserFieldDef[] }> {
    return this.http.get<{ fields: UserFieldDef[] }>('/api/model/tenant-fields');
  }

  saveTenantFields(fields: UserFieldDef[]): Observable<{ fields: UserFieldDef[]; routes?: string[] }> {
    return this.http.put<{ fields: UserFieldDef[]; routes?: string[] }>('/api/model/tenant-fields', {
      fields,
    });
  }

  edition(): Observable<Edition> {
    return this.http.get<Edition>('/api/edition');
  }

  // Root: verified by the server before it is kept; answers the edition.
  putLicense(license: string): Observable<Edition> {
    return this.http.put<Edition>('/api/license', { license });
  }

  // Root: back to what the image is without one; answers the edition.
  deleteLicense(): Observable<Edition> {
    return this.http.delete<Edition>('/api/license');
  }

  infrastructure(): Observable<Infrastructure> {
    return this.http.get<Infrastructure>('/api/infrastructure');
  }

  updates(): Observable<Updates> {
    return this.http.get<Updates>('/api/updates');
  }

  // Root: turning it on reads the list at once, and answers what it found.
  setUpdates(enabled: boolean): Observable<Updates> {
    return this.http.put<Updates>('/api/updates', { enabled });
  }

  setTenancy(tenancy: 'single' | 'multi'): Observable<Edition> {
    return this.http.put<Edition>('/api/settings/tenancy', { tenancy });
  }

  listUsers(): Observable<User[]> {
    return this.http.get<User[]>('/api/users');
  }

  // invite: the person is mailed a link to choose their password and none is
  // shown (AUTH-25); otherwise the answer carries the one-time password.
  createUser(user: Partial<User>, invite = false): Observable<CreatedUser> {
    return this.http.post<CreatedUser>(invite ? '/api/users?invite=true' : '/api/users', user);
  }

  updateUser(user: User): Observable<User> {
    return this.http.put<User>(`/api/users/${encodeURIComponent(user.id)}`, user);
  }

  // Force a change at the next sign-in, KEEPING the password in place - a
  // reset would replace it with a temporary one somebody has to carry to its
  // owner. Local accounts only: an account signing in through an authority has
  // no password here to change.
  mustChangePassword(id: string): Observable<{ users: number }> {
    return this.http.post<{ users: number }>(`/api/users/${id}/must-change-password`, null);
  }

  // Every local account at once, minus the caller (app-admin): the answer to a
  // leak, where the question is not which account but all of them.
  mustChangePasswordForAll(): Observable<{ users: number }> {
    return this.http.post<{ users: number }>('/api/users/must-change-password', null);
  }

  // The dev capability taken from every account but root's (DEV-01): how a
  // production gateway closes its developer surface. Answers how many changed.
  clearDevForAll(): Observable<{ users: number }> {
    return this.http.post<{ users: number }>('/api/users/clear-dev', null);
  }

  // byMail: a link to choose a new one is mailed instead (AUTH-25).
  resetPassword(id: string, byMail = false): Observable<PasswordReset> {
    return this.http.post<PasswordReset>(
      `/api/users/${encodeURIComponent(id)}/reset-password${byMail ? '?send=mail' : ''}`,
      null,
    );
  }

  // A user's sign-in history (root scope), newest first.
  // How this person can get in through an authority, and what that authority
  // said about them last time - the reported groups above all, since those are
  // what any mapping would be written against.
  userIdentities(id: string): Observable<UserIdentities> {
    return this.http.get<UserIdentities>(`/api/users/${encodeURIComponent(id)}/identities`);
  }

  // The OTHER addresses of an account: what it is also known by at the
  // authorities it signs in through. Its own address is the account's `email`.
  userEmails(id: string): Observable<OtherEmail[]> {
    return this.http.get<OtherEmail[]>(`/api/users/${encodeURIComponent(id)}/emails`);
  }
  // Replaces them whole; answers the list as stored.
  setUserEmails(id: string, emails: string[]): Observable<OtherEmail[]> {
    return this.http.put<OtherEmail[]>(`/api/users/${encodeURIComponent(id)}/emails`, emails);
  }

  userLogins(id: string): Observable<LoginEvent[]> {
    return this.http.get<LoginEvent[]>(`/api/users/${encodeURIComponent(id)}/logins`);
  }

  deleteUser(id: string): Observable<void> {
    return this.http.delete<void>(`/api/users/${encodeURIComponent(id)}`);
  }

  listTenants(): Observable<Tenant[]> {
    return this.http.get<Tenant[]>('/api/tenants');
  }

  createTenant(tenant: Partial<Tenant>): Observable<Tenant> {
    return this.http.post<Tenant>('/api/tenants', tenant);
  }

  getTenant(id: string): Observable<Tenant> {
    return this.http.get<Tenant>(`/api/tenants/${encodeURIComponent(id)}`);
  }

  updateTenant(tenant: Tenant): Observable<Tenant> {
    return this.http.put<Tenant>(`/api/tenants/${encodeURIComponent(tenant.id)}`, tenant);
  }

  deleteTenant(id: string): Observable<void> {
    return this.http.delete<void>(`/api/tenants/${encodeURIComponent(id)}`);
  }

  listMembers(tenantId: string): Observable<Member[]> {
    return this.http.get<Member[]>(`/api/tenants/${encodeURIComponent(tenantId)}/members`);
  }

  putMember(m: Membership): Observable<Membership> {
    return this.http.put<Membership>(
      `/api/tenants/${encodeURIComponent(m.tenantId)}/members/${encodeURIComponent(m.userId)}`,
      m,
    );
  }

  deleteMember(tenantId: string, userId: string): Observable<void> {
    return this.http.delete<void>(
      `/api/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}`,
    );
  }

  // Ownership transfer (TENANT-02): reassigns Tenant.ownerId. Only root or the
  // current owner may; the new owner need not be a member. Returns the tenant.
  transferOwner(tenantId: string, userId: string): Observable<Tenant> {
    return this.http.post<Tenant>(`/api/tenants/${encodeURIComponent(tenantId)}/owner`, { userId });
  }

  // Tenant-scoped reset (the target must be a member; resetting a root account
  // still requires root). Returns the one-time temporary password.
  resetMemberPassword(tenantId: string, userId: string, byMail = false): Observable<PasswordReset> {
    return this.http.post<PasswordReset>(
      `/api/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}/reset-password${byMail ? '?send=mail' : ''}`,
      null,
    );
  }

  // Tenant-scoped sign-in history (the target must be a member).
  memberLogins(tenantId: string, userId: string): Observable<LoginEvent[]> {
    return this.http.get<LoginEvent[]>(
      `/api/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}/logins`,
    );
  }

  // The phones paired with an account (Enterprise): every tenant's without a
  // tenantId (root, app admin), that tenant's only with one (its admins).
  pairings(userId: string, tenantId = ''): Observable<PairedPhone[]> {
    return this.http.get<PairedPhone[]>(`${pairingsBase(userId, tenantId)}`);
  }

  // Removes a paired phone, and ends the sessions its app opened.
  removePairing(userId: string, pairingId: string, tenantId = ''): Observable<void> {
    return this.http.delete<void>(`${pairingsBase(userId, tenantId)}/${encodeURIComponent(pairingId)}`);
  }

  // ── RBAC: roles (global) ──────────────────────────────────────────────────
  listRoles(): Observable<Role[]> {
    return this.http.get<Role[]>('/api/roles');
  }
  createRole(role: Partial<Role>): Observable<Role> {
    return this.http.post<Role>('/api/roles', role);
  }
  // `was` is the name the role is stored under; a body naming another one is
  // refused, since a role cannot be renamed.
  updateRole(was: string, role: Role): Observable<Role> {
    return this.http.put<Role>(`/api/roles/${encodeURIComponent(was)}`, role);
  }
  deleteRole(name: string): Observable<void> {
    return this.http.delete<void>(`/api/roles/${encodeURIComponent(name)}`);
  }

  // ── RBAC: groups (per tenant) ─────────────────────────────────────────────
  // ── group rules (RBAC-10) ──────────────────────────────────────────────────

  listGroupRules(tenantId: string): Observable<GroupRule[]> {
    return this.http.get<GroupRule[]>(`/api/tenants/${encodeURIComponent(tenantId)}/group-rules`);
  }

  saveGroupRule(tenantId: string, rule: Partial<GroupRule>): Observable<GroupRule> {
    const base = `/api/tenants/${encodeURIComponent(tenantId)}/group-rules`;
    return rule.id
      ? this.http.put<GroupRule>(`${base}/${encodeURIComponent(rule.id)}`, rule)
      : this.http.post<GroupRule>(base, rule);
  }

  deleteGroupRule(tenantId: string, id: string): Observable<void> {
    return this.http.delete<void>(
      `/api/tenants/${encodeURIComponent(tenantId)}/group-rules/${encodeURIComponent(id)}`,
    );
  }

  // The group names the authorities have actually been heard to say. Offered
  // in the editor so nobody retypes a DN from memory: a rule written against a
  // remembered name matches nothing, silently.
  reportedGroups(tenantId: string): Observable<string[]> {
    return this.http.get<string[]>(
      `/api/tenants/${encodeURIComponent(tenantId)}/group-rules/reported`,
    );
  }

  listGroups(tenantId: string): Observable<Group[]> {
    return this.http.get<Group[]>(`/api/tenants/${encodeURIComponent(tenantId)}/groups`);
  }
  createGroup(tenantId: string, group: Partial<Group>): Observable<Group> {
    return this.http.post<Group>(`/api/tenants/${encodeURIComponent(tenantId)}/groups`, group);
  }
  updateGroup(group: Group): Observable<Group> {
    return this.http.put<Group>(
      `/api/tenants/${encodeURIComponent(group.tenantId)}/groups/${encodeURIComponent(group.id)}`,
      group,
    );
  }
  deleteGroup(tenantId: string, id: string): Observable<void> {
    return this.http.delete<void>(
      `/api/tenants/${encodeURIComponent(tenantId)}/groups/${encodeURIComponent(id)}`,
    );
  }

  // ── RBAC: member ↔ groups (per tenant) ────────────────────────────────────
  memberGroups(tenantId: string, userId: string): Observable<string[]> {
    return this.http.get<string[]>(
      `/api/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}/groups`,
    );
  }
  // Every member's group ids in a tenant, keyed by account, in ONE call: the
  // members' table reads it whole instead of asking once per member. A member
  // holding no group is absent from the answer.
  tenantMemberGroups(tenantId: string): Observable<Record<string, string[]>> {
    return this.http.get<Record<string, string[]>>(`/api/tenants/${encodeURIComponent(tenantId)}/member-groups`);
  }
  // Gives a group to several members and takes it from several others in ONE
  // write: a whole column of the members' table. Answers the tenant's member
  // groups as they now stand.
  moveGroupMembers(
    tenantId: string,
    groupId: string,
    add: string[],
    remove: string[],
  ): Observable<Record<string, string[]>> {
    return this.http.put<Record<string, string[]>>(
      `/api/tenants/${encodeURIComponent(tenantId)}/groups/${encodeURIComponent(groupId)}/members`,
      { add, remove },
    );
  }
  setMemberGroups(tenantId: string, userId: string, groupIds: string[]): Observable<string[]> {
    return this.http.put<string[]>(
      `/api/tenants/${encodeURIComponent(tenantId)}/members/${encodeURIComponent(userId)}/groups`,
      groupIds,
    );
  }

  branding(): Observable<Branding> {
    return this.http.get<Branding>('/api/branding');
  }

  saveBranding(b: Branding): Observable<Branding> {
    return this.http.put<Branding>('/api/branding', b);
  }

  listThemes(): Observable<Theme[]> {
    return this.http.get<Theme[]>('/api/themes');
  }

  // Built-in starting palettes (THEME-04) - offered under the "+" button.
  listFonts(): Observable<FontCatalogue> {
    return this.http.get<FontCatalogue>('/api/themes/fonts');
  }

  listPresets(): Observable<Theme[]> {
    return this.http.get<Theme[]>('/api/themes/presets');
  }

  // What the theme editor's preview can render beside a palette: the flow-page
  // specimen, and one entry per mailed message. Served rather than listed in
  // the console so that adding a template is a change in one place.
  previewTemplates(): Observable<PreviewCatalogue> {
    return this.http.get<PreviewCatalogue>('/api/themes/templates');
  }

  // Every language this gateway can render, and how complete each one is.
  locales(): Observable<LocaleView[]> {
    return this.http.get<LocaleView[]>('/api/locales');
  }

  // One language's strings: a screen's worth when a template is named, the
  // whole catalogue otherwise (which is what an export carries).
  localeStrings(code: string, template?: string): Observable<LocaleStrings> {
    const q = template ? `?template=${encodeURIComponent(template)}` : '';
    return this.http.get<LocaleStrings>(`/api/locales/${encodeURIComponent(code)}${q}`);
  }

  // Save corrections. `full` replaces the language's whole layer, which is
  // what an import does: a file is the complete picture of what it carries.
  saveLocale(
    code: string,
    entries: Record<string, string>,
    opts: { full?: boolean; template?: string } = {},
  ): Observable<LocaleStrings> {
    const q = opts.template ? `?template=${encodeURIComponent(opts.template)}` : '';
    return this.http.put<LocaleStrings>(`/api/locales/${encodeURIComponent(code)}${q}`, {
      entries,
      full: !!opts.full,
    });
  }

  // Put a language back to what the product ships, whole.
  resetLocale(code: string): Observable<void> {
    return this.http.delete<void>(`/api/locales/${encodeURIComponent(code)}`);
  }

  createTheme(theme: Partial<Theme>): Observable<Theme> {
    return this.http.post<Theme>('/api/themes', theme);
  }

  updateTheme(theme: Theme): Observable<Theme> {
    return this.http.put<Theme>(`/api/themes/${encodeURIComponent(theme.id)}`, theme);
  }

  deleteTheme(id: string): Observable<void> {
    return this.http.delete<void>(`/api/themes/${encodeURIComponent(id)}`);
  }

  activateTheme(id: string): Observable<Theme> {
    return this.http.post<Theme>(`/api/themes/${encodeURIComponent(id)}/activate`, null);
  }

  settings(): Observable<Settings> {
    return this.http.get<Settings>('/api/settings');
  }

  private saveSettings(s: Settings): Observable<Settings> {
    return this.http.put<Settings>('/api/settings', s);
  }

  // PUT /api/settings replaces the whole object and carries no revision: a
  // write built on what a screen read when it opened puts back, field by
  // field, whatever somebody changed since. So a change reads the settings
  // again right before writing and applies only itself on top, and the writes
  // go one after the other: two switches flipped in a row both land.
  private settingsWrites: Promise<unknown> = Promise.resolve();

  updateSettings(change: Partial<Settings> | ((s: Settings) => Partial<Settings>)): Observable<Settings> {
    return defer(() => {
      const write = () =>
        firstValueFrom(
          this.settings().pipe(
            switchMap((s) => this.saveSettings({ ...s, ...(typeof change === 'function' ? change(s) : change) })),
          ),
        );
      const done = this.settingsWrites.then(write, write);
      this.settingsWrites = done.catch(() => undefined);
      return from(done);
    });
  }


  // The audit trail, scoped server-side to the caller (root/app-admin see all,
  // a tenant admin only their tenants'). Filters ride as query params.
  // How long the trail keeps an event (AUD-02), and an audited call (AUD-04),
  // root only.
  auditSettings(): Observable<AuditSettings> {
    return this.http.get<AuditSettings>('/api/settings/audit');
  }

  // The pause (store/pause.go): every write stops on every node, for a
  // database move. Read by anyone holding the console, set by root.
  getPause(): Observable<{ paused: boolean }> {
    return this.http.get<{ paused: boolean }>('/api/backup/pause');
  }

  setPause(paused: boolean): Observable<{ paused: boolean }> {
    return this.http.put<{ paused: boolean }>('/api/backup/pause', { paused });
  }

  // One retention or the other: the one left out stays as it is.
  setAuditRetention(p: { retentionDays?: number; endpointRetentionDays?: number }): Observable<AuditSettings> {
    return this.http.put<AuditSettings>('/api/settings/audit', p);
  }

  // How long a finished delayed action is kept before the sweep (SCHED-02),
  // root only - the same shape as the trail's retention above.
  scheduleSettings(): Observable<{ retentionDays: number; choices: number[] }> {
    return this.http.get<{ retentionDays: number; choices: number[] }>('/api/settings/schedules');
  }

  setScheduleRetention(days: number): Observable<{ retentionDays: number; choices: number[] }> {
    return this.http.put<{ retentionDays: number; choices: number[] }>('/api/settings/schedules', {
      retentionDays: days,
      choices: [],
    });
  }

  // The identity API of the internal plane: its switch and who may call.
  identityApi(): Observable<IdentityApi> {
    return this.http.get<IdentityApi>('/api/settings/identity-api');
  }

  setIdentityApi(enabled: boolean, mode: InternalAccessMode, callers: string[]): Observable<IdentityApi> {
    return this.http.put<IdentityApi>('/api/settings/identity-api', { enabled, access: { mode, callers } });
  }

  // Application mail (NOTIF-06). 404 on the community image.
  appMail(): Observable<AppMail> {
    return this.http.get<AppMail>('/api/settings/mail-relay/application');
  }

  setAppMail(write: AppMailWrite): Observable<AppMail> {
    return this.http.put<AppMail>('/api/settings/mail-relay/application', write);
  }

  // One message, sent exactly as a service's would be: JSON alone, or with
  // its files as a multipart request (the message as the part "message").
  tryAppMail(message: AppMailMessage, files: File[] = []): Observable<{ accepted: string[]; attachments: number }> {
    let body: AppMailMessage | FormData = message;
    if (files.length) {
      body = new FormData();
      body.append('message', new Blob([JSON.stringify(message)], { type: 'application/json' }));
      for (const file of files) body.append('attachments', file, file.name);
    }
    return this.http.post<{ accepted: string[]; attachments: number }>(
      '/api/settings/mail-relay/application/try',
      body,
    );
  }

  // Who may call the scheduler's API on the internal plane, and how they are
  // recognised (SCHED-01). Read by the Scheduler's readers, changed by an
  // infrastructure administrator.
  internalAccess(): Observable<InternalAccess> {
    return this.http.get<InternalAccess>('/api/settings/internal-access');
  }

  setInternalAccess(mode: InternalAccessMode, callers: string[]): Observable<InternalAccess> {
    return this.http.put<InternalAccess>('/api/settings/internal-access', { mode, callers });
  }

  // The mobile portal (MOBILE-03). 404 on the community image.
  mobilePortal(): Observable<MobilePortal> {
    return this.http.get<MobilePortal>('/api/mobile/portal');
  }

  setMobilePortal(portal: MobilePortal): Observable<MobilePortal> {
    return this.http.put<MobilePortal>('/api/mobile/portal', portal);
  }

  // A test notification to the caller's own paired devices (MOBILE-04).
  testMobilePush(): Observable<MobilePushTest> {
    return this.http.post<MobilePushTest>('/api/mobile/test', {});
  }

  // The phone test address (MOBILE-08). 404 on the community image. Opening
  // waits for the tunnel to answer, which can take tens of seconds.
  mobileTestAddress(): Observable<MobileTestAddress> {
    return this.http.get<MobileTestAddress>('/api/mobile/test-address');
  }

  openMobileTestAddress(minutes: number): Observable<MobileTestAddress> {
    return this.http.post<MobileTestAddress>('/api/mobile/test-address', { minutes });
  }

  closeMobileTestAddress(): Observable<MobileTestAddress> {
    return this.http.delete<MobileTestAddress>('/api/mobile/test-address');
  }

  // The notifications (NOTIF-05). 404 on the community image.
  notifySettings(): Observable<NotifySettings> {
    return this.http.get<NotifySettings>('/api/notifications/settings');
  }

  setNotifySettings(write: NotifySettingsWrite): Observable<NotifySettings> {
    return this.http.put<NotifySettings>('/api/notifications/settings', write);
  }

  // Who may publish, in the shape the access drawer edits.
  notifyAccess(): Observable<InternalAccess> {
    return this.notifySettings().pipe(map((s) => s.access));
  }

  setNotifyAccess(mode: InternalAccessMode, callers: string[]): Observable<InternalAccess> {
    return this.http
      .put<NotifySettings>('/api/notifications/access', { mode, callers })
      .pipe(map((s) => s.access));
  }

  sentNotifications(tenant = ''): Observable<SentNotification[]> {
    const params = tenant ? new HttpParams().set('tenant', tenant) : undefined;
    return this.http.get<SentNotification[]>('/api/notifications', { params });
  }

  notificationReaders(id: string): Observable<NotificationReader[]> {
    return this.http.get<NotificationReader[]>(`/api/notifications/${encodeURIComponent(id)}/readers`);
  }

  withdrawNotification(id: string): Observable<void> {
    return this.http.delete<void>(`/api/notifications/${encodeURIComponent(id)}`);
  }

  // The tenant level: its administrator's switch, and what was sent to it.
  tenantNotify(tenantId: string): Observable<TenantNotify> {
    return this.http.get<TenantNotify>(`/api/tenants/${encodeURIComponent(tenantId)}/notifications/settings`);
  }

  setTenantNotify(tenantId: string, on: boolean): Observable<TenantNotify> {
    return this.http.put<TenantNotify>(`/api/tenants/${encodeURIComponent(tenantId)}/notifications/settings`, { on });
  }

  tenantNotifications(tenantId: string): Observable<SentNotification[]> {
    return this.http.get<SentNotification[]>(`/api/tenants/${encodeURIComponent(tenantId)}/notifications`);
  }

  tenantNotificationReaders(tenantId: string, id: string): Observable<NotificationReader[]> {
    return this.http.get<NotificationReader[]>(
      `/api/tenants/${encodeURIComponent(tenantId)}/notifications/${encodeURIComponent(id)}/readers`,
    );
  }

  withdrawTenantNotification(tenantId: string, id: string): Observable<void> {
    return this.http.delete<void>(
      `/api/tenants/${encodeURIComponent(tenantId)}/notifications/${encodeURIComponent(id)}`,
    );
  }

  // The notification builder on the tenant's page: what it offers, and the
  // message sent the way a service sends it.
  tenantNotifyCompose(tenantId: string): Observable<NotifyCompose> {
    return this.http.get<NotifyCompose>(`/api/tenants/${encodeURIComponent(tenantId)}/notifications/compose`);
  }

  publishTenantNotification(tenantId: string, message: object): Observable<NotifyPublished> {
    return this.http.post<NotifyPublished>(`/api/tenants/${encodeURIComponent(tenantId)}/notifications`, message);
  }

  // The trail as a CSV file (STORE-06): the same filters, the same perimeter.
  auditExportUrl(q: AuditQuery = {}): string {
    let params = new HttpParams();
    for (const [k, v] of Object.entries(q)) {
      if (v !== undefined && v !== null && v !== '') params = params.set(k, String(v));
    }
    const qs = params.toString();
    return '/api/audit/export' + (qs ? '?' + qs : '');
  }

  // Who is signed in where (CONSOLE-08): root reads both planes, an
  // application administrator the applications' only.
  listSessions(q: { q?: string; plane?: string; limit?: number; offset?: number }): Observable<{
    sessions: LiveSession[];
    total: number;
  }> {
    let params = new HttpParams();
    for (const [k, v] of Object.entries(q)) {
      if (v !== undefined && v !== null && v !== '') params = params.set(k, String(v));
    }
    return this.http.get<{ sessions: LiveSession[]; total: number }>('/api/sessions', { params });
  }

  revokeSession(id: string): Observable<void> {
    return this.http.delete<void>(`/api/sessions/${encodeURIComponent(id)}`);
  }

  listAudit(q: AuditQuery = {}): Observable<AuditEvent[]> {
    let params = new HttpParams();
    for (const [k, v] of Object.entries(q)) {
      if (v !== undefined && v !== null && v !== '') params = params.set(k, String(v));
    }
    return this.http.get<AuditEvent[]>('/api/audit', { params });
  }

  // Control-plane API tokens (root-only): headless access to the admin port,
  // the foundation for a future CLI or MCP server. The clear token is returned
  // exactly once, on creation.
  // The agent endpoint's switch (MCP-01), root only. It ships off: a token is
  // required either way, so this says the door exists at all.
  getAgentEndpoint(): Observable<{ enabled: boolean }> {
    return this.http.get<{ enabled: boolean }>('/api/settings/agent');
  }

  setAgentEndpoint(enabled: boolean): Observable<{ enabled: boolean }> {
    return this.http.put<{ enabled: boolean }>('/api/settings/agent', {
      enabled,
    });
  }

  // Where this gateway's traces go (OBS-04). `enterprise` is read-only: which
  // image is running is decided by what was deployed, never by a request. What comes back is RAW: a
  // header value of `${otlp-token}` is the reference as written, never the
  // secret behind it - the exporter resolves it at the moment of the call.
  telemetrySetting(): Observable<TelemetrySetting> {
    return this.http.get<TelemetrySetting>('/api/settings/telemetry');
  }

  setTelemetrySetting(cfg: TelemetryConfig): Observable<TelemetrySetting> {
    return this.http.put<TelemetrySetting>('/api/settings/telemetry', cfg);
  }

  plugSetting(): Observable<PlugState> {
    return this.http.get<PlugState>('/api/settings/plug');
  }

  setPlugSetting(cfg: PlugSetting): Observable<PlugState> {
    return this.http.put<PlugState>('/api/settings/plug', cfg);
  }

  plugDevelopers(): Observable<PlugPeople> {
    return this.http.get<PlugPeople>('/api/plug/developers');
  }

  plugSessions(): Observable<PlugSession[]> {
    return this.http.get<PlugSession[]>('/api/plug/sessions');
  }

  closePlugSession(id: string): Observable<void> {
    return this.http.post<void>(`/api/plug/sessions/${encodeURIComponent(id)}/close`, {});
  }

  // Asks the address ON SCREEN whether anything answers, before saving it. The
  // gateway posts an empty OTLP batch, so nothing is recorded anywhere.
  testTelemetry(probe: {
    endpoint: string;
    headers?: Record<string, string>;
    // Asks the metrics path too: a backend may take traces and nothing else.
    metrics?: boolean;
  }): Observable<{ status: number; ms: number }> {
    return this.http.post<{ status: number; ms: number }>('/api/settings/telemetry/test', probe);
  }

  // Every account's application tokens (AUTH-09): seen and revoked by an
  // application administrator, never minted here.
  listDataTokens(q = ''): Observable<DataToken[]> {
    return this.http.get<DataToken[]>('/api/data-tokens', { params: q ? { q } : {} });
  }

  revokeDataToken(id: string): Observable<void> {
    return this.http.delete<void>(`/api/data-tokens/${encodeURIComponent(id)}`);
  }

  listAdminTokens(): Observable<AdminToken[]> {
    return this.http.get<AdminToken[]>('/api/admin-tokens');
  }

  // `user` is the account the token ACTS AS, for a service's own credential
  // (SCHED-01): a scheduled call runs as the token's account, so a backend's
  // token is minted for the service account, not for the operator minting it.
  // Empty is the caller, which is what an operator's own token is.
  createAdminToken(
    name: string,
    days: number,
    scope: TokenScope,
    from: string,
  ): Observable<AdminTokenCreated> {
    return this.http.post<AdminTokenCreated>('/api/admin-tokens', {
      name,
      days,
      scope,
      from,
    });
  }

  // What a token may do, changed without touching the token: the secret is a
  // hash and encodes none of this, so whoever holds the key keeps holding the
  // same key. Which is what makes narrowing one cheap.
  updateAdminToken(
    id: string,
    name: string,
    days: number | null,
    scope: TokenScope,
    from: string,
  ): Observable<AdminToken> {
    // null leaves `days` out, which keeps the expiry the token has.
    return this.http.put<AdminToken>(`/api/admin-tokens/${encodeURIComponent(id)}`, {
      name,
      ...(days === null ? {} : { days }),
      scope,
      from,
    });
  }

  // A new secret for the same token: name, perimeter, domain, addresses and
  // expiry all stay, so the audit keeps one history for one credential and the
  // only thing to change anywhere is the value in one config. The old secret
  // stops working at once - which is what a rotation is.
  renewAdminToken(id: string): Observable<AdminTokenCreated> {
    return this.http.post<AdminTokenCreated>(
      `/api/admin-tokens/${encodeURIComponent(id)}/renew`,
      {},
    );
  }

  toggleAdminToken(id: string, enabled: boolean): Observable<void> {
    return this.http.post<void>(`/api/admin-tokens/${encodeURIComponent(id)}/toggle`, { enabled });
  }

  // ── TLS (SSL-01/02/03/05) ──────────────────────────────────────────────────

  listCertificates(): Observable<Certificate[]> {
    return this.http.get<Certificate[]>('/api/certificates');
  }

  // ── trusted authorities, for the upstreams in HTTPS (SSL-09) ──────────────

  listTrustedAuthorities(): Observable<TrustedAuthority[]> {
    return this.http.get<TrustedAuthority[]>('/api/trusted-authorities');
  }

  createTrustedAuthority(body: { name: string; pem: string }): Observable<TrustedAuthority> {
    return this.http.post<TrustedAuthority>('/api/trusted-authorities', body);
  }

  platformAuthorities(): Observable<PlatformAuthorities> {
    return this.http.get<PlatformAuthorities>('/api/trusted-authorities/platform');
  }

  httpsSwitch(): Observable<HttpsSwitch[]> {
    return this.http.get<HttpsSwitch[]>('/api/trusted-authorities/https-switch');
  }

  takePlatformAuthority(ref: string, name = ''): Observable<TrustedAuthority> {
    return this.http.post<TrustedAuthority>('/api/trusted-authorities/platform', { ref, name });
  }

  // Several platform authorities in ONE call: each is trusted or refused on its
  // own, and the answer says which, with the reason.
  takePlatformAuthorities(refs: string[]): Observable<{ taken: TrustedAuthority[]; failed: Record<string, string> }> {
    return this.http.post<{ taken: TrustedAuthority[]; failed: Record<string, string> }>(
      '/api/trusted-authorities/platform/batch',
      { refs },
    );
  }

  // The routes named, moved to their https target in ONE call. A route that is
  // refused is named in `failed` with the reason, and does not stop the others.
  applyHttpsSwitch(
    switches: { routeId: string; to: string }[],
  ): Observable<{ switched: string[]; failed: Record<string, string> }> {
    return this.http.post<{ switched: string[]; failed: Record<string, string> }>(
      '/api/trusted-authorities/https-switch',
      { switches },
    );
  }

  deleteTrustedAuthority(id: string): Observable<void> {
    return this.http.delete<void>(`/api/trusted-authorities/${encodeURIComponent(id)}`);
  }

  // Import: a PEM pair, or a PKCS#12 keystore as base64. One endpoint, because
  // to an operator it is one gesture - "here is what I already have".
  importCertificate(
    body: CertPlacement & {
      certPem?: string;
      keyPem?: string;
      keystore?: string;
      password?: string;
    },
  ): Observable<Certificate> {
    return this.http.post<Certificate>('/api/certificates/import', body);
  }

  // What the runtime mounted in this container, and one of its certificates
  // taken into the pool by its paths.
  mountedCertificates(): Observable<{ mounts: MountedPki[]; why?: string }> {
    return this.http.get<{ mounts: MountedPki[]; why?: string }>('/api/certificates/mounted');
  }

  createFileCertificate(body: { certPath: string; keyPath: string }): Observable<Certificate> {
    return this.http.post<Certificate>('/api/certificates/file', body);
  }

  askCertManager(body: { kind: string; name: string; plane?: string }): Observable<Certificate> {
    return this.http.post<Certificate>('/api/certificates/cert-manager', body);
  }

  createSelfSigned(req: CertRequest): Observable<Certificate> {
    return this.http.post<Certificate>('/api/certificates/self-signed', req);
  }

  // An order to the authority: in the pool like the others, issued on the
  // first visit once it is placed on a door.
  createAcmeOrder(req: { authority: string; names: string[] } & CertPlacement): Observable<Certificate> {
    return this.http.post<Certificate>('/api/certificates/acme', req);
  }

  // Ask again, once whatever the authority refused for is fixed.
  retryAcmeOrder(id: string): Observable<Certificate> {
    return this.http.post<Certificate>(`/api/certificates/${encodeURIComponent(id)}/retry`, {});
  }

  listAcmeAuthorities(): Observable<{ authorities: AcmeAuthority[]; providers: AcmeProvider[] }> {
    return this.http.get<{ authorities: AcmeAuthority[]; providers: AcmeProvider[] }>(
      '/api/acme/authorities',
    );
  }

  // Saved is checked: the server asks the authority's directory before it
  // keeps anything, and says what is missing.
  saveAcmeAuthority(a: Partial<AcmeAuthority>, id?: string): Observable<AcmeAuthority> {
    return id
      ? this.http.put<AcmeAuthority>(`/api/acme/authorities/${encodeURIComponent(id)}`, a)
      : this.http.post<AcmeAuthority>('/api/acme/authorities', a);
  }

  deleteAcmeAuthority(id: string): Observable<void> {
    return this.http.delete<void>(`/api/acme/authorities/${encodeURIComponent(id)}`);
  }

  createSigningRequest(req: CertRequest): Observable<Certificate> {
    return this.http.post<Certificate>('/api/certificates/signing-request', req);
  }

  adoptCertificate(id: string, certPem: string): Observable<Certificate> {
    return this.http.post<Certificate>(`/api/certificates/${encodeURIComponent(id)}/adopt`, {
      certPem,
    });
  }

  placeCertificate(id: string, placement: CertPlacement): Observable<Certificate> {
    return this.http.put<Certificate>(
      `/api/certificates/${encodeURIComponent(id)}/placement`,
      placement,
    );
  }

  deleteCertificate(id: string): Observable<void> {
    return this.http.delete<void>(`/api/certificates/${encodeURIComponent(id)}`);
  }

  // The two downloads are PEM text, not JSON: they are carried to an authority
  // or into a trust store, so they must arrive as files.
  downloadSigningRequest(id: string): Observable<string> {
    return this.http.get(`/api/certificates/${encodeURIComponent(id)}/signing-request`, {
      responseType: 'text',
    });
  }

  downloadCertificate(id: string): Observable<string> {
    return this.http.get(`/api/certificates/${encodeURIComponent(id)}/pem`, {
      responseType: 'text',
    });
  }

  getTls(): Observable<TlsSettings> {
    return this.http.get<TlsSettings>('/api/settings/tls');
  }

  saveTls(body: { redirect: boolean; hstsMaxAge: number }): Observable<TlsSettings> {
    return this.http.put<TlsSettings>('/api/settings/tls', body);
  }

  // One door's list, replaced; the answer is the whole TLS view, the names
  // as the gateway keeps them (lowercased, each once).
  // Whether a plane's plain door listens on the network (SSL-15).
  saveTlsPorts(plane: 'console' | 'app' | 'internal', ports: { http: boolean }): Observable<TlsSettings> {
    return this.http.put<TlsSettings>(`/api/settings/tls/ports/${plane}`, ports);
  }

  saveDoor(plane: 'console' | 'app', door: DoorSettings): Observable<TlsSettings> {
    return this.http.put<TlsSettings>(`/api/settings/tls/doors/${plane}`, door);
  }

  revokeAdminToken(id: string): Observable<void> {
    return this.http.delete<void>(`/api/admin-tokens/${encodeURIComponent(id)}`);
  }
}
