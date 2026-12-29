import { httpResource } from "@angular/common/http";
import { HttpErrorResponse } from "@angular/common/http";
import {
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  output,
  signal,
  untracked,
  viewChild,
} from "@angular/core";
import { humanIso, withCurrent } from "../../shared/iso-duration";
import { normalUpstream } from "../../shared/upstream";
import {
  FormField,
  type ValidationError,
  form,
  required,
  validate,
} from "@angular/forms/signals";
import { MatAutocompleteModule } from "@angular/material/autocomplete";
import { MatButtonModule } from "@angular/material/button";
import { MatDialog } from "@angular/material/dialog";
import { MatCheckboxModule } from "@angular/material/checkbox";
import { MatDividerModule } from "@angular/material/divider";
import { MatFormFieldModule } from "@angular/material/form-field";
import { MatIconModule } from "@angular/material/icon";
import { MatMenuModule } from "@angular/material/menu";
import { MatInputModule } from "@angular/material/input";
import { MatListModule } from "@angular/material/list";
import { MatTabsModule } from "@angular/material/tabs";
import { NgTemplateOutlet } from "@angular/common";
import { MatSelectModule } from "@angular/material/select";
import { MatSlideToggleModule } from "@angular/material/slide-toggle";
import { MatTooltipModule } from "@angular/material/tooltip";
import { Router, RouterLink } from "@angular/router";
import { firstValueFrom } from "rxjs";
import { DialogsService } from "../../shared/dialogs.service";
import { LOCALE_ID } from "@angular/core";
import {
  Access,
  AccountPreferences,
  ApiService,
  CatalogEntry,
  DiscoveredService,
  Spec,
  IDENTITY_FIELDS,
  IdentityAttr,
  IdentityForward,
  IdentityMechanism,
  Injection,
  LocaleMechanism,
  FixedValue,
  OIDCClient,
  JWT_RESERVED_CLAIMS,
  OIDC_RESERVED_CLAIMS,
  PAGE_USER_FIELDS,
  RateLimit,
  Role,
  LimitHealth,
  Route,
  RouteOperations,
  RouteStray,
  SigningKeys,
  Tenant,
  User,
  USER_BUTTON_POSITIONS,
} from "../../api.service";

import {
  MaintenanceFilterComponent,
  RedirectFilterComponent,
  RespondFilterComponent,
} from "../filters/filter-fields.component";
import { RateLimitsComponent } from "../rate-limits.component";
import { defaultRoleExprFor, runRoleExpr } from "../role-expr";
import { ROLE_SYNTAX } from "../template-highlight";
import { TplCodeComponent } from "../tpl-code.component";
import { MeService } from "../../me.service";
import { humanDuration } from "../../shared/duration";
import { EeLockComponent } from "../../shared/ee-lock.component";
import { FormFieldComponent } from "../../shared/form-field.component";
import { serviceOf } from "../../shared/service-of";
import { Lazy } from "../../shared/lazy";
import {
  UrlInputComponent,
  UrlSuggestion,
} from "../../shared/url-input.component";
import {
  ACCESS_LEVELS,
  AccessEditorComponent,
  AccessState,
  emptyAccess,
  levelShort,
} from "../endpoint-security/access-editor.component";
import { FiltersComponent } from "../filters/filters.component";
import type {
  IdentityPreviewData,
  IdentityPreviewDialogComponent,
} from "../identity-preview-dialog.component";
import {
  argStr,
  cleanPredicates,
  cleanSpecs,
  humanize,
} from "../predicates/args";
import {
  EXTERNAL,
  internalUpstream,
  missingArgs,
  namespaceOf,
  serviceRef,
  svcSpelled,
  upstreamProblem,
} from "./gaps";
import { PredicatesComponent } from "../predicates/predicates.component";
import { InjectionsComponent } from "../custom-code/injections.component";
import { COMMON_LOCALES } from "../../shared/common-locales";
import { canonicalTag, languageName } from "../../shared/language-name";
import { FileButtonComponent } from "../../shared/file-pick";
import { FilesFilterComponent } from "../filters/files-filter.component";
import { errorText } from "../../shared/http-error";

// What an empty language script opens on. A sentence describing an argument
// is read once and forgotten; a line of code that runs names it, shows its
// shape, and can be kept - and the commented reload says what this block is
// standing in for, so nobody saves the example and wonders why the page went
// quiet.
const LOCALE_SCRIPT_SEED = `// The language arrives in \`locale\` ("fr", "en-US"...).
// Called on every change, and once when a page loads.
// Apply it in place - do not reload.
myApp.setLocale(locale);
`;

// Same idea for the colour scheme: the argument is named by working code, and
// the one case nobody thinks of - "auto" - is written down where it is read.
const SCHEME_SCRIPT_SEED = `// The choice arrives in \`colorScheme\`: "light", "dark" or "auto".
// Called on every change, and once when a page loads.
// On "auto", put the application BACK on the system - do not pick a side.
myApp.setTheme(colorScheme);
`;

// The locale mechanisms, each with what it looks like on the wire. The example
// is the explanation: "?lg=fr" says more than a sentence about query strings.
const LOCALE_MECHANISMS: {
  value: LocaleMechanism;
  label: string;
  example: string;
  ui?: boolean;
}[] = [
  {
    value: "accept",
    label: $localize`:@@Mech_accept:Accept-Language only, and reload`,
    example: "Accept-Language: fr, en;q=0.8",
  },
  {
    value: "custom",
    label: $localize`:@@Mech_custom:Custom header, and reload`,
    example: "X-Locale: fr",
  },
  {
    value: "query",
    label: $localize`:@@Mech_query:Query parameter, and navigate`,
    example: "/orders?lg=fr",
  },
  {
    value: "path",
    label: $localize`:@@Mech_path:Path segment, and navigate`,
    example: "/app/fr/orders",
    ui: true,
  },
  {
    value: "script",
    label: $localize`:@@Mech_script:Script, without reload`,
    example: 'myApp.setLocale("fr")',
    ui: true,
  },
];

// The two hooks a route can carry as code, and the draft field each edits.
// One map, so the dialog, the line count and the save all name the same field.
// The route's own CSS and JavaScript are a list of their own (app-injections).
type CodeKind = "onLocaleChange" | "onSchemeChange";
const CODE_FIELD: Record<CodeKind, "localesOnChange" | "schemeScript"> = {
  onLocaleChange: "localesOnChange",
  onSchemeChange: "schemeScript",
};

type Section =
  | "security"
  | "predicates"
  | "gates"
  | "target"
  | "modin"
  | "modout"
  | "limits"
  | "identity"
  | "rolemap"
  | "authforward"
  | "scheme"
  | "button"
  | "locales"
  | "tracing"
  | "custom";

// Every section the drawer knows. A url naming anything else - an old
// bookmark on the General section that no longer exists - lands on Target
// rather than on an empty panel.
const SECTIONS: Section[] = [
  "security",
  "predicates",
  "gates",
  "limits",
  "target",
  "identity",
  "rolemap",
  "tracing",
  "modin",
  "modout",
  "authforward",
  "scheme",
  "button",
  "locales",
  "custom",
];

// Sections that only make sense for one route type - they show disabled (not
// hidden) when the other type is selected.
const UI_SECTIONS: Section[] = ["locales", "scheme", "button", "custom"];

// Sections a route that answers BY ITSELF has no use for. This is not a
// tidying preference: CompileFilters drops every request filter when the route
// carries a terminal one ("incoming filters ignored: this route answers by
// itself, nothing is proxied") and identity forwarding compiles down to one.
// Editing them on a redirect wrote settings the gateway throws away without
// telling anyone but its log.
const PROXY_SECTIONS: Section[] = ["modin", "identity", "rolemap", "authforward"];

// What the drawer calls each section, for the list of what is missing: a gap
// has to say WHERE, and "predicates" is not what the reader sees on the left.
const SECTION_LABEL: Record<Section, string> = {
  security: $localize`:@@Section_security:Security`,
  predicates: $localize`:@@Predicates:Predicates`,
  gates: $localize`:@@Gates:Gates`,
  limits: $localize`:@@Section_limits:Rate limits`,
  target: $localize`:@@Section_target:Target`,
  modin: $localize`:@@Incoming:Incoming`,
  modout: $localize`:@@Outgoing:Outgoing`,
  identity: $localize`:@@Section_identity:Identity`,
  rolemap: $localize`:@@Section_role_mapping:Role mapping`,
  authforward: $localize`:@@Section_auth_forward:Auth forward`,
  scheme: $localize`:@@Section_color_scheme:Color scheme`,
  button: $localize`:@@Section_user_button:User button`,
  locales: $localize`:@@Section_locales:Locales`,
  tracing: $localize`:@@Section_tracing:OpenTelemetry`,
  custom: $localize`:@@Section_page:Page`,
};

// Where a brick's gap is edited, from the phase the catalogue gives it.
function sectionOfPhase(phase: string | undefined): Section {
  switch (phase) {
    case "gate":
      return "gates";
    case "response":
      return "modout";
    case "terminal":
      return "target";
    default:
      return "modin";
  }
}

// One thing standing between this route and Save.
//
// The section travels in the error KIND rather than beside the message: a
// Signal Forms error carries a kind and a message and nothing else, and a
// filter's section is not known until its phase is read. Parsed back out in
// `gaps` below.
interface Gap {
  section: Section | "";
  message: string;
}

function gapError(section: Section | "", message: string): ValidationError {
  return { kind: section ? `gap:${section}` : "gap", message };
}

// The blank lines a respond template carries for comfort in the editor are
// not content: trailing whitespace would ride into the answer an application
// receives, so it is cut on the way out.
// The static head a caller's path must carry to enter the route ("/api/**" ->
// "/api"), which is where the route's own documents live. The SERVER is the
// authority (routing.MatchPrefix); this mirrors it so the screen can say where
// a deposited file will answer before it is deposited.
function matchPrefix(predicates: Spec[]): string {
  for (const p of predicates) {
    if (p.type !== "path") continue;
    const patterns = p.args?.["patterns"];
    const list = Array.isArray(patterns) ? patterns.map(String) : [];
    if (!list.length) return "";
    // Every pattern's static head, then the part they all share.
    let common: string[] | null = null;
    for (const pattern of list) {
      const head: string[] = [];
      for (const segment of pattern.split("/")) {
        if (!segment) continue;
        if (segment.includes("*") || segment.includes("{")) break;
        head.push(segment);
      }
      if (common === null) {
        common = head;
        continue;
      }
      let n = 0;
      while (n < common.length && n < head.length && common[n] === head[n]) n++;
      common = common.slice(0, n);
    }
    return common && common.length ? "/" + common.join("/") : "";
  }
  return "";
}

function trimTemplates(specs: Spec[]): Spec[] {
  return specs.map((s) =>
    s.type === "respond" && typeof s.args?.["body"] === "string"
      ? {
          ...s,
          args: { ...s.args, body: (s.args["body"] as string).trimEnd() },
        }
      : s,
  );
}

// What a new respond template starts as: the identity answer most applications
// expect, laid out over several lines so the shape is readable. JSON ignores
// the whitespace between its tokens, so the indentation costs nothing.
const RESPOND_EXAMPLE = `{
  "name": {{json .Username}},
  "roles": {{json .Roles}}
}


`;

// Predicate types whose server contract requires a \`name\` arg.
const MATCHER_TYPES = ["header", "cookie", "query"];

// Identity-token lifetimes (short by design): the select offers these, humanized.
const IDENTITY_TTL_CHOICES = [
  "PT1M",
  "PT2M",
  "PT5M",
  "PT10M",
  "PT15M",
  "PT30M",
  "PT1H",
];

// The names a new OIDC setup gives two facts, the ones every OIDC library
// reads first. sub needs nothing: it is the account unless a route fixes it.
const OIDC_DEFAULT_NAMES: Record<string, string> = {
  username: "preferred_username",
  fullname: "name",
};

// One fixed value, as edited: the header or the claim, and what it holds.
interface FixedRow {
  name: string;
  value: string;
}

function fixedRows(fixed: FixedValue[] | undefined): FixedRow[] {
  return (fixed ?? []).map((f) => ({ name: f.name, value: f.value }));
}

// The route's base Access as the editor's non-optional shape.
function toAccessState(a: Access | undefined): AccessState {
  if (!a) return emptyAccess();
  const level = a.level ?? "";
  const roles = a.roles ?? [];
  // Normalised on the way IN: exceptions with nothing to except them from are
  // dropped, so a leftover list stops showing a rule that conditions nothing -
  // and stops being saved back the next time the route is touched.
  const capabilities = a.capabilities ?? [];
  const users = level === "" && roles.length === 0 && capabilities.length === 0 ? [] : (a.users ?? []);
  return { level, tenants: a.tenants ?? [], roles, users, capabilities, adminTenants: a.adminTenants ?? [] };
}

