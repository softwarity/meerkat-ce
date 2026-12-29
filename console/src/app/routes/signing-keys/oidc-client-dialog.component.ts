import { HttpErrorResponse } from '@angular/common/http';
import { NgTemplateOutlet } from '@angular/common';
import { Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormField, disabled, form, readonly, validate } from '@angular/forms/signals';
import { MatAutocompleteModule, MatAutocompleteTrigger } from '@angular/material/autocomplete';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MAT_DIALOG_DATA, MatDialog, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatTooltipModule } from '@angular/material/tooltip';
import { catchError, firstValueFrom, of } from 'rxjs';
import { ApiService, OIDCClient, OIDCClientCreate, OIDCDocument, OIDCSecretSource, Route } from '../../api.service';
import { FormFieldComponent } from '../../shared/form-field.component';
import { DurationChoice, humanIso, withCurrent } from '../../shared/iso-duration';
import { errorText } from '../../shared/http-error';
import { normalUpstream } from '../../shared/upstream';

// Creating or editing an OIDC client: an application that signs its users in
// through Meerkat. Opened from the OIDC / JWT drawer and from a route's Auth
// forward section ("New client"), always through `editOidcClient` below.
//
// It saves itself and closes with what the server answered, so a refusal is
// said where it can be fixed.
//
// The secret is one choice of three, and one field under it whatever the
// choice, so the dialog keeps its shape:
//   - none: code in a browser or on a phone, which proves itself with PKCE;
//     the field is off;
//   - drawn by Meerkat: drawn here, in the field, to copy before saving; the
//     server keeps its hash like any other, so there is no second dialog to
//     show it once;
//   - given by the application (its chart generates it, its vendor fixed it):
//     pasted in the field - or, when the application's deployment writes it
//     in a Kubernetes Secret, that Secret's key chosen in the same field (an
//     editable select offering the keys the applications behind the routes
//     read): typed, it is the secret; chosen, it is where the secret is read
//     at each sign-in.
//
// No return address is asked: an application is served behind its routes,
// and the provider sends a code back under the routes of the client,
// nowhere else.
//
// A client is the application behind an upstream, one client an upstream,
// and it is not named by hand: it is called by the host of its upstream, or
// what its document says. One dialog, which keeps its size:
//   - a NEW client is one form - the upstream first, then the secret, where
//     it is told of sign-outs, the audience and the lifetime - then the
//     routes of that upstream, to choose which sign their users in through
//     it at once. The others keep what they forward;
//   - to CONNECT a client there is a step before: the upstream and the path
//     of the document the application publishes about itself, read on Next
//     and then shown as it says instead of asked;
//   - an existing client is edited on the form alone.
export interface OidcClientDialogData {
  // The client to edit; absent for a new one.
  client?: OIDCClient;
  // The clients there are: their ids are taken, and so are their upstreams.
  clients?: OIDCClient[];
  // Open on a new secret drawn by Meerkat: the list's Regenerate.
  redraw?: boolean;
  // A new client read from the document its application publishes.
  connect?: boolean;
  // The upstream to start from: the route the dialog was opened on.
  upstream?: string;
}

// The steps of a declaration.
type Step = 'upstream' | 'details' | 'routes';

// What a route forwards now, in the words of the route's own editor.
function forwards(r: Route): string {
  switch (r.identity?.mechanism ?? '') {
    case 'oidc':
      return $localize`:@@Forwards_oidc:OIDC`;
    case 'signed-jwt':
      return $localize`:@@Forwards_signed_jwt:Signed JWT`;
    case 'jwt':
      return $localize`:@@Forwards_jwt:JWT`;
    case 'headers':
      return $localize`:@@Forwards_headers:Headers`;
    default:
      return $localize`:@@Forwards_nothing:Nothing yet`;
  }
}

// The rules mirror the server's (store/oidc.go): an id is a client_id, typed
// into the application's configuration, so it is kept to one plain shape.
const CLIENT_ID = /^[a-z0-9][a-z0-9._-]{0,62}$/;

// The lifetimes offered, inside the server's bounds (PT1M to PT24H). Short:
// a refresh token renews them without the person noticing.
const TTL_CHOICES = ['PT1M', 'PT5M', 'PT10M', 'PT15M', 'PT30M', 'PT1H', 'PT2H', 'PT8H', 'PT24H'];
const DEFAULT_TTL = 'PT5M';

// The server's bounds on a secret it is given (store/oidc.go): its sha256
// travels in an exported configuration, so not a short one.
const GIVEN_SECRET_MIN = 16;
const GIVEN_SECRET_MAX = 256;

// What starts a secret Meerkat draws (store.OIDCSecretPrefix), so one found
// in a log or a repository says what it is.
const DRAWN_PREFIX = 'mko_';

// Where a client's secret comes from.
type SecretMode = 'none' | 'meerkat' | 'application';