// The editable shape of one route: every field the drawer can change, with the
// defaults a fresh route starts on. A pure function of the stored route, so
// the same call seeds the draft and rebuilds the reference the draft is
// compared against to know whether anything was touched.
// custom: the installation's own identity fields (Infra > Model). They are one
// more row in each of the two tables below, not a special case - which is the
// whole point of the feature.
function draftOf(r: Route | null, custom: readonly string[] = []) {
  return {
    name: r?.name ?? "",
    upstream: r?.upstream ?? "",
    enabled: r?.enabled ?? true,
    access: toAccessState(r?.access),
    isUi: r?.isUi ?? false,
    predicates: r?.predicates ?? [],
    filters: r?.filters ?? [],
    // What this route may carry (ROUTE-08). An empty list is a route with no
    // bound, which is what every route is until somebody writes one.
    limits: r?.limits ?? [],
    // How long this upstream may take (ROUTE-07). Undefined is the
    // installation's defaults, and stays undefined rather than becoming a pair
    // of empty strings - a route back on the defaults stores nothing.
    timeouts: r?.timeouts as
      { connect?: string; response?: string } | undefined,
    // ROUTE-09. Off unless somebody turned it on: a breaker turns one kind of
    // failure into another, so it is met because it was chosen.
    breakerOn: r?.breaker?.enabled ?? false,
    breakerTrip: String(r?.breaker?.trip ?? ""),
    breakerCool: r?.breaker?.cool ?? "",
    // API section (SVC-06): the source, then what it needs. specPath is the
    // upstream url for one, the served file name for the other - the field
    // means "where the spec is, relative to this route" in both cases.
    specSource: r?.api?.spec?.type ?? "",
    specPath: r?.api?.spec?.path ?? "",
    specFilename: r?.api?.spec?.filename ?? "",
    // The role mapping turned the way this screen shows it: per catalogue
    // role, the names the application gives it (stored the other way round,
    // application name to catalogue role). Only the ticked roles are here.
    roleAs: roleAsOf(r?.api?.roleMap),
    // UI section
    schemeDriven: r?.ui?.scheme?.driven ?? false,
    schemeChrome: r?.ui?.scheme?.chrome ?? "",
    schemeMechanism: r?.ui?.scheme?.mechanism ?? "",
    schemeTag: r?.ui?.scheme?.tag || "html",
    schemeAttribute: r?.ui?.scheme?.attribute ?? "",
    schemeScript: r?.ui?.scheme?.script ?? "",
    schemeNoAuto: r?.ui?.scheme?.noAuto ?? false,
    schemeLight: r?.ui?.scheme?.light ?? "",
    schemeDark: r?.ui?.scheme?.dark ?? "",
    schemeStorageOverride: r?.ui?.scheme?.storageOverride ?? false,
    schemeStorage: r?.ui?.scheme?.storage ?? "",
    schemeStorageLight: r?.ui?.scheme?.storageLight ?? "",
    schemeStorageDark: r?.ui?.scheme?.storageDark ?? "",
    schemeStorageAuto: r?.ui?.scheme?.storageAuto ?? "",
    rolesEnabled: r?.ui?.roles?.enabled ?? false,
    // ONE mode: an attribute on a tag, classes on a tag, or a meta tag.
    rolesMode: (r?.ui?.roles?.mechanism || "class") as
      "class" | "attribute" | "meta",
    rolesTag: r?.ui?.roles?.tag || "body",
    rolesAttribute:
      r?.ui?.roles?.attribute ||
      ((r?.ui?.roles?.mechanism ?? "class") === "meta"
        ? "meerkat-roles"
        : "data-roles"),
    userInfoEnabled: r?.ui?.userInfo?.enabled ?? false,
    userInfoMode: (r?.ui?.userInfo?.mechanism || "attribute") as
      "attribute" | "meta",
    userInfoTag: r?.ui?.userInfo?.tag || "body",
    btnEnabled: r?.ui?.userButton?.enabled ?? false,
    btnHeight: r?.ui?.userButton?.height ?? 24,
    btnPosition: r?.ui?.userButton?.position ?? "top-right",
    btnShape: r?.ui?.userButton?.shape || "round",
    btnName: r?.ui?.userButton?.name ?? "",
    btnPadX: r?.ui?.userButton?.padX ?? 12,
    btnPadY: r?.ui?.userButton?.padY ?? 12,
    btnInFrame: r?.ui?.userButton?.inFrame ?? false,
    localeMechanism: (r?.locales?.mechanism || "accept") as LocaleMechanism,
    localesSpeaks: r?.locales?.speaks ?? [],
    localesHeader: r?.locales?.header ?? "",
    localesParam: r?.locales?.param ?? "",
    localesOnChange: r?.locales?.onChange ?? "",
    injections: r?.ui?.injections ?? ([] as Injection[]),
    // The application writes its addresses from the root (routing/rootpaths.go).
    rootPaths: r?.ui?.rootPaths ?? false,
    // The app's menu label: when set, the route shows in the user's apps menu
    // (subject to access). Empty = the app is reachable but not listed.
    // The route's place in the telemetry (OBS-04). Two answers: whether this
    // route is reported on at all, and whether the journey starts in its pages
    // rather than at the gateway. Both live on the ROUTE, not in its ui block -
    // being traced is not a UI matter, only starting from the page is.
    telemetry: r?.telemetry ?? true,
    telemetryUi: r?.telemetryUi ?? false,
    // This route's own value of the audit attribute; '' follows the
    // installation's template.
    auditStream: r?.auditStream ?? "",
    identityMechanism: (r?.identity?.mechanism ?? "") as IdentityMechanism,
    identityTtl: r?.identity?.ttl || "PT2M",
    identityAudience: r?.identity?.audience ?? "",
    identityIssuer: r?.identity?.issuer ?? "",
    identityAlgorithm: r?.identity?.algorithm || "ES256",
    // OIDC: the client the application signs in as.
    identityClient: r?.identity?.client ?? "",
    // What every caller gets, whatever the mechanism.
    identityFixed: fixedRows(r?.identity?.fixed),
    // One row per forwardable fact. On a route that already forwards, a fact is
    // selected when it appears in attributes (with its stored mapping); on a
    // fresh route everything is selected by default (nothing hidden from the
    // upstream unless the admin opts a fact out).
    identityAttrs: Object.fromEntries(
      [...IDENTITY_FIELDS, ...custom].map((f) => {
        const stored = r?.identity?.attributes;
        const found = stored?.find((a) => a.field === f);
        const selected = stored ? !!found : true;
        // The mapping input starts on the attribute's own name (the default a
        // fact travels under); the admin overwrites it to rename. buildRoute
        // drops it again when it still equals the field name.
        return [f, { selected, as: found?.as || f, expr: found?.expr ?? "" }];
      }),
    ) as Record<string, { selected: boolean; as: string; expr: string }>,
  };
}

// The stored mapping (application name to catalogue role) per catalogue role:
// a role the application calls by two names shows both, comma separated.
function roleAsOf(map: Record<string, string> | undefined): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [app, role] of Object.entries(map ?? {}).sort(([a], [b]) => a.localeCompare(b))) {
    out[role] = out[role] ? `${out[role]}, ${app}` : app;
  }
  return out;
}

// And back: every name typed for a ticked role points at it.
function roleMapOf(roleAs: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [role, names] of Object.entries(roleAs)) {
    for (const app of splitRoleNames(names)) out[app] = role;
  }
  return out;
}

function splitRoleNames(names: string): string[] {
  return names.split(",").map((n) => n.trim()).filter(Boolean);
}

// What an application may call a role: the gateway's declaredRoleOK.
const APP_ROLE_OK = /^[A-Za-z0-9_.:/-]+$/;

// Route editor - a side-drawer inspector (not a modal). Sections down the left,
// one panel each. One signal form over the whole draft: scalars bind field by
// field, predicates/filters bind as FormValueControl sections. The schema
// mirrors the server's required predicate args so Save disables before the API
// would 422. Editable state is a linkedSignal off the `route` input so
// re-opening the drawer on another route reseeds it. Saving PUTs to the admin
// API (validates by compiling - its 422 is surfaced verbatim) then emits `saved`.
@Component({
  selector: "app-route-editor",
  imports: [
    FormField,
    FileButtonComponent,
    FilesFilterComponent,
    MatAutocompleteModule,
    MatButtonModule,
    MatCheckboxModule,
    MatDividerModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatListModule,
    MatTabsModule,
    NgTemplateOutlet,
    MatMenuModule,
    MatSelectModule,
    MatSlideToggleModule,
    MatTooltipModule,
    RouterLink,
    PredicatesComponent,
    InjectionsComponent,
    FiltersComponent,
    MaintenanceFilterComponent,
    RedirectFilterComponent,
    RespondFilterComponent,
    UrlInputComponent,
    FormFieldComponent,
    EeLockComponent,
    AccessEditorComponent,
    RateLimitsComponent,
    TplCodeComponent,
  ],
  // Opts this drawer into showing a required-and-empty field in the error
  // colour without waiting to be touched: creating a route is precisely the
  // moment "what is still missing" has to be readable at a glance.
  // Ctrl+S / Cmd+S anywhere in the editor is its Save button - the inline
  // template editor included, which has no button of its own. Same guard as
  // the button; the key is taken either way, or the browser's "Save page as"
  // opens over the console when there is nothing to save.
  host: { class: "mk-show-missing", "(keydown.control.s)": "saveKey($event)", "(keydown.meta.s)": "saveKey($event)" },
  templateUrl: "./route-editor.component.html",
  styleUrl: "./route-editor.component.scss",
})
export class RouteEditorComponent {
  readonly route = input<Route | null>(null);
  // What the route's rate limits did to the requests over them, as the
  // gateway counted it (the route's health).
  readonly limitStats = input<LimitHealth[] | null>(null);
  readonly catalog = input.required<CatalogEntry[]>();
  // The other routes, for what can only be answered by looking next door: the
  // role expression a sibling already sends.
  readonly siblings = input<Route[]>([]);
  // The URL owns the active section: it seeds this input, and local picks are
  // emitted back so the page can navigate (F5-proof deep links).
  readonly initialSection = input<string>("target");
  readonly sectionChange = output<string>();
  readonly saved = output<Route>();
  readonly closed = output<void>();

  private readonly api = inject(ApiService);
  private readonly dialog = inject(MatDialog);
  private readonly lazy = inject(Lazy);
  private readonly router = inject(Router);
  private readonly dialogs = inject(DialogsService);

  protected readonly filterEntries = () =>
    this.catalog().filter((e) => e.kind === "filter");
  protected readonly predicateEntries = () =>
    this.catalog().filter((e) => e.kind === "predicate");

  // Per-phase counters for the Modifiers nav entries.
  // What the Security entry shows beside its name: the level in short, plus
  // the count of what narrows it. Empty when nothing is posed - an unguarded
  // route says so by saying nothing, like every other section here.
  // The rule at a glance, in the LIST's own words - AUTH, ORG, DENY - rather
  // than the dot that stood here: a dot says "something is posed" and leaves
  // "signed in", "in an organisation" and "closed to everyone" looking
  // identical, one click away from a table that tells them apart. The two
  // lists stay in the tooltip, where a count belongs when there is no room to
  // draw its icon.
  protected securityMark(): { text: string; tip: string } | null {
    const a = this.draft().access ?? emptyAccess();
    const bits: string[] = [];
    // isEmpty is the same judgement the gateway makes, so the mark cannot
    // claim a rule the engine ignores.
    if (a.roles?.length)
      bits.push($localize`:@@N_roles:${a.roles.length}:COUNT: roles`);
    if (a.capabilities?.length)
      bits.push($localize`:@@N_capabilities:${a.capabilities.length}:COUNT: capabilities`);
    if (a.users?.length)
      bits.push($localize`:@@N_users:${a.users.length}:COUNT: users`);
    const endpoints = this.route()?.api?.security?.endpoints?.length ?? 0;
    if (endpoints)
      bits.push($localize`:@@N_endpoints:${endpoints}:COUNT: endpoints`);
    const level = levelShort(a);
    const delegated = level === "\u2014";
    if (delegated && !bits.length) return null;
    const label =
      ACCESS_LEVELS.find((l) => l.value === (a.level ?? ""))?.label ?? "";
    return {
      text: delegated ? "\u25cf" : level,
      tip: bits.length ? label + " - " + bits.join(" \u00b7 ") : label,
    };
  }

  // Sections whose whole panel is a palette drawer (see the template): they
  // take the padding off the panel and put it on their own content.
  protected readonly hasPalette = computed(() =>
    ["predicates", "gates", "modin", "modout"].includes(this.section()),
  );

  protected countPhase(phase: string): number {
    const phaseOf = (t: string) =>
      this.catalog().find((e) => e.type === t)?.phase ?? "request";
    return this.draft().filters.filter((s) => phaseOf(s.type) === phase).length;
  }

  // How this route answers. The mode is DERIVED, never stored: a terminal
  // filter in the list is the mode (its type), none is "proxy". So switching
  // mode is adding or dropping that one filter, the model does not gain a
  // field, and an exported configuration reads exactly as before.
  protected readonly terminalTypes = computed(
    () =>
      new Set(
        this.catalog()
          .filter((e) => e.phase === "terminal")
          .map((e) => e.type),
      ),
  );
  protected readonly terminalSpec = computed(
    () =>
      this.draft().filters.find((f) => this.terminalTypes().has(f.type)) ??
      null,
  );
  protected readonly mode = computed(
    () => this.terminalSpec()?.type ?? "proxy",
  );
  protected setMode(m: string): void {
    this.draft.update((d) => {
      const rest = d.filters.filter((f) => !this.terminalTypes().has(f.type));
      // The upstream is KEPT when leaving proxy: switching back must not cost
      // the address someone typed.
      if (m === "proxy") return { ...d, filters: rest };
      // respond opens on application/json, so it cannot carry pages either
      // until someone says otherwise.
      const ui = m === "proxy" || m === "maintenance" ? {} : { isUi: false };
      // The server's defaults, written down rather than left to a placeholder:
      // a field showing "application/json" in grey and holding nothing is a
      // field nobody can tell is empty. The template starts as a WORKING
      // example on several lines - for a syntax nobody guesses, something to
      // edit beats an empty box with instructions beside it.
      const args =
        m === "respond"
          ? {
              contentType: "application/json",
              status: 200,
              body: RESPOND_EXAMPLE,
            }
          : m === "files"
            ? { cors: true, maxAge: 3600 }
            : {};
      return { ...d, ...ui, filters: [...rest, { type: m, args }] };
    });
  }

  // Where a files route serves its files, for the links of its panel.
  protected readonly filesPrefix = computed(() => matchPrefix(this.draft().predicates));

  // A file is stored against a route that exists: the panel asks for a save
  // first when the route has never been saved, and gets its id back. The
  // parent is told, so the editor is handed the created route and every
  // upload after this one goes to it.
  protected readonly ensureSaved = (): Promise<string> =>
    new Promise((resolve, reject) =>
      this.save(
        (out) => {
          resolve(out.id);
          this.saved.emit(out);
        },
        (msg) => reject(new Error(msg)),
      ),
    );

  // What the custom code list calls to save the route as it stands - its code
  // dialog's Save, and an uploaded file landing with the block naming it.
  protected readonly persist = (): void => this.save();

  // Why a route cannot be saved yet, said where the upload is: saving is what
  // an upload starts with, and a refusal in the footer after a click on
  // "Upload" explained nothing.
  protected readonly saveBlocker = computed(() => {
    const g = this.gaps()[0];
    if (!g) return "";
    return g.section ? `${g.message} (${SECTION_LABEL[g.section]})` : g.message;
  });

  protected patchTerminal(spec: Spec): void {
    this.draft.update((d) => ({
      ...d,
      filters: d.filters.map((f) =>
        this.terminalTypes().has(f.type) ? spec : f,
      ),
    }));
  }

  // The active section: a NEW url value wins, the UI toggle kicks disabled
  // sections back to Target, local picks flow through onSectionPick.
  protected readonly section = linkedSignal<
    { ui: boolean; proxy: boolean; ini: string },
    Section
  >({
    source: () => ({
      ui: this.draft().isUi,
      proxy: this.mode() === "proxy",
      ini: this.initialSection(),
    }),
    computation: (src, previous) => {
      let s = (
        previous && previous.source.ini === src.ini ? previous.value : src.ini
      ) as Section;
      // User info was folded into Page: an old link lands where it went.
      if ((s as string) === "userinfo") s = "custom";
      if (!SECTIONS.includes(s)) s = "target";
      if (!src.ui && UI_SECTIONS.includes(s)) s = "target";
      // Same reason as the UI ones: switching to a mode that answers by itself
      // must not leave the reader editing a section the gateway will ignore.
      if (!src.proxy && PROXY_SECTIONS.includes(s)) s = "target";
      return s;
    },
  });

  // Said on the sections a terminal route silences, so the reason is where the
  // question is rather than in a log nobody reads.
  protected readonly proxies = computed(() => this.mode() === "proxy");
  // Audit names operations of an API, and a redirect has none: the block
  // stays on screen, greyed, with the reason.
  protected readonly noAuditTip = $localize`:@@No_audit_on_redirect:A redirect has no operations to audit.`;
  protected readonly notProxiedTip = $localize`:@@Not_proxied_tip:Only for a route that proxies to a service.`;

  protected onSectionPick(s: Section): void {
    this.section.set(s);
    this.sectionChange.emit(s);
  }

  protected readonly positions = USER_BUTTON_POSITIONS;

  // Editable copy, reseeded whenever the drawer is (re)opened on another route.
  // The STORED VALUE is the source, not the object: the list hands over a new
  // object at every reload, equal or not, and a reload already on its way
  // when the first key is typed would otherwise take the typing with it.
  protected readonly draft = linkedSignal<string, ReturnType<typeof draftOf>>({
    source: () => JSON.stringify(draftOf(this.route(), this.customFields())),
    computation: (now, previous) =>
      previous && previous.source === now
        ? previous.value
        : draftOf(this.route(), this.customFields()),
  });

  // Whether anything was touched. Compared against a draft rebuilt from the
  // stored route by the SAME function, so the two objects carry their keys in
  // the same order and a stringify is a fair test. This is what tells Save it
  // has work to do, and what stops a stray click on the backdrop from throwing
  // the work away.
  readonly dirty = computed(
    () =>
      JSON.stringify(this.draft()) !==
        JSON.stringify(draftOf(this.route(), this.customFields())),
  );

  // Audited operations (AUD-04), read live like the endpoint security: the
  // Endpoint audit screen edits them, this drawer only counts them.
  protected readonly auditCount = computed(() => this.route()?.api?.audit?.length ?? 0);

  // The APPLICATION's locale offer, shown read-only (managed in Application
  // General). Display names come from Intl: the console's locale for the
  // reader, the code's own locale for what the button menu shows (endonym).
  // What this installation's own fields are called, loaded once. The two
  // pickers below offer them beside the built-ins, because to a route they are
  // the same kind of thing.
  private readonly customRes = httpResource<{ fields: { name: string }[] }>(
    () => "/api/model/user-fields",
  );
  // The gateway's issuers, read only once a route sends a token: what a
  // route's own issuer is written over, shown in its empty field.
  private readonly signingRes = httpResource<SigningKeys>(() =>
    ["jwt", "signed-jwt", "oidc"].includes(this.draft().identityMechanism)
      ? "/api/identity/signing-keys"
      : undefined,
  );
  // The two issuers of an OIDC token whose route writes none: it carries the
  // issuer of the door it is asked at. Named only when the runtime could tell
  // the internal plane's address and it is not the public one: the help then
  // writes both, where one line of a field cannot hold two addresses.
  protected readonly issuerDoors = computed(() => {
    const k = this.signingRes.value();
    if (!k?.internalOrigin || k.internalOrigin === k.issuer) return undefined;
    return { internal: k.internalOrigin, public: k.issuer };
  });
  // The issuer a route's token carries when it writes none, shown in the
  // empty field: the internal plane's address (what a service inside the
  // cluster reads in the internal discovery), the public issuer when the
  // runtime cannot name it. Nothing for an OIDC token that has two.
  protected readonly defaultIssuer = computed(() => {
    const k = this.signingRes.value();
    if (this.draft().identityMechanism === "oidc" && this.issuerDoors()) return "";
    return k?.internalOrigin || k?.issuer || "";
  });
  // And the organisation's (MODEL-03), only where there are organisations to
  // tell apart. One namespace with the account's - the model refuses a name
  // on both lists - so they sit in the same pickers, marked.
  private readonly tenantRes = httpResource<{ fields: { name: string }[] }>(
    () => (this.me.multiTenant() ? "/api/model/tenant-fields" : undefined),
  );
  protected readonly tenantFields = computed(
    () => new Set((this.tenantRes.value()?.fields ?? []).map((f) => f.name)),
  );
  protected readonly customFields = computed(() => [
    ...(this.customRes.value()?.fields ?? []).map((f) => f.name),
    ...this.tenantFields(),
  ]);
  // The preferences Infra > Model switched off are not facts here: nothing
  // carries them, so they are neither offered nor sent.
  private readonly prefsRes = httpResource<AccountPreferences>(
    () => "/api/model/account-preferences",
  );
  private readonly prefsOff = computed(() => {
    const p = this.prefsRes.value();
    const off = new Set<string>();
    // Until the answer comes, what an installation that never chose has.
    if (p && !p.timezone) off.add("timezone");
    if (!p || !p.currency) off.add("currency");
    return off;
  });
  protected readonly identityFields = computed(() => [
    ...IDENTITY_FIELDS.filter((f) => !this.prefsOff().has(f)),
    ...this.customFields(),
  ]);
  // In single-organisation mode the tenant is implicit and never named, so
  // stamping it on a page says nothing: one value, always the same.
  // The two facts that only mean something when there is more than one
  // organisation. On a single-organisation instance they are SHOWN and frozen,
  // not hidden: hiding them left them ticked, so they kept travelling while
  // the screen said nothing about them.
  protected frozen(field: string): boolean {
    return (
      !this.me.multiTenant() && (field === "tenant" || field === "tenantid")
    );
  }
  // Why it is frozen, and where that is decided. Two different sentences: on a
  // licensed instance the mode is simply set to single, and blaming Enterprise
  // would be a lie; on a community one, the mode is what the licence covers.
  protected readonly frozenTip = computed(() =>
    this.me.enterprise()
      ? $localize`:@@Frozen_single_mode:Single-tenant mode: the value is the same on every request. See Application, General.`
      : $localize`:@@Frozen_single_mode_ce:One tenant only: the value is the same on every request. Several tenants need the Enterprise edition.`,
  );
  // WHAT IDENTITY DECLARED, minus the roles. The page used to carry its own
  // list of facts, ticked separately from the identity one - the same eight
  // names, chosen twice, in two screens. Identity says what this route knows
  // about the caller; this section only says where those land on a page.
  //
  // Roles are out on purpose: they go through their own block above (class,
  // attribute or meta, always the plain list), and never through the shaping
  // expression, which writes a header.
  protected readonly pageUserFields = computed(() => {
    const declared = this.draft().identityAttrs;
    return [...PAGE_USER_FIELDS, ...this.customFields()]
      .filter(
        (f) =>
          f !== "roles" &&
          declared[f]?.selected &&
          !this.frozen(f) &&
          !this.prefsOff().has(f),
      )
      .map((field) => {
        // The name Identity gives the fact, as the gateway reads it
        // (gateway.PageFields): one a page cannot carry as an attribute - a
        // claim named by a URL - falls back to the field's own.
        const as = declared[field].as.trim();
        return { field, name: as && /^[A-Za-z0-9_-]+$/.test(as) ? as : field };
      });
  });
  // The scheme the built-in pages impose, if any: offering a switch on the
  // application's pages while its own sign-in page has none would promise
  // something the gateway will not honour.
  protected readonly imposedScheme = signal<"" | "light" | "dark">("");
  // The portal in bar mode replaces the user button on EVERY application
  // page (router.go, portalOn): the bar mounts its own, with the scheme
  // switch always offered. The User button section then decides nothing,
  // and says so rather than letting somebody tune a button nobody sees.
  protected readonly portalBar = signal(false);
  // Roles, users and organisations feed the Security section's access editor.
  // All three are app-scoped, so a pure infra-admin may get empty lists
  // (tolerated: the rule can still be set to a level that names nothing).
  protected readonly roles = signal<Role[]>([]);
  protected readonly users = signal<User[]>([]);
  protected readonly tenants = signal<Tenant[]>([]);
  private readonly consoleNames = new Intl.DisplayNames([inject(LOCALE_ID)], {
    type: "language",
  });

  // The Host a NEW route sends upstream, chosen from the upstream itself: an
  // application reached directly (a service of the cluster, a container, a
  // private address) gets the caller's Host, so preserve-host is added to its
  // filters as the address is typed - where it shows, and can be removed. A
  // public name gets nothing: it has to be called by its own.
  //
  // New routes only. A stored route says what it sends by the filters it
  // carries, and this must not rewrite one somebody already set up.
  private hostAdded = false; // preserve-host is there because we put it
  private hostDeclined = false; // it was removed by hand: do not put it back

  constructor() {
    // The Namespace choice says where the route goes: read from its upstream
    // each time the editor opens on a route, once the own namespace is known.
    // External for a public site - plug.softwarity.dev lives in no namespace,
    // and showing the gateway's own above it would say it did.
    effect(() => {
      const upstream = this.route()?.upstream ?? "";
      const own = this.ownNamespace();
      if (!own) return;
      untracked(() => {
        if (this.namespaces().length < 2) return;
        const ns = namespaceOf(upstream, own, this.namespaces());
        // Only name.ns.svc is a service for certain. A bare or two-label name
        // stays on a namespace if that namespace lists it, and reads as
        // External otherwise: a route to softwarity.dev must not open on a
        // namespace called dev and refuse to save.
        const verify = ns !== EXTERNAL && !svcSpelled(upstream) ? upstream : "";
        if (ns === this.namespace() && this.loadedNamespace() === ns) {
          if (verify && !this.matchChoice(verify)) this.loadServices(EXTERNAL);
          return;
        }
        this.loadServices(ns === own ? "" : ns, verify);
      });
    });
    effect(() => {
      if (this.route() !== null) return;
      const d = this.draft();
      if (!d.upstream.trim()) {
        this.hostAdded = this.hostDeclined = false;
        return;
      }
      const internal = this.mode() === "proxy" && internalUpstream(d.upstream);
      const carries = d.filters.some((f) => f.type === "preserve-host" || f.type === "set-host");
      if (this.hostAdded && internal && !carries) {
        this.hostAdded = false;
        this.hostDeclined = true;
        return;
      }
      if (internal && !carries && !this.hostDeclined) {
        this.hostAdded = true;
        this.draft.update((x) => ({ ...x, filters: [...x.filters, { type: "preserve-host" }] }));
      } else if (!internal && this.hostAdded) {
        this.hostAdded = false;
        this.draft.update((x) => ({ ...x, filters: x.filters.filter((f) => f.type !== "preserve-host") }));
      }
    });
    // Whether the installation exports traces, for the OpenTelemetry section.
    // Silent on failure and OPTIMISTIC: a state that could not be read must
    // not grey out two switches somebody came to set, so the section draws as
    // it would with the export on.
    this.api.telemetrySetting().subscribe({
      next: (s) => {
        this.telemetryOn.set(s.enabled && s.traces);
        this.streamTemplates.set({
          auditKey: s.auditStreamKey || "audit",
          audit: s.auditStream || "{servicename}",
        });
      },
      error: () => {},
    });
    this.loadServices();
    // What the installation waits, for the "inherited" entries. Read once and
    // failing silently: a label is not worth an error box in front of a route.
    this.api.proxyLimits().subscribe({
      next: (l) => this.houseTimeouts.set(l.timeouts ?? {}),
      error: () => {},
    });
    this.api.settings().subscribe({
      next: (s) => {
        this.imposedScheme.set(s.pagesScheme ?? "");
        this.portalBar.set(s.portal?.mode === "portal");
      },
    });
    // What the built-in pages can be rendered in. Silent on failure: a route
    // still declares what it speaks by typing it, and a red box in front of a
    // list of checkboxes would be the wrong trade.
    this.api.locales().subscribe({
      next: (l) => this.builtInLocales.set(l.map((x) => x.code)),
      error: () => {},
    });
    this.api.listRoles().subscribe({
      next: (r) => this.roles.set(r),
      // Without the right to read the catalogue, the role mapping can only
      // create roles, and says so.
      error: () => this.rolesReadable.set(false),
    });
    this.api
      .listUsers()
      .subscribe({
        next: (u) => this.users.set(u),
        error: () => this.users.set([]),
      });
    this.api
      .listTenants()
      .subscribe({
        next: (t) => this.tenants.set(t),
        error: () => this.tenants.set([]),
      });
  }

  protected setAccess(a: AccessState): void {
    this.draft.update((d) => ({ ...d, access: a }));
  }

  protected setLimits(l: RateLimit[]): void {
    this.draft.update((d) => ({ ...d, limits: l }));
  }

  private readonly ttlLocale = inject(LOCALE_ID);
  // The token-TTL choices, plus the stored value if it is off the preset list.
  protected readonly ttlChoices = computed(() => {
    const cur = this.draft().identityTtl;
    return cur && !IDENTITY_TTL_CHOICES.includes(cur)
      ? [cur, ...IDENTITY_TTL_CHOICES]
      : IDENTITY_TTL_CHOICES;
  });
  protected humanTtl(iso: string): string {
    return humanDuration(iso, this.ttlLocale);
  }

  protected localeName(code: string): string {
    try {
      const n = this.consoleNames.of(code) ?? code;
      return n.charAt(0).toUpperCase() + n.slice(1);
    } catch {
      return code;
    }
  }

  protected localeNative(code: string): string {
    try {
      const n =
        new Intl.DisplayNames([code], { type: "language" }).of(code) ?? code;
      return n.charAt(0).toUpperCase() + n.slice(1);
    } catch {
      return code;
    }
  }

  private readonly me = inject(MeService);

  protected setMechanism(v: string): void {
    this.draft.update((d) => {
      // A first OIDC setup names two facts the way every library reads them.
      // A name already written is kept as it is.
      const attrs = { ...d.identityAttrs };
      if (v === "oidc" && d.identityMechanism !== "oidc") {
        for (const [field, name] of Object.entries(OIDC_DEFAULT_NAMES)) {
          const a = attrs[field];
          if (a && (!a.as.trim() || a.as === field)) attrs[field] = { ...a, as: name };
        }
      }
      return { ...d, identityMechanism: v as IdentityMechanism, identityAttrs: attrs };
    });
  }