// What an existing client's secret is, read from what the list shows of it: a
// drawn secret starts with mko_, the application's shows four characters.
function secretModeOf(c?: OIDCClient): SecretMode {
  if (!c) return 'meerkat';
  if (!c.confidential) return 'none';
  if (c.secretRef) return 'application';
  return !c.secretPrefix || c.secretPrefix.startsWith(DRAWN_PREFIX) ? 'meerkat' : 'application';
}

// A secret as the server draws one: 32 random bytes, base64url, behind mko_.
function drawSecret(): string {
  const raw = crypto.getRandomValues(new Uint8Array(32));
  const b64 = btoa(String.fromCharCode(...raw));
  return DRAWN_PREFIX + b64.replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

@Component({
  selector: 'app-oidc-client-dialog',
  imports: [
    NgTemplateOutlet,
    FormField,
    FormFieldComponent,
    MatAutocompleteModule,
    MatButtonModule,
    MatButtonToggleModule,
    MatCheckboxModule,
    MatDialogModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatSelectModule,
    MatTooltipModule,
  ],
  styles: [
    `
      .note {
        margin: 0 0 8px;
        min-height: 2lh;
        color: var(--mat-sys-on-surface-variant);
        font-size: 0.85rem;
      }
      app-form-field,
      mat-form-field {
        display: block;
        width: 100%;
      }
      .option-routes {
        display: block;
        color: var(--mat-sys-on-surface-variant);
      }
      /* One size for the three steps: the dialog does not jump. */
      mat-dialog-content.steps {
        box-sizing: border-box;
        height: min(590px, 65vh);
      }
      .doc {
        display: grid;
        grid-template-columns: max-content 1fr;
        gap: 4px 16px;
        margin: 0 0 12px;
        font-size: 0.9rem;
      }
      .doc dt {
        color: var(--mat-sys-on-surface-variant);
      }
      .doc dd {
        margin: 0;
        overflow-wrap: anywhere;
      }
      .route-pick {
        display: flex;
        align-items: center;
        gap: 8px;
        margin: 0;
      }
      .route-pick small {
        color: var(--mat-sys-on-surface-variant);
      }
      .problem {
        display: flex;
        align-items: flex-start;
        gap: 6px;
        color: var(--mat-sys-error);
        font-size: 0.85rem;
      }
      /* The icon keeps its width beside a sentence that wraps. */
      .problem mat-icon {
        flex: none;
      }
      .problem span {
        min-width: 0;
        overflow-wrap: anywhere;
      }
    `,
  ],
  template: `
    <h2 mat-dialog-title>
      @if (editing()) {
        <ng-container i18n="@@Edit_OIDC_client_ID">Edit OIDC client {{ draft().id }}</ng-container>
      } @else if (connect) {
        <ng-container i18n="@@Connect_OIDC_client">Connect OIDC client</ng-container>
      } @else {
        <ng-container i18n="@@New_OIDC_client">New OIDC client</ng-container>
      }
    </h2>
    <mat-dialog-content class="steps">
     @switch (step()) {
     @case ('upstream') {
      <p class="note" i18n="@@Oidc_upstream_note">
        The application this client is: where its routes forward to. An application has one client.
      </p>
      <ng-container *ngTemplateOutlet="upstreamField" />
      @if (connect) {
        <p>
          <app-form-field
            i18n-label="@@Client_document_path"
            label="Client document path"
            i18n-hint="@@Client_document_path_hint"
            hint="Where the application publishes its client document, on this upstream."
            [error]="docPathMessage()"
          >
            <input matInput [formField]="f.docPath" spellcheck="false" autocapitalize="off" placeholder="/oauth-client.json" />
          </app-form-field>
        </p>
      }
     }
     @case ('routes') {
      @if (editing()) {
        <p class="note" i18n="@@Oidc_routes_note_edit">
          The routes of this application. Those ticked sign their users in through this client. A route unticked stops: it forwards nothing, and keeps the facts it declares.
        </p>
      } @else {
        <p class="note" i18n="@@Oidc_routes_note">
          The routes of this application. Those ticked sign their users in through this client; the others keep what they forward.
        </p>
      }
      @for (r of upstreamRoutes(); track r.id) {
        <p class="route-pick">
          <mat-checkbox [checked]="picked().includes(r.id)" (change)="pick(r.id, $event.checked)">{{ r.name }}</mat-checkbox>
          <small>{{ forwards(r) }}</small>
        </p>
      } @empty {
        <p class="note" i18n="@@Oidc_no_route_on_upstream">
          No route forwards to this upstream yet. A route created on it will belong to this client.
        </p>
      }
     }
     @case ('details') {
      @if (!doc()) {
        <!-- Typed with the rest, for a client declared by hand or edited:
             only a client being connected chooses it a step earlier, since
             its document is read there. -->
        <ng-container *ngTemplateOutlet="upstreamField" />
      }
      @if (doc(); as d) {
        <!-- Read from the document: shown as it says, not typed. -->
        <dl class="doc">
          <dt i18n="@@Client_id">Client id</dt>
          <dd>{{ d.clientId }}</dd>
          @if (d.clientName) {
            <dt i18n="@@Name">Name</dt>
            <dd>{{ d.clientName }}</dd>
          }
          <dt i18n="@@Client_secret">Client secret</dt>
          <dd>
            @if (d.tokenEndpointAuthMethod === 'none') {
              <ng-container i18n="@@No_secret_PKCE">no secret, PKCE</ng-container>
            } @else {
              {{ d.tokenEndpointAuthMethod }}
            }
          </dd>
          <dt i18n="@@Told_of_sign_outs_at">Told of sign-outs at</dt>
          <dd>
            @if (d.backchannelLogoutUri) {
              {{ d.backchannelLogoutUri }}
            } @else {
              <ng-container i18n="@@Nowhere">nowhere</ng-container>
            }
          </dd>
          @if (d.redirectUris?.length) {
            <dt i18n="@@Redirect_addresses">Redirect addresses</dt>
            <dd>
              @for (u of d.redirectUris; track u) {
                <div>{{ u }}</div>
              }
              <small i18n="@@Redirect_addresses_shown_only">Shown only: a sign-in returns under the routes of this application.</small>
            </dd>
          }
        </dl>
      } @else if (asksId()) {
      <!-- Not asked as a rule: a client is called after its upstream. Only
           an upstream that names nothing (an address, a reference) leaves
           the id to type. -->
      <p>
        <app-form-field
          i18n-label="@@Client_id"
          label="Client id"
          i18n-hint="@@Client_id_hint"
          hint="The application's client_id. It cannot be changed later."
          [error]="idMessage()"
          [clearable]="!editing()"
        >
          <input matInput [formField]="f.id" spellcheck="false" autocapitalize="off" placeholder="my-app" />
        </app-form-field>
      </p>
      }
      @if (!secretless()) {
      <p>
        <mat-button-toggle-group
          [value]="draft().mode"
          (change)="setMode($event.value)"
          i18n-aria-label="@@Client_secret"
          aria-label="Client secret"
        >
          @if (!doc()) {
            <mat-button-toggle value="none" i18n="@@Oidc_secret_none">No secret</mat-button-toggle>
          }
          <mat-button-toggle value="application" i18n="@@Oidc_secret_application">Given by the application</mat-button-toggle>
          <mat-button-toggle value="meerkat" i18n="@@Oidc_secret_meerkat">Generated by Meerkat</mat-button-toggle>
        </mat-button-toggle-group>
      </p>
      <p class="note">
        @switch (draft().mode) {
          @case ('none') {
            <ng-container i18n="@@Oidc_public_hint"
              >For an application in a browser or on a phone, which cannot keep a secret: it signs in with PKCE.</ng-container
            >
          }
          @case ('meerkat') {
            <ng-container i18n="@@Oidc_drawn_hint"
              >Copy it into the application's configuration now: once saved, it cannot be shown again.</ng-container
            >
          }
          @case ('application') {
            @if (refs().length) {
              <ng-container i18n="@@Oidc_given_or_secret_hint"
                >Paste the secret set in the application, or choose the Kubernetes Secret its deployment writes it in.</ng-container
              >
            } @else {
              <ng-container i18n="@@Oidc_given_hint"
                >Paste the secret set in the application.</ng-container
              >
            }
          }
        }
      </p>
      <p>
        <app-form-field
          i18n-label="@@Client_secret"
          label="Client secret"
          floatLabel="always"
          [hint]="secretHint()"
          [error]="secretMessage()"
          [clearable]="draft().mode === 'application'"
          [copyable]="draft().mode === 'meerkat' && !!draft().secret"
          [revealable]="draft().mode === 'application' && !chosenRef()"
          [masked]="draft().mode === 'application' && !chosenRef()"
          [actionIcon]="draft().mode === 'meerkat' ? 'refresh' : ''"
          i18n-actionLabel="@@Draw_another_secret"
          actionLabel="Generate another"
          unlocks
          (action)="redraw()"
        >
          <!-- A one-line textarea, as the vault's secret field: browsers and
               password managers never offer their autofill on a textarea. -->
          <textarea
            matInput
            rows="1"
            class="oneline"
            [formField]="f.secret"
            [placeholder]="secretPlaceholder()"
            [matAutocomplete]="secretSources"
            [matAutocompleteDisabled]="draft().mode !== 'application' || !sources().length"
            autocomplete="off"
            data-bwignore="true"
            data-1p-ignore="true"
            data-lpignore="true"
            spellcheck="false"
            autocapitalize="off"
            (keydown.enter)="$event.preventDefault()"
          ></textarea>
        </app-form-field>
        <!-- A client secret is no login of the person typing, and a password
             manager's menu covered the list below: the field is a textarea,
             masked in CSS while it holds a typed secret ("masked"), and the
             managers that read an opt-out are given theirs too. -->
        <!-- The Secret keys the applications behind the routes read, with the
             routes they come from. A value typed that is none of them is the
             secret itself. -->
        <mat-autocomplete #secretSources="matAutocomplete">
          @for (o of refOptions(); track o.ref) {
            <mat-option [value]="o.ref">
              <span>{{ o.ref }}</span>
              <small class="option-routes">{{ o.routes }}</small>
            </mat-option>
          }
        </mat-autocomplete>
      </p>
      }
      @if (!doc()) {
        <p>
          <app-form-field
            i18n-label="@@Back_channel_logout"
            label="Back-channel logout"
            i18n-hint="@@Back_channel_logout_hint"
            hint="A path of the application, called when a session ends. Empty: it is not told."
            [error]="logoutMessage()"
            clearable
          >
            <input matInput [formField]="f.backchannel" spellcheck="false" autocapitalize="off" placeholder="/backchannel-logout" />
          </app-form-field>
        </p>
      }

      <p>
        <app-form-field
          i18n-label="@@Audience"
          label="Audience"
          i18n-hint="@@Oidc_audience_hint"
          hint="The name the application expects in its access tokens. Empty: the client id."
        >
          <input matInput [formField]="f.audience" spellcheck="false" [placeholder]="draft().id" />
        </app-form-field>
      </p>
      <p>
        <mat-form-field>
          <mat-label i18n="@@Token_lifetime">Token lifetime</mat-label>
          <mat-select [formField]="f.tokenTtl">
            @for (c of ttlChoices(); track c.key) {
              <mat-option [value]="c.key">{{ c.label }}</mat-option>
            }
          </mat-select>
          <mat-hint i18n="@@Oidc_ttl_hint">Of the ID and access tokens. A refresh renews them.</mat-hint>
        </mat-form-field>
      </p>
     }
     }
      @if (error(); as e) {
        <p class="problem"><mat-icon>error</mat-icon><span>{{ e }}</span></p>
      }
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      @if (created(); as c) {
        <!-- Declared, with something left to say about its routes. -->
        <button matButton="filled" [mat-dialog-close]="c" i18n="@@Close">Close</button>
      } @else {
        <!-- An edit opens with the focus here: on the upstream, its list
             would open over the whole form. -->
        <button matButton mat-dialog-close [attr.cdkFocusInitial]="editing() ? '' : null" i18n="@@Cancel">Cancel</button>
        @if (step() === 'routes' || (connect && step() === 'details')) {
          <button matButton [disabled]="saving()" (click)="back()" i18n="@@Back">Back</button>
        }
        <!-- An edit ends on its routes, as a declaration does. Only the
             list's Regenerate saves from the client: it is about the secret. -->
        @if (editing() && (step() === 'routes' || secretOnly)) {
          <button matButton="filled" [disabled]="f().invalid() || saving()" (click)="submit()" i18n="@@Save">Save</button>
        } @else if (step() === 'routes') {
          <button matButton="filled" [disabled]="f().invalid() || saving()" (click)="submit()" i18n="@@Create">Create</button>
        } @else {
          <button matButton="filled" [disabled]="!canNext() || saving()" (click)="next()" i18n="@@Next">Next</button>
        }
      }
    </mat-dialog-actions>

    <!-- The application: typed, or chosen among the upstreams of the routes. -->
    <ng-template #upstreamField>
      <p>
        <app-form-field
          i18n-label="@@Upstream"
          label="Upstream"
          i18n-hint="@@Oidc_upstream_hint"
          hint="The address the application's routes forward to."
          [error]="upstreamMessage()"
          clearable
          actionIcon="expand_more"
          i18n-actionLabel="@@Show_upstreams"
          actionLabel="Show the upstreams of the routes"
          (action)="showUpstreams(upstreamList)"
        >
          <!-- Any address may be typed. The upstreams the routes forward to
               are a help, shown when asked for (the chevron): opening on
               focus, the list covered the form it belongs to. -->
          <input
            matInput
            [formField]="f.upstream"
            [matAutocomplete]="upstreamChoices"
            [matAutocompleteDisabled]="!upstreamsShown()"
            #upstreamList="matAutocompleteTrigger"
            spellcheck="false"
            autocapitalize="off"
            placeholder="http://my-app.apps.svc:8080"
          />
        </app-form-field>
        <mat-autocomplete #upstreamChoices="matAutocomplete" (closed)="upstreamsShown.set(false)">
          @for (u of upstreams(); track u.upstream) {
            <mat-option [value]="u.upstream" [disabled]="!!u.client">
              <span>{{ u.upstream }}</span>
              <small class="option-routes"
                >{{ u.routes }}
                @if (u.client) {
                  <ng-container i18n="@@Upstream_has_client"> - client {{ u.client }}</ng-container>
                }
              </small>
            </mat-option>
          }
        </mat-autocomplete>
      </p>
    </ng-template>
  `,
})
export class OidcClientDialogComponent {
  private readonly api = inject(ApiService);
  private readonly ref = inject(MatDialogRef<OidcClientDialogComponent, OIDCClient>);
  private readonly data = inject<OidcClientDialogData>(MAT_DIALOG_DATA, { optional: true }) ?? {};

  protected readonly editing = signal(!!this.data.client);
  protected readonly connect = !this.data.client && !!this.data.connect;
  // Opened by the list's Regenerate: the secret, and nothing of the routes.
  protected readonly secretOnly = !!this.data.client && !!this.data.redraw;
  protected readonly forwards = forwards;

  // A client being connected starts with the application, whose document is
  // read on Next; one declared by hand, or edited, starts with the client,
  // its upstream among the fields.
  protected readonly step = signal<Step>(!this.data.client && this.data.connect ? 'upstream' : 'details');

  // What the client's document says: read on Next for a client being
  // connected, the client's own for one that was.
  protected readonly doc = signal<OIDCDocument | undefined>(
    this.data.client?.documentUrl ? (this.data.client.document ?? {}) : undefined,
  );
  // The id is typed only when the upstream gives none.
  protected readonly asksId = computed(() => {
    const upstream = this.draft().upstream.trim();
    return !this.editing() && !!upstream && !this.idFromUpstream(upstream);
  });
  // A client whose document says it keeps no secret has none to type.
  protected readonly secretless = computed(() => this.doc()?.tokenEndpointAuthMethod === 'none');

  // Declared, with routes that could not be turned: said before closing.
  protected readonly created = signal<OIDCClient | undefined>(undefined);

  // The routes, for the upstreams there are and the routes of the one chosen.
  private readonly routes = toSignal(this.api.listRoutes().pipe(catchError(() => of<Route[]>([]))), {
    initialValue: [] as Route[],
  });

  // Every upstream the routes forward to, with those routes and the client
  // it already has, if any: an application has one.
  protected readonly upstreams = computed(() => {
    const clientOf = new Map<string, string>();
    for (const c of this.data.clients ?? []) {
      if (c.upstream && c.id !== this.data.client?.id) clientOf.set(normalUpstream(c.upstream), c.id);
    }
    const byUpstream = new Map<string, string[]>();
    for (const r of this.routes()) {
      const u = normalUpstream(r.upstream);
      if (!u) continue;
      byUpstream.set(u, [...(byUpstream.get(u) ?? []), r.name]);
    }
    return [...byUpstream.entries()]
      .map(([upstream, names]) => ({ upstream, routes: names.join(', '), client: clientOf.get(upstream) ?? '' }))
      .sort((a, b) => a.upstream.localeCompare(b.upstream));
  });

  // The list is shown when asked for, never on focus.
  protected readonly upstreamsShown = signal(false);

  protected showUpstreams(list: MatAutocompleteTrigger): void {
    this.upstreamsShown.set(true);
    // Once the field has taken the list back: it was switched off.
    setTimeout(() => list.openPanel());
  }

  // The routes of the application chosen, in routing order.
  protected readonly upstreamRoutes = computed(() => {
    const u = normalUpstream(this.draft().upstream);
    return u ? this.routes().filter((r) => normalUpstream(r.upstream) === u) : [];
  });

  // The routes to turn to OIDC with the declaration.
  protected readonly picked = signal<string[]>([]);

  protected pick(id: string, on: boolean): void {
    this.picked.update((ids) => (on ? [...ids.filter((x) => x !== id), id] : ids.filter((x) => x !== id)));
  }

  // What the client's secret was when the dialog opened, and its visible
  // start: on an edit, a secret left as it is keeps working.
  private readonly initialMode: SecretMode = this.data.redraw ? 'meerkat' : secretModeOf(this.data.client);
  private readonly currentPrefix = this.data.client?.confidential ? (this.data.client.secretPrefix ?? '') : '';
  // The Secret key it is read from, when it is.
  private readonly currentRef = this.data.client?.confidential ? (this.data.client.secretRef ?? '') : '';

  // The application's secret already kept is kept again when nothing is typed.
  private readonly keepsGiven = this.editing() && this.initialMode === 'application' && !!this.currentPrefix;

  // The Secrets the applications behind the routes read, with their keys.
  // None (no route, or not on Kubernetes): the field is a plain secret field.
  protected readonly sources = toSignal(
    this.api.oidcSecretSources().pipe(catchError(() => of<OIDCSecretSource[]>([]))),
    { initialValue: [] as OIDCSecretSource[] },
  );

  // Every key offered, namespace/name/key, with the routes it comes from.
  private readonly offered = computed(() =>
    this.sources().flatMap((s) =>
      s.keys.map((k) => ({ ref: `${s.namespace}/${s.name}/${k}`, routes: (s.routes ?? []).join(', ') })),
    ),
  );

  // The references a value may be: those offered, and the client's own even
  // when the chart no longer offers it.
  protected readonly refs = computed(() => {
    const out = this.offered().map((o) => o.ref);
    return this.currentRef && !out.includes(this.currentRef) ? [...out, this.currentRef] : out;
  });

  // The value IS a reference when it is one of them: chosen in the list, or
  // left as the client had it. Anything else typed is the secret.
  protected readonly chosenRef = computed(() => {
    const d = this.draft();
    return d.mode === 'application' && this.refs().includes(d.secret) ? d.secret : '';
  });

  // The list under the field, narrowed to what is typed; nothing matching
  // closes it, which is what typing a secret does.
  protected readonly refOptions = computed(() => {
    const q = this.draft().secret;
    const all = this.offered();
    return !q || this.chosenRef() ? all : all.filter((o) => o.ref.includes(q));
  });

  protected readonly draft = signal({
    upstream: normalUpstream(this.data.client?.upstream ?? this.data.upstream),
    docPath: '/oauth-client.json',
    backchannel: this.data.client?.documentUrl ? '' : (this.data.client?.backchannelLogoutUri ?? ''),
    id: this.data.client?.id ?? '',
    mode: this.initialMode,
    audience: this.data.client?.audience ?? '',
    tokenTtl: this.data.client?.tokenTtl || DEFAULT_TTL,
    // Drawn at once where a secret is due: a new client, one that has none
    // yet (imported without it), or the list's Regenerate. A client reading
    // its secret from a Secret shows that Secret's key.
    secret:
      this.initialMode === 'meerkat' && (!this.currentPrefix || this.data.redraw)
        ? drawSecret()
        : this.initialMode === 'application'
          ? (this.data.client?.secretRef ?? '')
          : '',
  });

  protected readonly f = form(this.draft, (p) => {
    // The client_id is in the application's configuration: changing it here
    // would sign nobody in, so it is chosen once.
    disabled(p.id, () => this.editing());
    validate(p.id, ({ value }) => {
      const v = value();
      // A client read from its document is called what the document says,
      // and any other after its upstream.
      if (this.doc() || !this.asksId()) return [];
      if (!v) return [{ kind: 'id', message: $localize`:@@Client_id_required:A client id is required.` }];
      if (this.editing()) return [];
      if (!CLIENT_ID.test(v)) {
        return [{ kind: 'id', message: $localize`:@@Client_id_shape:Lower-case letters, digits, dot, dash or underscore, starting with a letter or a digit; 63 at most.` }];
      }
      if (this.data.clients?.some((c) => c.id === v)) {
        return [{ kind: 'id', message: $localize`:@@Client_id_taken:Another client already has this id.` }];
      }
      return [];
    });
    // The application: one client each.
    validate(p.upstream, ({ value }) => {
      const v = normalUpstream(value());
      if (!v) {
        return this.editing() ? [] : [{ kind: 'upstream', message: $localize`:@@Oidc_upstream_required:Choose the application's upstream.` }];
      }
      if (/\s/.test(v)) return [{ kind: 'upstream', message: $localize`:@@Oidc_upstream_spaces:No spaces.` }];
      const other = this.upstreams().find((u) => u.upstream === v)?.client;
      if (other) {
        return [{ kind: 'upstream', message: $localize`:@@Oidc_upstream_taken:This application already has the client ${other}:client:.` }];
      }
      return [];
    });
    validate(p.docPath, ({ value }) => {
      if (!this.connect) return [];
      const v = value().trim();
      return v.startsWith('/') && v.length > 1 && !/\s/.test(v)
        ? []
        : [{ kind: 'path', message: $localize`:@@Client_document_path_shape:A path on the upstream, starting with /.` }];
    });
    // Where the application is told: a path of its own, or a whole address.
    validate(p.backchannel, ({ value, valueOf }) => {
      const v = value().trim();
      if (!v || this.doc()) return [];
      if (v.startsWith('/')) {
        return valueOf(p.upstream).trim()
          ? []
          : [{ kind: 'logout', message: $localize`:@@Back_channel_needs_upstream:A path needs the application's upstream.` }];
      }
      return /^https?:\/\/[^\s#*]+$/.test(v)
        ? []
        : [{ kind: 'logout', message: $localize`:@@Back_channel_shape:A path starting with /, or a whole http address.` }];
    });
    // Off without a secret, and not typed over when Meerkat draws it.
    disabled(p.secret, ({ valueOf }) => valueOf(p.mode) === 'none');
    readonly(p.secret, ({ valueOf }) => valueOf(p.mode) === 'meerkat');
    // Same bounds as the server, said before it does. Empty is a secret left
    // as it is, which only a client that already has one of that kind can do.
    validate(p.secret, ({ value, valueOf }) => {
      if (valueOf(p.mode) !== 'application') return [];
      const v = value();
      if (this.refs().includes(v)) return [];
      if (!v && this.keepsGiven) return [];
      if (!v) return [{ kind: 'secret', message: $localize`:@@Application_secret_required:Paste the secret the application uses.` }];
      if (v.length < GIVEN_SECRET_MIN || v.length > GIVEN_SECRET_MAX) {
        return [{ kind: 'secret', message: $localize`:@@Application_secret_length:From ${GIVEN_SECRET_MIN}:MIN: to ${GIVEN_SECRET_MAX}:MAX: characters.` }];
      }
      if (/\s/.test(v)) {
        return [{ kind: 'secret', message: $localize`:@@Application_secret_spaces:No spaces.` }];
      }
      return [];
    });
  });

  protected setMode(mode: SecretMode): void {
    // Back to the kind of secret the client has: as it is, nothing to type.
    // Anything else starts afresh - drawn now, or empty to paste into.
    const kept = this.editing() && mode === this.initialMode && !!(this.currentPrefix || this.currentRef) && !this.data.redraw;
    const secret = mode === 'meerkat' && !kept ? drawSecret() : mode === 'application' && kept ? this.currentRef : '';
    this.draft.update((d) => ({ ...d, mode, secret }));
  }

  protected redraw(): void {
    this.draft.update((d) => ({ ...d, secret: drawSecret() }));
  }

  protected readonly idMessage = computed(() => this.f.id().errors()[0]?.message ?? '');
  protected readonly upstreamMessage = computed(() => this.f.upstream().errors()[0]?.message ?? '');
  protected readonly docPathMessage = computed(() => this.f.docPath().errors()[0]?.message ?? '');
  protected readonly logoutMessage = computed(() => this.f.backchannel().errors()[0]?.message ?? '');

  // Next is offered once the step it leaves is right.
  protected readonly canNext = computed(() =>
    this.step() === 'upstream'
      ? this.f.upstream().valid() && this.f.docPath().valid()
      : !this.f().invalid(),
  );

  protected back(): void {
    this.error.set('');
    this.step.update((s) => (s === 'routes' ? 'details' : this.connect ? 'upstream' : s));
  }

  protected next(): void {
    this.error.set('');
    if (this.step() === 'details') {
      // Declared by hand: called after the application, the host of its
      // upstream. A client that exists keeps its name.
      if (!this.doc() && !this.editing()) {
        const named = this.idFromUpstream(this.draft().upstream);
        if (named) this.draft.update((d) => ({ ...d, id: named }));
      }
      // Ticked at first: on a new client the routes that forward nothing
      // yet (one that already forwards something keeps it unless ticked),
      // on an existing one the routes that sign in through it.
      this.picked.set(
        this.upstreamRoutes()
          .filter((r) => (this.editing() ? r.identity?.mechanism === 'oidc' : !r.identity?.mechanism))
          .map((r) => r.id),
      );
      this.step.set('routes');
      return;
    }
    // The document is read now, so a refusal is said on the step that asked.
    this.saving.set(true);
    this.api.readOidcDocument(this.documentUrl()).subscribe({
      next: (read) => {
        this.saving.set(false);
        if (read.known) {
          this.error.set($localize`:@@Client_document_known:A client is already declared as ${read.document.clientId ?? ''}:client:.`);
          return;
        }
        this.doc.set(read.document);
        const secretless = read.document.tokenEndpointAuthMethod === 'none';
        this.draft.update((d) => ({
          ...d,
          id: read.document.clientId ?? '',
          mode: secretless ? 'none' : d.mode === 'none' ? 'meerkat' : d.mode,
          secret: secretless ? '' : d.mode === 'none' || !d.secret ? drawSecret() : d.secret,
        }));
        this.step.set('details');
      },
      error: (e: HttpErrorResponse) => {
        this.saving.set(false);
        this.error.set(errorText(e));
      },
    });
  }

  // A client id read off an upstream: its host, the name the application
  // answers to in the cluster (http://my-app.apps.svc:8080 gives
  // my-app.apps.svc). Empty when the host says nothing usable, or the id is
  // taken.
  private idFromUpstream(upstream: string): string {
    let host = '';
    try {
      host = new URL(normalUpstream(upstream)).hostname;
    } catch {
      return '';
    }
    // An address is not a name.
    if (/^[\d.]+$/.test(host) || host.includes(':')) return '';
    const id = host.toLowerCase();
    return CLIENT_ID.test(id) ? id : '';
  }

  // Where the document is read: the path, on the upstream.
  private documentUrl(): string {
    const d = this.draft();
    return normalUpstream(d.upstream) + d.docPath.trim();
  }
  protected readonly secretMessage = computed(() => this.f.secret().errors()[0]?.message ?? '');

  // The secret the client keeps, shown by its start while it is left as it is.
  protected readonly secretPlaceholder = computed(() => {
    const d = this.draft();
    if (d.mode === 'none') return $localize`:@@Oidc_no_secret:No secret`;
    if (this.editing() && d.mode === this.initialMode && this.currentPrefix && !d.secret) {
      // A drawn secret by its start, the application's by its hash's.
      return this.currentPrefix.startsWith(DRAWN_PREFIX) ? `${this.currentPrefix}...` : this.currentPrefix;
    }
    return '';
  });

  // On an existing client, a new secret replaces the current one.
  protected readonly secretHint = computed(() => {
    const d = this.draft();
    const ref = this.chosenRef();
    if (ref && (!this.editing() || ref !== this.currentRef || this.initialMode !== 'application')) {
      return this.editing() && (this.currentPrefix || this.currentRef)
        ? $localize`:@@Oidc_secret_ref_replaces:Read from this Secret at each sign-in. The current secret stops working when you save.`
        : $localize`:@@Oidc_secret_ref_read:Read from this Secret at each sign-in.`;
    }
    if (ref) return $localize`:@@Oidc_secret_ref_kept:Read from this Secret at each sign-in. Paste a secret or choose another to replace it.`;
    if (d.mode === 'none' || !this.editing() || !this.currentPrefix) return '';
    if (!d.secret) {
      return d.mode === 'meerkat'
        ? $localize`:@@Oidc_secret_kept_draw:Kept as it is. Generate another to replace it.`
        : $localize`:@@Oidc_secret_kept_paste:Kept as it is. Paste another to replace it.`;
    }
    return $localize`:@@Oidc_secret_replaces:The current secret stops working when you save.`;
  });

  protected readonly ttlChoices = computed<DurationChoice[]>(() =>
    withCurrent(
      TTL_CHOICES.map((k) => ({
        key: k,
        label: k === DEFAULT_TTL ? $localize`:@@Duration_default:${humanIso(k)}:DURATION: (default)` : humanIso(k),
      })),
      this.draft().tokenTtl,
    ),
  );

  protected readonly saving = signal(false);
  protected readonly error = signal('');

  protected submit(): void {
    if (this.f().invalid()) return;
    const d = this.draft();
    const client: OIDCClient = {
      id: d.id.trim(),
      confidential: d.mode !== 'none',
      audience: d.audience.trim(),
      tokenTtl: d.tokenTtl,
      upstream: normalUpstream(d.upstream),
    };
    // What the document says is the document's: only a client typed by
    // hand says where it is told.
    if (!this.doc()) client.backchannelLogoutUri = d.backchannel.trim();
    // Whatever its origin, the server is handed the secret and keeps its hash
    // - or the Secret's key it reads it from.
    const ref = this.chosenRef();
    const secret = d.mode === 'none' || ref ? '' : d.secret;
    // On an edit, a reference left as it was changes nothing.
    const newRef = ref && !(this.editing() && ref === this.currentRef) ? ref : '';
    this.saving.set(true);
    this.error.set('');
    const done = {
      next: (c: OIDCClient) => this.ref.close(c),
      error: (e: HttpErrorResponse) => {
        this.saving.set(false);
        this.error.set(errorText(e));
      },
    };
    if (!this.editing()) {
      const body: OIDCClientCreate = { ...client, signInRoutes: this.picked() };
      if (newRef) body.secretRef = newRef;
      else if (secret) body.secret = secret;
      if (this.connect) {
        // Called what its document calls it: the server reads it again.
        body.documentUrl = this.documentUrl();
        body.id = '';
      }
      this.api.createOidcClient(body).subscribe({
        ...done,
        next: (out) => {
          if (!out.notSwitched?.length) return done.next(out.client);
          // Declared, but a route was not turned: said, then closed by hand.
          this.saving.set(false);
          this.created.set(out.client);
          this.error.set(out.notSwitched.join(' '));
        },
      });
      return;
    }
    // The routes are said with the client when their page was reached: all
    // those that sign in through it. One that could not follow is said, then
    // the dialog is closed by hand, as on a declaration.
    const routes = this.step() === 'routes' ? { signInRoutes: this.picked() } : {};
    const saved = (c: OIDCClient, notSwitched: string[] | undefined) => {
      if (!notSwitched?.length) return done.next(c);
      this.saving.set(false);
      this.created.set(c);
      this.error.set(notSwitched.join(' '));
    };
    this.api.updateOidcClient({ ...client, ...routes }).subscribe({
      ...done,
      next: (c) => {
        if (!secret && !newRef) return saved(c, c.notSwitched);
        // Saved, then the secret: a refusal of the secret leaves the dialog
        // open on it, the rest already kept.
        this.api
          .regenerateOidcClientSecret(c.id, secret || undefined, newRef || undefined)
          .subscribe({ ...done, next: (out) => saved(out.client, c.notSwitched) });
      },
    });
  }
}

// Opens the editor. Resolves the saved client, or undefined when nothing was
// saved.
export function editOidcClient(dialog: MatDialog, data: OidcClientDialogData): Promise<OIDCClient | undefined> {
  return firstValueFrom(
    dialog
      .open<OidcClientDialogComponent, OidcClientDialogData, OIDCClient>(OidcClientDialogComponent, {
        data,
        width: '640px',
        maxWidth: '92vw',
        restoreFocus: true,
      })
      .afterClosed(),
  );
}