  // OIDC: the application signs in through Meerkat.

  // The OIDC clients, to find the one of this route's upstream. Read only
  // where a client means something: a route that signs people in, or one
  // that forwards a token and has the client told when a session ends.
  private readonly oidcRes = httpResource<OIDCClient[]>(() =>
    ["oidc", "jwt", "signed-jwt"].includes(this.draft().identityMechanism)
      ? "/api/oidc/clients"
      : undefined,
  );
  protected readonly oidcClients = computed(() => this.oidcRes.value() ?? []);
  // A route does not choose its client: it is the application behind its
  // upstream, one client an upstream.
  protected readonly upstreamClient = computed(() => {
    const u = normalUpstream(this.draft().upstream);
    return u
      ? this.oidcClients().find((c) => normalUpstream(c.upstream) === u)
      : undefined;
  });
  // The provider is Enterprise: on the community image the block says so.
  protected readonly enterprise = computed(() => this.me.enterprise());

  // The same assistant as the OIDC / JWT drawer's, opened on this route's
  // upstream: the client declared there is this route's at once. connect
  // reads it from the document the application publishes.
  protected async newOidcClient(connect = false): Promise<void> {
    const { editOidcClient } = await import(
      "../signing-keys/oidc-client-dialog.component"
    );
    const saved = await editOidcClient(this.dialog, {
      clients: this.oidcClients(),
      upstream: this.draft().upstream,
      connect,
    });
    if (!saved) return;
    this.oidcRes.reload();
  }

  protected addFixed(): void {
    this.draft.update((d) => ({
      ...d,
      identityFixed: [...d.identityFixed, { name: "", value: "" }],
    }));
  }

  protected removeFixed(i: number): void {
    this.draft.update((d) => ({
      ...d,
      identityFixed: d.identityFixed.filter((_, j) => j !== i),
    }));
  }

  protected setFixed(i: number, change: Partial<FixedRow>): void {
    this.draft.update((d) => ({
      ...d,
      identityFixed: d.identityFixed.map((c, j) =>
        j === i ? { ...c, ...change } : c,
      ),
    }));
  }

  // The facts this route sends, each under the name it travels by.
  private sentFacts(): { field: string; name: string }[] {
    const d = this.draft();
    return this.identityFields()
      .filter((f) => d.identityAttrs[f]?.selected && !this.frozen(f))
      .map((f) => ({ field: f, name: d.identityAttrs[f].as.trim() || f }));
  }

  // What the tokens of an OIDC route say, read from Identity: nothing is
  // chosen here any more, this only shows it where the client is picked.
  protected readonly oidcRecap = computed(() => [
    ...this.sentFacts().map((f) => ({ name: f.name, sample: this.mappedExample(f.field), fixed: false })),
    ...this.draft()
      .identityFixed.filter((f) => f.name.trim())
      .map((f) => ({ name: f.name.trim(), sample: f.value, fixed: true })),
  ]);

  // What stands between the OIDC setup and Save. The rules mirror the
  // server's (gateway.Validate): it stays the authority, this only spares the
  // reader a refusal they could have seen coming.
  private oidcProblems(): string[] {
    const d = this.draft();
    if (d.identityMechanism !== "oidc") return [];
    // Asked once the list is read: before, nothing is known to be missing.
    if (this.oidcRes.hasValue() && !this.upstreamClient()) {
      return [$localize`:@@Gap_oidc_client_upstream:an OIDC client for this upstream`];
    }
    return [];
  }

  // What stands between the names Identity sends and Save, for the mechanism
  // chosen: a claim the tokens reserve, a name given twice, a fixed value
  // half written.
  private sentProblems(): string[] {
    const d = this.draft();
    const out: string[] = [];
    const headers = d.identityMechanism === "headers";
    const reserved: readonly string[] =
      d.identityMechanism === "oidc"
        ? OIDC_RESERVED_CLAIMS
        : d.identityMechanism === "jwt" || d.identityMechanism === "signed-jwt"
          ? JWT_RESERVED_CLAIMS
          : [];
    const key = (n: string) => (headers ? n.toLowerCase() : n);
    const seen = new Set<string>();
    for (const f of this.sentFacts()) {
      if (reserved.includes(f.name)) {
        out.push($localize`:@@Gap_claim_reserved:claim ${f.name}:claim: is reserved`);
      }
      seen.add(key(f.name));
    }
    for (const f of d.identityFixed) {
      const name = f.name.trim();
      if (!name) {
        out.push($localize`:@@Gap_fixed_name:a name for every fixed value`);
        continue;
      }
      if (/[\s"\\]/.test(name)) {
        out.push(
          $localize`:@@Gap_fixed_name_shape:fixed value ${name}:name:: no space, quote or backslash in a name`,
        );
      }
      if (reserved.includes(name)) {
        out.push($localize`:@@Gap_claim_reserved:claim ${name}:claim: is reserved`);
      }
      if (seen.has(key(name))) {
        out.push($localize`:@@Gap_name_twice:${name}:name: is sent twice`);
      }
      seen.add(key(name));
      if (!f.value.trim()) {
        out.push($localize`:@@Gap_fixed_value:fixed value ${name}:name: needs a value`);
      }
    }
    return out;
  }

  protected toggleAttr(field: string, selected: boolean): void {
    this.draft.update((d) => ({
      ...d,
      identityAttrs: {
        ...d.identityAttrs,
        [field]: { ...d.identityAttrs[field], selected },
      },
    }));
  }
  protected setAttrAs(field: string, as: string): void {
    this.draft.update((d) => ({
      ...d,
      identityAttrs: {
        ...d.identityAttrs,
        [field]: { ...d.identityAttrs[field], as },
      },
    }));
  }
  // A catalogue mirroring another system carries a common head on every role.
  // Dropping it saves it on every request - 320 roles is 1600 bytes of the
  // same five characters - and it is opt-in: a service testing for ROLE_ADMIN
  // has to keep receiving it.
  //
  // A route that maps the roles its spec declares (Endpoint security) sends,
  // by default, those of them the person holds, under the application's own
  // names: the gateway switches its default the same way.
  // From the draft: what Role mapping shows is what the token's default and
  // the previews read, before it is saved.
  protected readonly roleMap = computed(() => {
    const m = roleMapOf(this.draft().roleAs);
    return Object.keys(m).length ? m : undefined;
  });
  protected readonly rolesReadable = signal(true);
  // The roles the route's OpenAPI spec declares, offered first in the Role
  // mapping section. Read only when there is a spec and the section is open:
  // reading it fetches the spec from the upstream.
  private readonly operationsRes = httpResource<RouteOperations>(() => {
    const r = this.route();
    return r?.id && r.api?.spec && this.section() === "rolemap"
      ? `/api/routes/${encodeURIComponent(r.id)}/operations`
      : undefined;
  });
  protected readonly declaredRoles = computed(() =>
    this.operationsRes.hasValue() ? (this.operationsRes.value().declaredRoles ?? []) : [],
  );
  // The Role mapping list: the catalogue, plus a mapped role it no longer
  // holds (shown, so a save does not drop it silently), narrowed by the
  // filter. In the catalogue's order and nothing else: a row that jumped to
  // the top when ticked left the reader looking for what they just clicked.
  protected readonly roleFilter = signal("");
  // The catalogue's tags, to narrow the list to one application's roles: the
  // roles created for a route carry its name as a tag.
  protected readonly roleTagFilter = signal<string[]>([]);
  protected readonly roleTags = computed(() =>
    [...new Set(this.roles().flatMap((r) => r.tags ?? []))].sort((a, b) => a.localeCompare(b)),
  );
  protected readonly roleRows = computed(() => {
    const ticked = this.draft().roleAs;
    const names = new Set([...this.roles().map((r) => r.name), ...Object.keys(ticked)]);
    const f = this.roleFilter().trim().toLowerCase();
    const tags = this.roleTagFilter();
    const tagsOf = new Map(this.roles().map((r) => [r.name, r.tags ?? []]));
    return [...names]
      .filter((n) => !f || n.toLowerCase().includes(f) || (ticked[n] ?? "").toLowerCase().includes(f))
      .filter((n) => !tags.length || (tagsOf.get(n) ?? []).some((t) => tags.includes(t)))
      .sort((a, b) => a.localeCompare(b));
  });
  protected readonly knownRoles = computed(() => new Set(this.roles().map((r) => r.name)));
  // The spec's roles nobody is given yet: said above the list, offered in
  // every name field.
  protected readonly unmappedDeclared = computed(() => {
    const mapped = new Set(Object.keys(this.roleMap() ?? {}));
    return this.declaredRoles().filter((d) => !mapped.has(d));
  });
  protected toggleRole(role: string, on: boolean): void {
    this.draft.update((d) => {
      const roleAs = { ...d.roleAs };
      if (on) roleAs[role] = this.roleAsDraft.get(role) ?? role;
      else {
        this.roleAsDraft.set(role, roleAs[role]);
        delete roleAs[role];
      }
      return { ...d, roleAs };
    });
  }
  // What was typed for a role unticked since, given back if it is ticked
  // again: a misclick should not cost the name.
  private readonly roleAsDraft = new Map<string, string>();
  protected setRoleAs(role: string, as: string): void {
    this.draft.update((d) => ({ ...d, roleAs: { ...d.roleAs, [role]: as } }));
  }
  // The catalogue roles the mapping names, each once: what the "With any
  // mapped role" level of Security asks a caller to hold one of.
  // The counts are about the limits as saved: once the lines are edited they
  // no longer line up, and a number under the wrong line is worse than none.
  protected readonly limitStatsShown = computed(() =>
    JSON.stringify(this.draft().limits ?? []) === JSON.stringify(this.route()?.limits ?? []) ? this.limitStats() : null,
  );
  protected readonly mappedRoles = computed(() => [...new Set(Object.values(this.roleMap() ?? {}))].filter(Boolean).sort());
  protected readonly mapsDeclared = computed(() => Object.keys(this.roleMap() ?? {}).length > 0);
  protected readonly defaultRoleExpr = computed(() => defaultRoleExprFor(this.roleMap()));

  // The configured expression run on the real catalogue, tags included, for
  // the widest case: a person holding every role. Undefined while the
  // catalogue is loading or the expression is one the browser cannot read -
  // the server judges that one on save.
  protected readonly rolesExample = computed(() => {
    const roles = this.roles();
    if (!roles.length) return undefined;
    const expr = this.draft().identityAttrs["roles"].expr || this.defaultRoleExpr();
    try {
      const out = runRoleExpr(
        expr,
        roles.map((r) => r.name),
        new Map(roles.map((r) => [r.name, r.tags ?? []])),
        this.roleMap(),
      );
      const text = out.text.length > 300 ? out.text.slice(0, 300) + "..." : out.text;
      return { text, count: out.count, total: roles.length };
    } catch {
      return undefined;
    }
  });
  // The expression under the row is coloured like the editor colours it.
  protected readonly SYNTAX = ROLE_SYNTAX;

  // What the other routes send, for the dialog to offer as a starting point.
  private otherExprs(): { name: string; expr: string }[] {
    const mine = this.route()?.name;
    return this.siblings()
      .filter((r) => r.name !== mine)
      .map((r) => ({
        name: r.name,
        expr:
          r.identity?.attributes
            ?.find((a) => a.field === "roles")
            ?.expr?.trim() ?? "",
      }))
      .filter((o) => o.expr);
  }

  protected openRoleExpr(): void {
    void this.lazy
      .load(() => import("../role-expr-dialog.component"))
      .then((mod) => {
        if (!mod) return;
        const { RoleExprDialogComponent } = mod;
        this.dialog
          .open(RoleExprDialogComponent, {
            data: {
              expr: this.draft().identityAttrs["roles"].expr,
              roles: this.roles(),
              others: this.otherExprs(),
              roleMap: this.roleMap(),
            },
            width: "1120px",
            maxWidth: "92vw",
          })
          .afterClosed()
          .subscribe((expr?: string) => {
            if (expr === undefined) return;
            this.draft.update((d) => ({
              ...d,
              identityAttrs: {
                ...d.identityAttrs,
                roles: { ...d.identityAttrs["roles"], expr: expr.trim() },
              },
            }));
          });
      });
  }

  // A live example of the forwarded value, from the editor's OWN session. The
  // facts the console cannot see here (tenant, tenantid, timezone, roles) show
  // an illustrative placeholder - the mapping and the list format are what the
  // preview is really about.
  protected mappedExample(field: string, _asJson = false): string {
    if (field === "roles") {
      // Two stand-in roles run through the SHAPE, not through the filter: a
      // stand-in carries none of this estate's tags, so keeping the filter
      // emptied the preview the moment one was written - which is when the
      // format is worth showing.
      const shape = (
        this.draft().identityAttrs["roles"].expr || this.defaultRoleExpr()
      ).replace(/\|\s*\.(Keep|Drop)(\s+"[^"]*")*/g, "");
      // .Declared reads the route's mapping, so its stand-ins are two of the
      // catalogue roles that mapping targets: two invented names would map to
      // nothing and the preview would read as an empty list.
      const map = this.roleMap();
      const held =
        shape.includes(".Declared") && map
          ? [...new Set(Object.values(map))].slice(0, 2)
          : ["ROLE_ADMIN", "ROLE_OPS"];
      try {
        return runRoleExpr(shape, held, new Map(), map).text;
      } catch {
        return "";
      }
    }
    const u = this.me.user();
    switch (field) {
      case "username":
        return u?.username || "admin";
      case "userid":
        return u?.id || "usr_123";
      case "fullname":
        return u?.fullname || "Ada Lovelace";
      case "email":
        return u?.email || "admin@example.com";
      case "tenant":
        return "acme";
      case "tenantid":
        return "tnt_123";
      case "timezone":
        return u?.timezone || "Europe/Paris";
      case "currency":
        return u?.currency || "EUR";
      case "locale":
        return u?.locale || "fr";
    }
    // A CUSTOM field (Infra > Model): its value is whatever the account
    // carries, so the reader's own is the honest sample. Without this the two
    // rows that are not built in showed an empty example, which reads as "this
    // one sends nothing". An organisation's field has no reader's own: the
    // reader may be in none, or in several.
    return u?.fields?.[field] || "value";
  }
  // Everything that has to be true before the gateway will take this route.
  //
  // One schema, and the drawer reads it three ways: Save is disabled, the left
  // list marks the sections at fault, and the footer lists them. The rules
  // themselves mirror the server's - a required argument the catalogue names,
  // an upstream gateway.Validate would parse - so the console refuses what the
  // gateway refuses instead of discovering it in a 422.
  protected readonly f = form(this.draft, (p) => {
    required(p.name, {
      error: gapError("", $localize`:@@Gap_name:a name`),
    });
    validate(p.upstream, ({ value }) => {
      if (this.mode() !== "proxy") return [];
      const problem = upstreamProblem(value()) || this.outOfNamespace(value());
      return problem ? [gapError("target", problem)] : [];
    });
    validate(p.predicates, ({ value }) => {
      // On what will be SENT, not on the draft. A predicate row someone has
      // just added and not typed into yet is dropped on the way out
      // (cleanPredicates), so flagging it would accuse the form of a fault the
      // payload does not have - and it would do it the instant "add" is
      // clicked, before anyone could have filled anything.
      const specs = cleanPredicates(value());
      const errors: ValidationError[] = [];
      // A route with no predicate accepts every request - which is a real
      // thing to want, and is written "/**": the two match identically, down
      // to "/" and "//". Written down it shows in the routes table and reads
      // as a decision; left empty it is indistinguishable from an oversight,
      // and it silences every route below it.
      if (!specs.length) {
        errors.push(
          gapError(
            "predicates",
            $localize`:@@Gap_no_predicate:at least one (a path of /** to catch everything)`,
          ),
        );
      }
      if (
        specs.some(
          (s) =>
            MATCHER_TYPES.includes(s.type) &&
            !argStr(s, "name") &&
            argStr(s, "regexp"),
        )
      ) {
        errors.push(
          gapError(
            "predicates",
            $localize`:@@A_header_cookie_or_query_matcher_needs_a_name:a header, cookie or query matcher needs a name`,
          ),
        );
      }
      if (
        specs.some(
          (s) =>
            s.type === "weight" && !argStr(s, "group") !== !argStr(s, "weight"),
        )
      ) {
        errors.push(
          gapError(
            "predicates",
            $localize`:@@Weight_needs_both_a_group_and_a_weight:weight needs both a group and a weight`,
          ),
        );
      }
      return [...errors, ...this.brickGaps(specs, () => "predicates")];
    });
    // Gates, incoming, outgoing AND the terminal live in one list, so one rule
    // covers four sections: the phase says which one to send the reader to.
    // A filter is kept whatever it holds - cleanSpecs only empties it - so one
    // added and left blank IS what gets sent, and IS what the gateway will
    // refuse. Flagged from the moment it is posed, therefore.
    validate(p.filters, ({ value }) =>
      this.brickGaps(cleanSpecs(value()), (e) => sectionOfPhase(e?.phase)),
    );
    validate(p.roleAs, ({ value }) => {
      const seen = new Map<string, string>();
      for (const [role, names] of Object.entries(value())) {
        const list = splitRoleNames(names);
        if (!list.length) {
          return [gapError("rolemap", $localize`:@@Gap_role_as_empty:a name for the role ${role}:ROLE:`)];
        }
        for (const app of list) {
          if (!APP_ROLE_OK.test(app)) {
            return [gapError("rolemap", $localize`:@@Gap_role_as_pattern:${app}:NAME: is not a role name: letters, digits and _ - . : / only`)];
          }
          const other = seen.get(app);
          if (other) {
            return [gapError("rolemap", $localize`:@@Gap_role_as_twice:${app}:NAME: is given to ${other}:A: and ${role}:B:`)];
          }
          seen.set(app, role);
        }
      }
      return [];
    });
    validate(p.identityClient, () =>
      this.oidcProblems().map((m) => gapError("authforward", m)),
    );
    validate(p.identityFixed, () =>
      this.sentProblems().map((m) => gapError("identity", m)),
    );
  });

  // A brick missing a required argument, named the way the palette names it.
  private brickGaps(
    specs: Spec[],
    where: (entry: CatalogEntry | undefined) => Section,
  ): ValidationError[] {
    const out: ValidationError[] = [];
    for (const s of specs) {
      const entry = this.catalog().find((e) => e.type === s.type);
      const missing = missingArgs(s, entry);
      if (missing.length) {
        out.push(
          gapError(where(entry), `${humanize(s.type)}: ${missing.join(", ")}`),
        );
      }
    }
    return out;
  }

  // What is missing, in the order the schema declares it. Read by the footer
  // list and, grouped, by the marks in the section list.
  protected readonly gaps = computed<Gap[]>(() =>
    this.f()
      .errorSummary()
      .map((e) => ({
        section: (e.kind.startsWith("gap:") ? e.kind.slice(4) : "") as
          Section | "",
        message: e.message ?? "",
      })),
  );
  private readonly gapsBySection = computed(() => {
    const by = new Map<string, string[]>();
    for (const g of this.gaps()) {
      by.set(g.section, [...(by.get(g.section) ?? []), g.message]);
    }
    return by;
  });
  // A tooltip rather than a count: one mark says a section needs attention,
  // and hovering says what - which is the whole question.
  protected gapTip(s: Section): string {
    return (this.gapsBySection().get(s) ?? []).join("\n");
  }
  protected hasGap(s: Section): boolean {
    return this.gapsBySection().has(s);
  }
  protected sectionLabel(s: Section | ""): string {
    return s ? SECTION_LABEL[s] : "";
  }
  // The name is not a section: it lives in the header, above the list.
  private readonly nameInput =
    viewChild<ElementRef<HTMLInputElement>>("nameInput");
  protected gapWhere(g: Gap): string {
    return g.section ? SECTION_LABEL[g.section] : $localize`:@@Name:Name`;
  }
  protected goToGap(g: Gap): void {
    if (g.section) {
      this.onSectionPick(g.section);
      return;
    }
    this.nameInput()?.nativeElement.focus();
  }

  protected readonly error = signal("");
  protected readonly saving = signal(false);

  // Turning the override on fills the three values with the words most
  // applications use - ng-m3-theme's own are exactly these - so the common case
  // is a key away from working, and the rare one is edited rather than guessed.
  protected setStorageOverride(on: boolean): void {
    this.draft.update((d) => ({
      ...d,
      schemeStorageOverride: on,
      schemeStorageAuto: on ? d.schemeStorageAuto || "system" : d.schemeStorageAuto,
      schemeStorageDark: on ? d.schemeStorageDark || "dark" : d.schemeStorageDark,
      schemeStorageLight: on ? d.schemeStorageLight || "light" : d.schemeStorageLight,
    }));
  }

  // Whether the installation exports at all (OBS-04). Both switches on this
  // section are answers to a question nobody is asking while the export is off,
  // so they are DISABLED rather than hidden or silently flipped: what the route
  // holds stays exactly as it is, and the section says where to turn it on.
  protected readonly telemetryOn = signal(true);
  // The installation's audit stream attribute and template: the attribute is
  // the field's fixed prefix (a route sets the value, never the attribute),
  // the template resolved for this route is its placeholder - what it gets
  // when it says nothing.
  protected readonly streamTemplates = signal({
    auditKey: "audit",
    audit: "{servicename}",
  });
  protected readonly inheritedAudit = computed(() => this.resolveStream(this.streamTemplates().audit));
  // What this route's audited calls will carry, as typed or inherited: the
  // hint under the field, so the form of {servicename} is seen.
  protected readonly auditSent = computed(() => {
    const own = this.draft().auditStream.trim();
    const value = own ? this.resolveStream(own) : this.inheritedAudit();
    const key = this.streamTemplates().auditKey;
    return $localize`:@@Route_stream_sent:Sent as ${key}:key:=${value}:value:`;
  });
  // {servicename} is the service behind the route (its upstream's host), not
  // the route's display name: three routes onto one service share its stream.
  private resolveStream(template: string): string {
    const d = this.draft();
    return template.replaceAll("{servicename}", serviceOf(d.upstream, d.name.trim() || "meerkat"));
  }

  // Why the second switch is disabled, where the question is rather than in a
  // paragraph above it.
  protected readonly uiTraceTip = computed(() => {
    if (!this.telemetryOn())
      return $localize`:@@Route_tracing_ui_needs_export:OpenTelemetry is off for this installation.`;
    if (!this.draft().telemetry)
      return $localize`:@@Route_tracing_ui_needs_push:Include this route in OpenTelemetry first.`;
    if (!this.draft().isUi)
      return $localize`:@@Route_tracing_ui_needs_ui:Only for a UI route.`;
    return '';
  });

  // The way from a route's section to the screen that turns the export on.
  // Leaving the editor closes it, so unsaved work is asked about first - the
  // same question the drawer's own Close asks, because it is the same loss.
  protected async openTelemetrySettings() {
    if (this.dirty()) {
      const ok = await this.dialogs.confirm({
        title: $localize`:@@Leave_editor_title:Leave this route?`,
        message: $localize`:@@Leave_editor_message:This route has unsaved changes. Opening the OpenTelemetry settings loses them.`,
        confirmLabel: $localize`:@@Leave_and_lose:Leave and lose them`,
        danger: true,
      });
      if (!ok) return;
    }
    void this.router.navigate(['/infra/opentelemetry']);
  }

  protected setFlag(
    flag:
      | "enabled"
      | "schemeDriven"
      | "schemeNoAuto"
      | "schemeStorageOverride"
      | "rolesEnabled"
      | "userInfoEnabled"
      | "btnEnabled"
      | "btnInFrame"
      | "telemetry"
      | "telemetryUi"
      | "rootPaths",
    value: boolean,
  ): void {
    this.draft.update((d) => ({ ...d, [flag]: value }));
  }

  // A prefix is stripped: the application behind sees "/" where the caller
  // asked "/app/", and may write its addresses from that root.
  protected readonly strips = computed(() => this.draft().filters.some((f) => f.type === "strip-prefix"));
  // What the route's pages asked for outside its prefix (gateway/strays.go),
  // read for a saved UI route that strips one. Re-read when the route is
  // saved: a new revision starts clean.
  private readonly straysRes = httpResource<{ strays: RouteStray[] }>(() => {
    const r = this.route();
    return r?.id && r.isUi && r.filters?.some((f) => f.type === "strip-prefix")
      ? `/api/routes/${encodeURIComponent(r.id)}/strays?rev=${r.rev ?? 0}`
      : undefined;
  });
  protected readonly strays = computed(() => this.straysRes.value()?.strays ?? []);
  protected readonly strayCount = computed(() => this.strays().reduce((n, s) => n + s.count, 0));

  // The UI toggle: a route is always a service, UI options come on top. The
  // path locale mechanism is a UI privilege and drops with the toggle.
  // What UI does is rewrite an HTML document, and the gateway only rewrites one
  // when the answer SAYS it is HTML (filters.isHTML, on text/html). So the
  // question is never the mode alone: a redirect has no body at all, and a
  // respond has whatever content type it declares - JSON on almost every one.
  protected readonly uiPossible = computed(() => {
    if (this.mode() === "redirect") return false;
    if (this.mode() !== "respond") return true;
    const ct = String(this.terminalSpec()?.args?.["contentType"] ?? "");
    return ct.trim().toLowerCase().startsWith("text/html");
  });
  protected readonly uiTip = $localize`:@@UI_serves_pages_in_a_browser:This route serves pages to a browser`;
  protected readonly uiImpossibleTip = computed(() =>
    this.mode() === "redirect"
      ? $localize`:@@UI_not_for_a_redirect:A redirect has no page to inject into.`
      : $localize`:@@UI_needs_html:Page injections need an HTML answer: set the content type to text/html.`,
  );

  protected setIsUi(value: boolean): void {
    this.draft.update((d) => ({
      ...d,
      isUi: value,
      // The two that only mean something on a page go back to the floor when
      // the route stops being a UI.
      localeMechanism:
        value || !["path", "script"].includes(d.localeMechanism)
          ? d.localeMechanism
          : "accept",
    }));
  }

  // The mechanisms this route may pick: two of them only mean something on a
  // page, so a service route is not offered them.
  protected readonly mechanisms = computed(() =>
    LOCALE_MECHANISMS.filter((m) => !m.ui || this.draft().isUi),
  );

  protected mechanismLabel(): string {
    return (
      LOCALE_MECHANISMS.find((m) => m.value === this.draft().localeMechanism)
        ?.label ?? ""
    );
  }

  protected setLocalesMechanisms(value: LocaleMechanism): void {
    this.draft.update((d) => ({ ...d, localeMechanism: value }));
  }

  protected hasMech(m: string): boolean {
    return this.draft().localeMechanism === m;
  }

  // What this route SAYS IT SPEAKS. It used to uncheck languages from a
  // gateway-wide pool; there is no pool any more, and the gateway's own offer
  // is the union of what its routes declare here.
  // What rides along with a fact, under names of its own. Said in the field's
  // own hint rather than in a column at the end of the row: it is about what
  // THIS row sends, and a column of its own left every other row with an empty
  // one.
  protected readonly remoteUserWhy = $localize`:@@Remote_user_why:Also sent for services that read these headers. Any the caller sends are removed.`;

  protected readonly asLabel = $localize`:@@As:As`;

  // Identity's three tabs: what the person is, what their tenant is, what the
  // route says of everyone.
  protected readonly identityTab = signal<"user" | "tenant" | "route">("user");
  private isTenantFact(f: string): boolean {
    return f === "tenant" || f === "tenantid" || this.tenantFields().has(f);
  }
  protected readonly userFacts = computed(() =>
    this.identityFields().filter((f) => !this.isTenantFact(f)),
  );
  protected readonly tenantFacts = computed(() =>
    this.identityFields().filter((f) => this.isTenantFact(f)),
  );
  // What each tab sends: the facts ticked, the fixed values named.
  protected readonly identityCounts = computed(() => {
    const d = this.draft();
    const sent = (fields: string[]) =>
      fields.filter((f) => d.identityAttrs[f]?.selected && !this.frozen(f)).length;
    return {
      user: sent(this.userFacts()),
      tenant: sent(this.tenantFacts()),
      route: d.identityFixed.filter((f) => f.name.trim()).length,
    };
  });

  protected alsoSends(field: string): string {
    return field === "username" && this.draft().identityMechanism === "headers"
      ? "+ REMOTE_USER, X-Remote-User"
      : "";
  }

  protected readonly newLocale = signal("");
  protected readonly localeError = signal("");
  // What MEERKAT can render for its own built-in pages: the twenty it ships,
  // plus any an integrator added in Built-in pages > Locale. These are the
  // languages a sign-in page can be shown in, so they are the ones a route can
  // tick rather than type.
  protected readonly builtInLocales = signal<string[]>([]);

  // The list as this pane draws it: every language Meerkat knows, ticked when
  // this route speaks it, and after them whatever the route declares that
  // Meerkat does not know - which is allowed, and worth a word.
  protected readonly localeRows = computed(() => {
    const speaks = this.draft().localesSpeaks;
    const has = (c: string) => speaks.some((x) => x.toLowerCase() === c.toLowerCase());
    const known = this.builtInLocales();
    const is = (c: string) => known.some((k) => k.toLowerCase() === c.toLowerCase());
    const rows = known.map((code) => ({ code, on: has(code), known: true, via: "" }));
    // Declared here and not among them. A VARIANT of one that is - ja-JP where
    // Meerkat has ja - is not a problem: the built-in pages fall back to the
    // base, and saying so is more useful than warning about it. A tag with no
    // base to fall back on is the one that leaves them in English.
    const extra = speaks
      .filter((c) => !is(c))
      .map((code) => {
        const base = code.includes("-") ? code.split("-")[0] : "";
        const via = base && is(base) ? base : "";
        return { code, on: true, known: !!via, via };
      });
    return [...extra, ...rows];
  });

  protected readonly localeOptions = computed(() => {
    const q = this.newLocale().trim().toLowerCase();
    const taken = new Set(this.draft().localesSpeaks.map((c) => c.toLowerCase()));
    const base = COMMON_LOCALES.filter((c) => !taken.has(c.toLowerCase()));
    const matches = q
      ? base.filter(
          (c) =>
            c.toLowerCase().startsWith(q) ||
            this.localeName(c).toLowerCase().includes(q),
        )
      : base;
    // A tag the browser can name but the seed does not carry: offered first,
    // since somebody typing it knows what they want better than the seed does.
    const canon = canonicalTag(q);
    const extra =
      canon &&
      languageName(canon, "en") &&
      !taken.has(canon.toLowerCase()) &&
      !matches.some((c) => c.toLowerCase() === canon.toLowerCase())
        ? [canon]
        : [];
    return [...extra, ...matches].slice(0, 12);
  });

  protected speaksLocale(code: string): boolean {
    return this.draft().localesSpeaks.some(
      (c) => c.toLowerCase() === code.toLowerCase(),
    );
  }

  protected addLocale(code?: string): void {
    const raw = (code ?? this.newLocale()).trim();
    if (!raw) return;
    const canon = canonicalTag(raw);
    if (!canon || !languageName(canon, "en")) {
      this.localeError.set(
        $localize`:@@CODE_is_not_a_valid_ISO_code:"${raw}:CODE:" is not a valid ISO code`,
      );
      return;
    }
    if (this.speaksLocale(canon)) {
      this.localeError.set(
        $localize`:@@CODE_is_already_listed:"${canon}:CODE:" is already listed`,
      );
      return;
    }
    this.localeError.set("");
    this.newLocale.set("");
    this.draft.update((d) => ({ ...d, localesSpeaks: [...d.localesSpeaks, canon] }));
  }

  protected toggleLocale(code: string, on: boolean): void {
    if (on) {
      if (!this.speaksLocale(code)) {
        this.draft.update((d) => ({ ...d, localesSpeaks: [...d.localesSpeaks, code] }));
      }
      return;
    }
    this.removeLocale(code);
  }

  protected removeLocale(code: string): void {
    this.draft.update((d) => ({
      ...d,
      localesSpeaks: d.localesSpeaks.filter(
        (c) => c.toLowerCase() !== code.toLowerCase(),
      ),
    }));
  }

  // The mechanisms that WRITE on an element, and so have a tag and two values
  // to name. Asked as a list rather than as "is there a mechanism": the empty
  // one (the CSS color-scheme alone) writes nothing of the kind.
  protected schemeWritesOnTag(): boolean {
    return ["attribute", "add-attribute", "class"].includes(
      this.draft().schemeMechanism,
    );
  }

  // Switching the scheme mechanism DROPS the two values when they stop meaning
  // the same kind of thing. "set attribute" takes VALUES for one named
  // attribute - theme-dark="true" reads perfectly there; the other two take
  // NAMES, and carried across untouched those same two words become a class
  // called "true", which is what shipped to a live Grafana. Between the two
  // name mechanisms nothing moves: a class name and a bare attribute name are
  // the same word, and someone switching between them wants it kept.
  protected setSchemeMechanism(value: string): void {
    this.draft.update((d) => {
      const names = (m: string) => m === "class" || m === "add-attribute";
      const kept = names(d.schemeMechanism) === names(value);
      return {
        ...d,
        schemeMechanism: value as "" | "attribute" | "add-attribute" | "class" | "script",
        schemeLight: kept ? d.schemeLight : "",
        schemeDark: kept ? d.schemeDark : "",
      };
    });
  }

  // Switching the roles mode retargets a name still in its default form.
  protected setRolesMode(value: string): void {
    this.draft.update((d) => {
      const oldDef = d.rolesMode === "meta" ? "meerkat-roles" : "data-roles";
      const newDef = value === "meta" ? "meerkat-roles" : "data-roles";
      return {
        ...d,
        rolesMode: value as "class" | "attribute" | "meta",
        rolesAttribute:
          !d.rolesAttribute || d.rolesAttribute === oldDef
            ? newDef
            : d.rolesAttribute,
      };
    });
  }

  // How long this upstream may take (ROUTE-07). Offered rather than typed, for
  // the reason every other duration in this product is: a list is read at a
  // glance and cannot be spelled wrong. The empty entry is the installation's
  // default, which is what every route ran with when the bounds were global.
  // What the runtime says exists beside this gateway (SVC-02). One entry per
  // service, and its port a second choice beside it when it exposes several:
  // guessing which would be exactly the mistake this list exists to remove.
  private readonly discovered = signal<DiscoveredService[]>([]);
  // The Kubernetes namespace the offered services come from, and those this
  // gateway may read (SVC-02). No choice is shown when there is only its own:
  // the deployment narrowed the grant, and that is its decision to make.
  protected readonly namespace = signal('');
  protected readonly namespaces = signal<string[]>([]);
  // This gateway's own namespace, "" outside Kubernetes; and the namespace
  // whose services are in `discovered`, "" until a list has arrived.
  private readonly ownNamespace = signal('');
  private readonly loadedNamespace = signal('');
  protected readonly EXTERNAL = EXTERNAL;
  // The namespaces offered, with the one an existing route points into even
  // when it holds no Service any more: the select shows where the route goes,
  // and the field says that service is gone.
  protected readonly namespaceChoices = computed(() => {
    const list = this.namespaces();
    const cur = this.namespace();
    return cur && cur !== EXTERNAL && !list.includes(cur) ? [...list, cur].sort() : list;
  });
  // Whether the upstream must be one of the listed services: a namespace is
  // chosen, so the route points at a service of it, and the list is the
  // truth about what exists there. External is the free entry - a public
  // site, a machine, a StatefulSet's pod. Without the choice (no right beyond
  // the own namespace, or Docker) the field stays free, as it always was.
  protected readonly listOnly = computed(
    () => this.namespaces().length > 1 && this.namespace() !== EXTERNAL,
  );

  // What the runtime can route to. Silent on failure: an installation with
  // no runtime to ask still types an upstream by hand, and a red box in
  // front of a working field would be the wrong trade.
  protected loadServices(namespace = '', verify = ''): void {
    if (namespace === EXTERNAL) {
      this.namespace.set(EXTERNAL);
      this.discovered.set([]);
      this.loadedNamespace.set("");
      return;
    }
    this.api.services(namespace).subscribe({
      next: (d) => {
        this.discovered.set(d.services ?? []);
        this.reach.set(d.reach ?? []);
        this.namespaces.set(d.namespaces ?? []);
        this.namespace.set(d.namespace ?? '');
        this.loadedNamespace.set(d.namespace ?? '');
        if (!namespace) this.ownNamespace.set(d.namespace ?? '');
        if (verify && !this.matchChoice(verify)) this.loadServices(EXTERNAL);
      },
      error: () => {},
    });
  }

  // Why the upstream is not a service of the chosen namespace, "" when it is
  // or when nothing is checked. Only once that namespace's list has arrived:
  // a list still on its way is not an absent service.
  private outOfNamespace(raw: string): string {
    const ns = this.namespace();
    if (!this.listOnly() || this.loadedNamespace() !== ns) return "";
    // The upstream the route already has is never refused: a service that is
    // down, scaled to zero or not deployed yet must not stop anyone from
    // editing the rest of the route. It is said (missingUpstream), not
    // blocked.
    if (this.missingUpstream()) return "";
    return this.matchChoice(raw)
      ? ""
      : $localize`:@@Gap_upstream_not_in_namespace:the upstream is not a service of namespace ${ns}:NS:: pick one from the list, or choose External`;
  }

  // The offered service an upstream names, null when none. The host alone:
  // the port is a second choice, and a route on a port the list does not
  // carry still points at that service (the port field shows it).
  //
  // On Kubernetes, compared as qualified names, the one form every spelling
  // reduces to: a bare name in the own namespace, name.ns,
  // name.ns.svc.cluster.local - and the own list also carries the watched
  // namespaces' services, under their qualified name already. Elsewhere
  // (Swarm, Docker), a name is a name: the alias, the stack_service name or
  // the container, as typed.
  private serviceOf(raw: string): DiscoveredService | null {
    const own = this.ownNamespace();
    if (!own) {
      const host = hostAndPort(splitUrl(raw).host).name.toLowerCase();
      if (!host) return null;
      return (
        this.discovered().find((s) =>
          [s.name, ...(s.names ?? []), s.full ?? ""].some((n) => n.toLowerCase() === host),
        ) ?? null
      );
    }
    const ns = this.namespace();
    const ref = serviceRef(raw, own, this.namespaces());
    if (!ref) return null;
    const want = `${ref.service}.${ref.namespace}.svc`;
    const qualified = (n: string) => (n.includes(".") ? n : `${n}.${ns}.svc`);
    return (
      this.discovered().find((s) =>
        [s.name, ...(s.names ?? [])].some((n) => qualified(n) === want),
      ) ?? null
    );
  }
  // The offered choice (the stored host) an upstream names, null when none.
  private matchChoice(raw: string): string | null {
    const s = this.serviceOf(raw);
    return s ? storedName(s) : null;
  }

  // The upstream as the service picker edits it: a scheme, a service picked
  // from the list, its port when it has a choice of them, and a base path
  // typed beside it (GeoServer answers under /geoserver). The host is never
  // typed: a namespace chosen, the list is the truth about what exists there.
  // An upstream spelled long (name.ns.svc.cluster.local) keeps its spelling
  // until another service is picked: opening a route rewrites nothing.
  private readonly upstreamSplit = computed(() => splitUrl(this.draft().upstream));
  // The scheme chosen before any service is: kept until one is picked.
  private readonly wantedScheme = signal("http");
  protected readonly upstreamScheme = computed(
    () => this.upstreamSplit().proto || this.wantedScheme(),
  );
  protected readonly upstreamPath = computed(() => this.upstreamSplit().path);
  // The port the upstream dials: as written, or the scheme's own. 0 with no
  // host yet.
  protected readonly upstreamPort = computed(() => {
    const { name, port } = hostAndPort(this.upstreamSplit().host);
    if (!name) return 0;
    return Number(port) || (this.upstreamScheme() === "https" ? 443 : 80);
  });
  private readonly pickedEntry = computed(() => this.serviceOf(this.draft().upstream));
  // The route's saved upstream when the chosen namespace's list does not
  // carry it (the service is down, scaled to zero, renamed or not deployed
  // yet): its host, kept and shown with a warning, "" otherwise. Only once
  // that namespace's list has arrived, and only for the upstream the route
  // already had - a new pick always comes from the list.
  protected readonly missingUpstream = computed(() => {
    const raw = this.draft().upstream;
    if (!this.listOnly() || this.loadedNamespace() !== this.namespace()) return "";
    if (!raw || raw !== (this.route()?.upstream ?? "") || this.pickedEntry()) return "";
    return hostAndPort(this.upstreamSplit().host).name;
  });
  protected readonly pickedService = computed(() => {
    const s = this.pickedEntry();
    return s ? storedName(s) : this.missingUpstream();
  });
  // The pick as the list reads it: the short name, whatever the route stores.
  protected readonly pickedLabel = computed(() => {
    const s = this.pickedEntry();
    return s ? s.names?.[0] || s.name : this.missingUpstream();
  });
  // What is typed in the service field, null while nothing is: the field then
  // reads the pick. Cleared when the list closes, picked or not.
  protected readonly serviceQuery = signal<string | null>(null);
  // The list, narrowed by what is typed - on every name it shows: the short
  // one, the stored one, and the hint (the stack, the network).
  protected readonly serviceOffered = computed(() => {
    const typed = (this.serviceQuery() ?? "").trim().toLowerCase();
    const all = this.upstreamChoices();
    return typed
      ? all.filter((c) =>
          [c.value, c.label ?? "", c.detail ?? "", c.hint ?? ""].some((v) => v.toLowerCase().includes(typed)),
        )
      : all;
  });
  // What the field shows once a service is picked: its short name, as the
  // list reads it, not the stored one.
  protected readonly serviceLabel = (stored: string): string =>
    this.upstreamChoices().find((c) => c.value === stored)?.label ?? stored;
  // The picked service's ports, with the route's own when the list does not
  // carry it: a port nobody listed is shown, not lost. The field is always
  // there and filled; it only opens when this leaves a choice.
  protected readonly portChoices = computed(() => {
    const s = this.pickedEntry();
    if (!s) return [];
    const list = targets(s);
    const cur = this.upstreamPort();
    return cur && !list.includes(cur) ? [...list, cur].sort((a, b) => a - b) : list;
  });
  // A service the runtime knows no port of (no Service port, an image that
  // declares none): the port is typed.
  protected readonly portUnknown = computed(() => {
    const s = this.pickedEntry();
    return (!!s && !targets(s).length) || !!this.missingUpstream();
  });
  // An https upstream spelled with a service's bare name when the platform has
  // a qualified one: a CA constrained to cluster names (svc, cluster.local)
  // certifies reference-data.apps.svc, never reference-data. Said, with the
  // way out, and never rewritten behind anyone's back on save.
  protected readonly shortUpstream = computed(() => {
    if (this.mode() !== "proxy" || this.upstreamScheme() !== "https") return null;
    const host = hostAndPort(this.upstreamSplit().host).name.toLowerCase();
    if (!host || host.includes(".")) return null;
    const s = this.discovered().find((s) =>
      [s.name, ...(s.names ?? [])].some((n) => n.toLowerCase() === host),
    );
    const full = s?.full;
    return full && full.includes(".") && full !== host ? { host, full } : null;
  });
  protected useFullName(): void {
    const short = this.shortUpstream();
    if (!short) return;
    const { proto, host, path } = this.upstreamSplit();
    const { port } = hostAndPort(host);
    this.patch("upstream", `${proto}://${short.full}${port ? ":" + port : ""}${path}`);
  }
  // Another service keeps the port already chosen when it listens there too,
  // and takes its first one otherwise. One with no known port keeps whatever
  // was written: it is the field beside it that says.
  protected pickService(host: string): void {
    const s = this.discovered().find((s) => storedName(s) === host);
    const list = s ? targets(s) : [];
    const now = this.upstreamPort();
    const port = list.includes(now)
      ? now
      : (list[0] ?? Number(hostAndPort(this.upstreamSplit().host).port));
    this.patch("upstream", `${this.upstreamScheme()}://${host}${port ? ":" + port : ""}${this.upstreamPath()}`);
  }
  // Only the port moves: the host, the scheme and the base path stand. A port
  // that is none (empty, 0, beyond 65535) leaves the scheme's own.
  protected setUpstreamPort(raw: number | string): void {
    const { host, path } = this.upstreamSplit();
    const { name } = hostAndPort(host);
    if (!name) return;
    const n = Number(raw);
    const port = Number.isInteger(n) && n > 0 && n < 65536 ? `:${n}` : "";
    this.patch("upstream", `${this.upstreamScheme()}://${name}${port}${path}`);
  }
  protected setUpstreamScheme(proto: string): void {
    const { host, path } = this.upstreamSplit();
    if (host) this.patch("upstream", `${proto}://${host}${path}`);
    else this.wantedScheme.set(proto);
  }
  protected setUpstreamPath(raw: string): void {
    const { host } = this.upstreamSplit();
    if (!host) return;
    let path = raw.trim();
    if (path && !path.startsWith("/")) path = "/" + path;
    this.patch("upstream", `${this.upstreamScheme()}://${host}${path}`);
  }
  // Said under the field, because a list that only appears on focus needs to
  // announce itself once. Short and right-aligned, so it clears the floating
  // label of the row underneath. Empty when there is no runtime to ask: the
  // hint row is reserved either way, so the silence costs nothing.
  //
  // It says WHICH list when that matters. A gateway that could not find its
  // own networks is offering the cluster's inventory rather than what it can
  // reach - true of every developer instance running outside the cluster, and
  // exactly the moment somebody would trust a name that resolves nowhere.
  protected readonly upstreamHint = computed(() => {
    const missing = this.missingUpstream();
    if (missing)
      return $localize`:@@Upstream_missing:${missing}:HOST: is not running in namespace ${this.namespace()}:NS: right now: the route keeps it, and can be saved`;
    const n = this.upstreamChoices().length;
    if (!n) return "";
    if (!this.reach().length)
      return $localize`:@@Upstream_all:${n}:COUNT: in the cluster`;
    const out = this.discovered().filter((s) => s.reachable === false).length;
    return out
      ? $localize`:@@Upstream_some_out:${n}:COUNT: offered, ${out}:OUT: off your network`
      : $localize`:@@Upstream_known:${n}:COUNT: services offered`;
  });
  // One entry per service, its ports chosen beside it: a service on three
  // ports listed three times read as three services.
  //
  // Reachable first: an upstream this gateway shares no network with is still
  // shown - it may be one network away from working - but it does not sit
  // above the ones that answer today.
  protected readonly upstreamChoices = computed<UrlSuggestion[]>(() => [
    ...(this.missingUpstream()
      ? [{
          value: this.missingUpstream(),
          hint: $localize`:@@Upstream_not_found:not found in this namespace`,
          muted: true,
        }]
      : []),
    ...[...this.discovered()]
      .sort(
        (a, b) => Number(b.reachable !== false) - Number(a.reachable !== false),
      )
      .map((s) => {
        // The name that RESOLVES, not the identity: a stack service answers to
        // its short alias, and that is what an operator reads. The full name
        // is what a pick STORES, said on a second line when it differs.
        const host = s.names?.[0] || s.name;
        const stored = storedName(s);
        // No replica count: choosing where a route goes is a question of
        // name and port, and a "1/1" beside every entry is noise there.
        // Out of reach: the network is named, because that is the answer to
        // "why can I not use this one" - and the answer is never the stack.
        const out = s.reachable === false;
        const parts = [
          host === s.name || stored === s.name ? "" : s.name,
          out ? (s.networks ?? []).join(" ") : "",
        ];
        return {
          // The HOST only: the scheme is the field's own select, so picking a
          // service keeps the scheme already chosen instead of imposing one.
          value: stored,
          label: stored === host ? undefined : host,
          detail: stored === host ? undefined : stored,
          hint: parts.filter(Boolean).join("  "),
          muted: out,
        };
      }),
  ]);
  // The same entries for the free field, where a pick is written whole: the
  // host and the service's first port. The port select beside it changes it.
  protected readonly upstreamSuggestions = computed<UrlSuggestion[]>(() => {
    const first = new Map(this.discovered().map((s) => [storedName(s), targets(s)[0]]));
    return this.upstreamChoices().map((c) => {
      const port = first.get(c.value);
      return port ? { ...c, value: `${c.value}:${port}`, label: c.label ?? c.value } : c;
    });
  });

  private readonly reach = signal<string[]>([]);

  // What the installation waits, so the "inherited" entry names the real
  // number rather than a constant that may not be in force. A label that says
  // "Default (5 s)" on an installation running 30 is worse than no label.
  private readonly houseTimeouts = signal<{
    connect?: string;
    response?: string;
  }>({});
  protected readonly inheritedConnect = computed(() =>
    labelFor(this.houseTimeouts().connect, "5 s"),
  );
  protected readonly inheritedResponse = computed(() =>
    labelFor(this.houseTimeouts().response, "15 s"),
  );

  protected readonly connectOffered = computed(() =>
    withCurrent(this.connectChoices, this.timeout("connect")),
  );
  protected readonly responseOffered = computed(() =>
    withCurrent(this.responseChoices, this.timeout("response")),
  );
  private readonly connectChoices = [
    { key: "", label: "" },
    { key: "PT2S", label: "2 s" },
    { key: "PT5S", label: "5 s" },
    { key: "PT10S", label: "10 s" },
    { key: "PT30S", label: "30 s" },
  ];
  private readonly responseChoices = [
    { key: "", label: "" },
    { key: "PT5S", label: "5 s" },
    { key: "PT15S", label: "15 s" },
    { key: "PT30S", label: "30 s" },
    { key: "PT1M", label: "1 min" },
    { key: "PT5M", label: "5 min" },
    { key: "PT10M", label: "10 min" },
  ];

  // An empty first entry, as the cool-down has: a route that never chose one
  // carries no number, and a select with nothing in it reads as a field the
  // screen forgot to fill rather than as the default it is.
  protected readonly tripChoices = [
    { key: "", label: $localize`:@@Default_5_trip:Default (5)` },
    { key: "3", label: "3" },
    { key: "5", label: "5" },
    { key: "10", label: "10" },
    { key: "20", label: "20" },
  ];
  protected readonly coolChoices = [
    { key: "", label: $localize`:@@Default_15s_cool:Default (15 s)` },
    { key: "PT5S", label: "5 s" },
    { key: "PT15S", label: "15 s" },
    { key: "PT30S", label: "30 s" },
    { key: "PT1M", label: "1 min" },
    { key: "PT5M", label: "5 min" },
  ];

  protected timeout(which: "connect" | "response"): string {
    return this.draft().timeouts?.[which] ?? "";
  }

  // Both bounds live in one object, and an object with nothing in it is no
  // object at all: a route back on the defaults stores nothing rather than a
  // pair of empty strings.
  protected setTimeout(which: "connect" | "response", value: string): void {
    const next: { connect?: string; response?: string } = {
      ...(this.draft().timeouts ?? {}),
      [which]: value || undefined,
    };
    const empty = !next.connect && !next.response;
    this.draft.update((d) => ({ ...d, timeouts: empty ? undefined : next }));
  }

  protected patch(
    key:
      | "specPath"
      | "upstream"
      | "identityTtl"
      | "identityAudience"
      | "identityIssuer"
      | "identityAlgorithm"
      | "identityClient"
      | "btnPosition"
      | "btnShape"
      | "btnName"
      | "schemeMechanism"
      | "schemeTag"
      | "schemeAttribute"
      | "schemeScript"
      | "schemeLight"
      | "schemeDark"
      | "schemeChrome"
      | "schemeStorage"
      | "schemeStorageLight"
      | "schemeStorageDark"
      | "schemeStorageAuto"
      | "rolesTag"
      | "rolesAttribute"
      | "userInfoMode"
      | "userInfoTag"
      | "localesHeader"
      | "localesParam"
      | "breakerTrip"
      | "breakerCool"
      | "auditStream",
    value: string,
  ): void {
    this.draft.update((d) => ({ ...d, [key]: value }));
  }

  // Its own setter because the flag is a boolean and patch takes strings -
  // the shape the rest of this editor already uses for a checkbox.
  protected setBreaker(on: boolean): void {
    this.draft.update((d) => ({ ...d, breakerOn: on }));
  }

  protected setBtnHeight(value: string): void {
    this.draft.update((d) => ({
      ...d,
      btnHeight: Math.max(16, Math.min(96, parseInt(value, 10) || 24)),
    }));
  }

  // Per-corner gaps: X from the side edge, Y from the top/bottom one.
  protected setBtnPad(axis: "btnPadX" | "btnPadY", value: string): void {
    const n = parseInt(value, 10);
    this.draft.update((d) => ({
      ...d,
      [axis]: Math.max(0, Math.min(500, Number.isFinite(n) ? n : 12)),
    }));
  }

  // The preview mirrors the configured gaps, softened to its reduced scale.
  protected anchorStyle(): Record<string, string> {
    const d = this.draft();
    const [edge, align] = (d.btnPosition || "top-right").split("-");
    return {
      [edge]: Math.round(Math.min(d.btnPadY, 120) / 2 + 6) + "px",
      [align]: Math.round(Math.min(d.btnPadX, 120) / 2 + 6) + "px",
    };
  }

  // Preview sizing mirrors the component's own scale rules.
  protected btnFontPx(): number {
    return Math.max(11, Math.round(this.draft().btnHeight * 0.42));
  }

  protected btnRadiusPx(): string {
    return this.draft().btnShape === "square"
      ? Math.max(4, Math.round(this.draft().btnHeight * 0.18)) + "px"
      : "999px";
  }

  protected avatarRadiusPx(): string {
    return this.draft().btnShape === "square"
      ? Math.max(3, Math.round(this.draft().btnHeight * 0.14)) + "px"
      : "50%";
  }

  // The code editor (CodeMirror) is LAZY-imported: it never weighs on the
  // initial bundle, only on the first click that opens it.
  protected async editCode(kind: CodeKind): Promise<void> {
    const mod = await this.lazy.load(() => import("../code-dialog.component"));
    if (!mod) return;
    const { CodeDialogComponent } = mod;
    const language = "js";
    // The language script is handed the choice; it has to be told under what
    // name, or it is written by guesswork.
    const data =
      kind === "onSchemeChange"
        ? {
            code: this.codeOf(kind) || SCHEME_SCRIPT_SEED,
            language,
            // The signature IS the explanation: a body whose argument nobody
            // names is a body written by guesswork.
            title: $localize`:@@On_scheme_change:function (colorScheme: "light" | "dark" | "auto")`,
            hint: $localize`:@@Scheme_script_hint2:Called on every change and on page load, possibly before the page exists: handle missing elements. On "auto", follow the system.`,
          }
        : kind === "onLocaleChange"
        ? {
            // Empty opens on the example, so the variable is named by working
            // code rather than by a sentence about it.
            code: this.codeOf(kind) || LOCALE_SCRIPT_SEED,
            language,
            title: $localize`:@@On_language_change:On language change`,
            hint: $localize`:@@Locale_script_hint:Called with locale on every change and on page load. Apply it in place, no reload.`,
          }
        : { code: this.codeOf(kind), language };
    const result = await firstValueFrom(
      this.dialog
        .open<unknown, typeof data, string | undefined>(CodeDialogComponent, {
          data,
          maxWidth: "90vw",
          restoreFocus: true,
        })
        .afterClosed(),
    );
    if (result === undefined) return;
    this.draft.update((d) => ({ ...d, [CODE_FIELD[kind]]: result }));
    // The dialog's button says Save and MEANS it: the route is saved (and
    // applied) right away, no second Save in the drawer needed.
    this.save();
  }

  private codeOf(kind: CodeKind): string {
    return this.draft()[CODE_FIELD[kind]];
  }

  protected codeLines(kind: CodeKind): number {
    const code = this.codeOf(kind).trim();
    return code ? code.split("\n").length : 0;
  }

  // The id a NEW route is created under, drawn once. Drawn at each save, a
  // second save before the parent hands the created route back - a second
  // file uploaded, say - created a second route with the same name, and the
  // gateway refused the duplicate.
  private createdId?: string;

  protected saveKey(event: Event): void {
    event.preventDefault();
    if (!this.saving() && this.f().valid() && this.dirty()) this.save();
  }

  protected save(after?: (out: Route) => void, failed?: (msg: string) => void): void {
    this.error.set("");
    this.saving.set(true);
    const d = this.draft();
    const route: Route = {
      id: this.route()?.id ?? (this.createdId ??= crypto.randomUUID()),
      // What this screen was opened on. The server refuses the save if the
      // route has moved since - this editor carries over the blocks it does
      // not edit (the endpoint policies, the deposited spec), and carrying
      // over a copy loaded before somebody else wrote is how those disappear.
      rev: this.route()?.rev,
      name: d.name.trim(),
      order: this.route()?.order ?? 0,
      enabled: d.enabled,
      access: d.access,
      // Never stored ON when the answer could not carry a page: the checkbox
      // shows that, and what is saved has to agree with what is shown.
      isUi: d.isUi && this.uiPossible(),
      // Sent as it stands rather than only when false: a route that says yes
      // out loud reads the same in an export as one that says no.
      telemetry: d.telemetry,
      // Starting from the page is a UI privilege: a route that stops being one
      // must not keep a switch the gateway would ignore.
      telemetryUi: d.telemetryUi && d.telemetry && d.isUi && this.uiPossible(),
      auditStream: d.auditStream.trim() || undefined,
      upstream: d.upstream.trim(),
      // Two cleaners, because the two answer different questions: a predicate
      // with nothing in it is a row somebody started and left, a filter with
      // nothing in it is a brick that needs nothing.
      predicates: cleanPredicates(d.predicates),
      filters: trimTemplates(cleanSpecs(d.filters)),
      timeouts: d.timeouts,
      // Absent rather than empty: a route with no bound stores nothing, the
      // same reading as timeouts left on the defaults.
      limits: d.limits.length ? d.limits : undefined,
      breaker: d.breakerOn
        ? {
            enabled: true,
            trip: Number(d.breakerTrip) || undefined,
            cool: d.breakerCool || undefined,
          }
        : undefined,
    };
    // The endpoint policies are NOT edited here - they have their own screen -
    // so they are carried over rather than dropped: a screen that saves what it
    // only meant to display is how a rule disappears without anyone deciding.
    const security = this.route()?.api?.security;
    if (d.specSource === "upstream" && d.specPath.trim()) {
      route.api = { spec: { type: "upstream", path: d.specPath.trim() } };
    } else if (d.specSource === "file" && d.specFilename) {
      // A file is only declared once one has been deposited: declaring one
      // that is not there is the dangling reference this feature avoids.
      route.api = {
        spec: {
          type: "file",
          path: d.specPath.trim() || "openapi.json",
          filename: d.specFilename,
        },
      };
    }
    if (security) {
      route.api = { ...(route.api ?? {}), security };
    }
    // Carried over like the security - its own screen edits it. Dropping it
    // was a save that erased the audit.
    const audit = this.route()?.api?.audit;
    if (audit?.length) {
      route.api = { ...(route.api ?? {}), audit };
    }
    // The role mapping too: written on Endpoint security, carried over here.
    const roleMap = this.roleMap();
    if (roleMap) {
      route.api = { ...(route.api ?? {}), roleMap };
    } else if (route.api?.roleMap) {
      route.api = { ...route.api, roleMap: undefined };
    }
    if (d.isUi && this.uiPossible()) {
      const writesOnTag = ["attribute", "add-attribute", "class"].includes(
        d.schemeMechanism,
      );
      route.ui = {
        scheme: {
          // Driven or not is the one question (see SchemeConfig): the
          // mechanism and its settings are read only when driven, the
          // chrome only when not.
          driven: d.schemeDriven,
          chrome: d.schemeDriven ? "" : (d.schemeChrome as "" | "light" | "dark"),
          storageOverride: d.schemeStorageOverride,
          storage: d.schemeStorage.trim(),
          storageLight: d.schemeStorageLight.trim(),
          storageDark: d.schemeStorageDark.trim(),
          // Nothing to store for a state this application does not have.
          storageAuto: d.schemeNoAuto ? "" : d.schemeStorageAuto.trim(),
          mechanism: d.schemeMechanism as
            "" | "attribute" | "add-attribute" | "class" | "script",
          // Same rule as the attribute below: a tag left over from a mechanism
          // the route no longer uses is a value nothing reads and everything
          // exports.
          tag: writesOnTag ? d.schemeTag.trim() : "",
          // Only the mechanism that has an attribute of its own keeps one: a
          // name left over from a previous mode is a value nothing reads and
          // everything exports.
          attribute:
            d.schemeMechanism === "attribute" ? d.schemeAttribute.trim() : "",
          // Same rule for the body: kept only by the mechanism that runs it.
          // Trailing blanks go, the inside is the integrator's code and is not
          // ours to tidy.
          script: d.schemeMechanism === "script" ? d.schemeScript.trim() : "",
          // An application with no system mode: the agent resolves the
          // visitor's auto before applying it, and the switch offers two
          // positions. Meaningless where the route does not drive the page.
          noAuto: d.schemeDriven && d.schemeNoAuto,
          light: writesOnTag ? d.schemeLight.trim() : "",
          dark: writesOnTag ? d.schemeDark.trim() : "",
        },
        roles: {
          enabled: d.rolesEnabled,
          mechanism: d.rolesMode,
          tag: d.rolesTag.trim(),
          attribute: d.rolesAttribute.trim(),
        },
        userInfo: {
          enabled: d.userInfoEnabled,
          mechanism: d.userInfoMode,
          tag: d.userInfoTag.trim(),
        },
        userButton: {
          enabled: d.btnEnabled,
          height: d.btnHeight,
          position: d.btnPosition,
          shape: d.btnShape as "" | "round" | "square",
          name: d.btnName as "" | "before" | "after",
          padX: d.btnPadX,
          padY: d.btnPadY,
          inFrame: d.btnInFrame,
        },
        injections: d.injections.length ? d.injections : undefined,
        // Only where a prefix is stripped: elsewhere the gateway ignores it.
        rootPaths: d.rootPaths && this.strips() ? true : undefined,
      };
    }
    const identity = this.buildIdentity();
    if (identity) route.identity = identity;
    route.locales = {
      mechanism: d.localeMechanism,
      header: d.localesHeader.trim(),
      param: d.localesParam.trim(),
      speaks: d.localesSpeaks,
      // The hook only exists for pages, and only pages get it injected.
      onChange: d.isUi ? d.localesOnChange : "",
    };
    this.api.putRoute(route).subscribe({
      next: (out) => {
        this.saving.set(false);
        if (after) after(out);
        else this.saved.emit(out);
      },
      error: (err: unknown) => {
        this.saving.set(false);
        const msg = errorText(err, $localize`:@@Save_failed:Save failed`);
        this.error.set(msg);
        failed?.(msg);
      },
    });
  }

  // Whether the Identity section is as a new route shows it: every fact
  // ticked under its own name, the roles unshaped, no fixed value.
  private identityUntouched(): boolean {
    const d = this.draft();
    if (d.identityFixed.some((f) => f.name.trim() || f.value.trim())) return false;
    return this.identityFields().every((f) => {
      if (this.frozen(f)) return true;
      const a = d.identityAttrs[f];
      return !!a?.selected && (!a.as.trim() || a.as.trim() === f) && !a.expr.trim();
    });
  }

  // Identity forwarding as the wire shape: when a transport is picked or a
  // choice was made, only the selected facts, a mapping equal to the field name dropped (it is
  // the default), and roles carry their shaping expression. Shared by Save and
  // the preview dialog.
  private buildIdentity(): IdentityForward | null {
    const d = this.draft();
    // Without a transport nothing goes to the server, but what this section
    // declares is still the route's: a page stamping its user info reads it,
    // and a choice somebody made has to be there the day the route forwards
    // again. Dropped, a box unticked here came back ticked on the next
    // opening, and a route bound again to its OIDC client had lost its facts.
    // Only a section left as a new route shows it is not written: it says
    // nothing an absent one does not.
    if (!d.identityMechanism && !(d.isUi && d.userInfoEnabled) && this.identityUntouched()) return null;
    const attributes: IdentityAttr[] = this.identityFields()
      .filter((f) => d.identityAttrs[f]?.selected && !this.frozen(f))
      .map((f) => {
        const a: IdentityAttr = { field: f };
        const as = d.identityAttrs[f].as.trim();
        if (as && as !== f) a.as = as;
        if (f === "roles" && d.identityAttrs[f].expr.trim())
          a.expr = d.identityAttrs[f].expr.trim();
        return a;
      });
    const identity: IdentityForward = {
      mechanism: d.identityMechanism,
      attributes,
    };
    if (d.identityMechanism === "jwt" || d.identityMechanism === "signed-jwt") {
      if (d.identityTtl.trim()) identity.ttl = d.identityTtl.trim();
      if (d.identityAudience.trim()) identity.audience = d.identityAudience.trim();
    }
    if (d.identityMechanism === "signed-jwt" && d.identityAlgorithm) {
      identity.algorithm = d.identityAlgorithm;
    }
    // The tokens' iss, written over the gateway's own: jwt, signed-jwt, oidc.
    if (d.identityMechanism !== "headers" && d.identityIssuer.trim()) {
      identity.issuer = d.identityIssuer.trim();
    }
    const fixed = d.identityFixed
      .map((f) => ({ name: f.name.trim(), value: f.value.trim() }))
      .filter((f) => f.name || f.value);
    if (fixed.length) identity.fixed = fixed;
    // OIDC carries its client, and nothing of the token settings above: the
    // client holds the lifetime, the provider the keys.
    // No client is written: it is the one of the route's upstream.
    return identity;
  }

  // Show what the upstream would receive, from the DRAFT config (no save).
  // From the Page section, what the page carries: shown alone when nothing
  // goes to the server, beside the token or the headers when something does.
  protected async openIdentityPreview(page = false): Promise<void> {
    const identity = this.buildIdentity() ?? (page ? { mechanism: "", attributes: [] } : null);
    if (!identity) return;
    const { IdentityPreviewDialogComponent: Dialog } = await import("../identity-preview-dialog.component");
    const d = this.draft();
    this.dialog.open<IdentityPreviewDialogComponent, IdentityPreviewData>(
      Dialog,
      {
        width: "700px",
        restoreFocus: true,
        data: {
          routeName: d.name.trim(),
          // The oidc transport has no sample: from the page, only the page.
          identity: page && identity.mechanism === "oidc" ? { mechanism: "", attributes: identity.attributes } : identity,
          page: page || (d.isUi && (d.userInfoEnabled || d.rolesEnabled)) ? { roleMap: this.roleMap() } : undefined,
        },
      },
    );
  }

  // Switching source clears what belonged to the other one: an upstream url
  // left behind under "deposited" would be read by nobody and understood by
  // everybody as still in force.
  protected setSpecSource(value: "" | "upstream" | "file"): void {
    this.draft.update((d) => ({
      ...d,
      specSource: value,
      specPath: "",
      specFilename: value === "file" ? d.specFilename : "",
    }));
    if (value !== "file") {
      this.specShadow.set(false);
    }
  }

  // Deposit: the route has to exist first (the file is stored against it), so
  // this saves it the same way the endpoint-security button does.
  protected depositSpec(file: File | undefined): void {
    if (!file) return;
    this.error.set("");
    this.save((out) => {
      this.saving.set(true);
      this.api
        .depositRouteSpec(out.id, file, this.draft().specPath.trim())
        .subscribe({
          next: (deposit) => {
            this.saving.set(false);
            this.specShadow.set(!!deposit.shadows);
            this.draft.update((d) => ({
              ...d,
              specSource: "file",
              specPath: deposit.path,
              specFilename: deposit.filename,
            }));
            this.saved.emit({
              ...out,
              api: {
                ...(out.api ?? {}),
                spec: {
                  type: "file",
                  path: deposit.path,
                  filename: deposit.filename,
                },
              },
            });
          },
          error: (err: HttpErrorResponse) => {
            this.saving.set(false);
            this.error.set(
              errorText(
                err,
                $localize`:@@Spec_unreadable:The file could not be read as an OpenAPI specification`,
              ),
            );
          },
        });
    });
  }

  // Removing drops the file AND the declaration: the server refuses to leave
  // one without the other, and so does this screen.
  protected removeSpec(): void {
    const id = this.route()?.id;
    if (!id) return;
    this.saving.set(true);
    this.api.deleteRouteSpec(id).subscribe({
      next: () => {
        this.saving.set(false);
        this.specShadow.set(false);
        this.draft.update((d) => ({
          ...d,
          specSource: "",
          specPath: "",
          specFilename: "",
        }));
        const current = this.route();
        if (current) {
          this.saved.emit({
            ...current,
            api: { ...(current.api ?? {}), spec: undefined },
          });
        }
      },
      error: (err: HttpErrorResponse) => {
        this.saving.set(false);
        this.error.set(errorText(err, $localize`:@@Spec_remove_failed:The file could not be removed`));
      },
    });
  }

  // Whether the upstream already answers where the deposited file now does.
  // Set by the deposit itself: that is the moment it can be checked, and the
  // moment it matters.
  protected readonly specShadow = signal(false);

  // Where the deposited file answers. The server is the authority
  // (routing.MatchPrefix); this mirrors it so nobody has to deposit a file to
  // find out where it landed.
  protected specUrl(): string {
    const d = this.draft();
    return (
      matchPrefix(d.predicates) + "/" + (d.specPath.trim() || "openapi.json")
    );
  }

  // Save the route, then jump to one of its endpoint screens (which need the
  // route persisted, with its spec, to fetch the operations).
  protected goEndpoints(page: "endpoint-security" | "endpoint-audit"): void {
    this.save(
      (out) =>
        void this.router.navigate(["/infra/" + page], {
          queryParams: { route: out.id },
        }),
    );
  }
}

// The name a route stores for a service: the full one when the platform has
// it (name.ns.svc, stack_service), the name that resolves otherwise.
function storedName(s: DiscoveredService): string {
  return s.full || s.names?.[0] || s.name;
}

// The ports a service listens on inside, each once, in the runtime's order.
function targets(s: DiscoveredService): number[] {
  return [...new Set((s.ports ?? []).map((p) => p.target).filter((t) => t > 0))];
}

// An upstream cut where the picker edits it: scheme, host part (name and
// port), and everything after.
function splitUrl(raw: string): { proto: string; host: string; path: string } {
  const m = /^([a-zA-Z][a-zA-Z0-9+.-]*):\/\/([^/?#]*)(.*)$/.exec(raw ?? "");
  return m
    ? { proto: m[1].toLowerCase(), host: m[2], path: m[3] }
    : { proto: "", host: "", path: "" };
}

// A host part read as a name and a port ("" when none written). An address
// in brackets or with credentials is no service name, and reads as one name.
function hostAndPort(host: string): { name: string; port: string } {
  const m = /^([^:@[\]]*)(?::(\d*))?$/.exec(host);
  return m ? { name: m[1], port: m[2] ?? "" } : { name: host, port: "" };
}

// The inherited entry's wording. It names what the INSTALLATION is running, so
// somebody choosing "inherit" knows what they are inheriting - a label reading
// "Default (5 s)" on an installation set to 30 is worse than no label at all.
function labelFor(iso: string | undefined, builtIn: string): string {
  if (!iso)
    return $localize`:@@Inherited_builtin:Inherited (${builtIn}:VALUE:)`;
  return $localize`:@@Inherited_house:Inherited (${humanIso(iso)}:VALUE:)`;
}
