import { Component, computed, inject, input, output } from '@angular/core';
import { MatChipsModule } from '@angular/material/chips';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatSelectModule } from '@angular/material/select';
import { AccessLevel, Capability, Role, Tenant, User } from '../../api.service';
import { MeService } from '../../me.service';

// The editable, non-optional shape of an access rule inside the editor.
export interface AccessState {
  level: AccessLevel;
  tenants: string[];
  roles: string[];
  users: string[];
  // A whole route's rule only (see the editor's withCapabilities).
  capabilities?: Capability[];
  adminTenants?: string[];
}

// What a route may ask the account to hold, beside the roles. Root passes
// wherever one is asked; tenantAdmin is the owner or an ADMIN member of the
// ACTIVE tenant, and is offered only when there are tenants to administer.
export const CAPABILITIES: { value: Capability; label: string }[] = [
  { value: 'root', label: $localize`:@@Cap_root:Root` },
  { value: 'infraAdmin', label: $localize`:@@Cap_infra_admin:Infra admin` },
  { value: 'appAdmin', label: $localize`:@@Cap_app_admin:App admin` },
  { value: 'dev', label: $localize`:@@Cap_dev:Developer` },
  { value: 'tenantAdmin', label: $localize`:@@Cap_tenant_admin:Tenant admin` },
];

export function capabilityLabel(c: Capability): string {
  return CAPABILITIES.find((x) => x.value === c)?.label ?? c;
}

export function emptyAccess(): AccessState {
  return { level: '', tenants: [], roles: [], users: [] };
}

// Empty means Meerkat poses no condition of its own; the upstream still
// applies whatever it applies.
export function isEmpty(a: AccessState): boolean {
  // Users are an EXCEPTION and an exception needs a condition: delegated with
  // no role asked poses none, so a name listed there excepts nobody from
  // anything and the rule is empty (the gateway reads it the same way - see
  // store.Access.Empty). Such a list is a leftover: the editor clears it when
  // the level goes back to delegated, so it only survives on rules written
  // before that, or through the API.
  return a.level === '' && a.roles.length === 0;
}

// The level in a few characters - AUTH, ORG, ORG-2, DENY - shared by the
// routes table's badges and the route editor's section mark, so the same rule
// does not read as two different things one click apart. An em dash for
// delegated: there IS no level, and a blank would read as "not loaded yet".
export function levelShort(a: AccessState): string {
  switch (a.level) {
    case 'auth':
      return $localize`:@@Level_short_auth:AUTH`;
    case 'tenant':
      return $localize`:@@Level_short_tenant:TENANT`;
    case 'tenants':
      return $localize`:@@Level_short_tenants:TENANT` + '\u00b7' + a.tenants.length;
    case 'mapped':
      return $localize`:@@Level_short_mapped:MAPPED`;
    case 'capabilities':
      return $localize`:@@Level_short_capabilities:CAP`;
    case 'deny':
      return $localize`:@@Level_short_deny:DENY`;
    default:
      return '\u2014';
  }
}

// The belonging axis, in order. Each entry says what it REQUIRES - and none of
// them says what the SERVICE does, because whatever is chosen here the upstream
// still applies its own rules afterwards. Meerkat gates in addition to it,
// never instead of it, which is why the open end is "delegated" and not
// "public": a level named public would promise something Meerkat cannot grant.
export const ACCESS_LEVELS: { value: AccessLevel; label: string; hint: string }[] = [
  {
    value: '',
    label: $localize`:@@Access_delegated:Anyone`,
    hint: $localize`:@@Access_delegated_hint:Signed in or not: the service decides.`,
  },
  {
    value: 'auth',
    label: $localize`:@@Access_authenticated:Signed in`,
    hint: $localize`:@@Access_authenticated_hint:Anyone with an account, even with no tenant yet.`,
  },
  {
    value: 'mapped',
    label: $localize`:@@Access_any_mapped_role:With any mapped role`,
    hint: $localize`:@@Access_any_mapped_role_hint:The caller must hold one of the roles of the route's Role mapping, whatever they become.`,
  },
  {
    value: 'tenant',
    label: $localize`:@@Access_in_an_organisation:In a tenant`,
    hint: $localize`:@@Access_in_an_organisation_hint:A tenant must be active on the session.`,
  },
  {
    value: 'tenants',
    label: $localize`:@@Access_in_one_of_these:In one of these tenants`,
    hint: $localize`:@@Access_in_one_of_these_hint:The active tenant must be one of those named below.`,
  },
  {
    value: 'capabilities',
    label: $localize`:@@Access_with_capabilities:With capabilities`,
    hint: $localize`:@@Access_with_capabilities_hint:The account must hold one of the capabilities below. Roles given by groups do not count.`,
  },
  {
    value: 'deny',
    label: $localize`:@@Access_nobody:Nobody`,
    hint: $localize`:@@Access_nobody_hint:Refused, except the users named below.`,
  },
];

// One access rule, edited the same way for the whole route and for a single
// endpoint (RBAC-06/07). TWO AXES, ANDed: the belonging level (plus the named
// organisations when it asks for them), and a role filter evaluated in the
// ACTIVE organisation.
//
// Whatever the level, the service still applies its own rules on top: this
// screen adds conditions, it never removes any.
//
// The axes cross on purpose: the role catalogue is global while groups belong
// to an organisation, so a bare role gate means "an admin of ANY organisation" -
// a cross-org console - while naming organisations too means "an admin OF
// Acme". Named users are the exception, not a level: whoever is listed passes
// whatever the level requires (a service account, a support login, an
// application dedicated to one person).
@Component({
  selector: 'app-access-editor',
  imports: [MatChipsModule, MatFormFieldModule, MatIconModule, MatSelectModule],
  template: `
    <!-- The pivot. Four short labels, so it takes the width it needs and
         leaves the rest alone. -->
    <mat-form-field class="level" subscriptSizing="dynamic">
      <mat-label>{{ pivotLabel() }}</mat-label>
      <mat-select [value]="value().level" (selectionChange)="patch({ level: $event.value })">
        @for (l of levels(); track l.value) {
          <mat-option [value]="l.value">
            <span class="opt-main">{{ l.label }}</span>
          </mat-option>
        }
      </mat-select>
      <mat-hint align="end">{{ levelHint() }}</mat-hint>
    </mat-form-field>

    <!-- What only exists BECAUSE of the answer above, set apart so the two are
         not read as four independent questions. One per row: their labels are
         sentences, and side by side both got cut to the same half-word. -->
    @if (narrowable()) {
      <div class="depends">
        @if (value().level === 'tenants') {
          <mat-form-field class="field" subscriptSizing="dynamic">
            <mat-label i18n="@@Organisations_any_of">Tenants (any one grants access)</mat-label>
            <mat-select multiple [value]="value().tenants" (selectionChange)="patch({ tenants: $event.value })">
              <mat-select-trigger>
                @if (value().tenants.length) {
                <mat-chip-set class="chips">
                  @for (id of value().tenants; track id) {
                    <mat-chip (removed)="drop('tenants', id)">
                      {{ tenantName(id) }}
                      <button matChipRemove (click)="$event.stopPropagation()" [attr.aria-label]="tenantName(id)">
                        <mat-icon>cancel</mat-icon>
                      </button>
                    </mat-chip>
                  }
                </mat-chip-set>
                }
              </mat-select-trigger>
              @for (t of tenants(); track t.id) {
                <mat-option [value]="t.id">
                  <span class="opt-main">{{ t.name }}</span>
                  @if (t.description) {
                    <span class="opt-sub">{{ t.description }}</span>
                  }
                </mat-option>
              }
            </mat-select>
          </mat-form-field>
        }

        <!-- The mapping is the list, shown and not typed: what it holds now is
             what the rule asks now. -->
        @if (value().level === 'mapped') {
          @if (mappedRoles()?.length) {
            <mat-chip-set class="chips mapped" i18n-aria-label="@@Mapped_roles" aria-label="Mapped roles">
              @for (name of mappedRoles(); track name) {
                <mat-chip disableRipple>{{ name }}</mat-chip>
              }
            </mat-chip-set>
          } @else {
            <p class="none-mapped">
              <mat-icon>warning</mat-icon>
              <span i18n="@@No_role_mapped_nobody">No role is mapped on this route yet: nobody passes. Map one under Role mapping.</span>
            </p>
          }
        }
        @if (value().level !== 'capabilities' && value().level !== 'mapped') {
        <mat-form-field class="field" subscriptSizing="dynamic">
          <mat-label i18n="@@Roles_any_of">Roles (any one grants access)</mat-label>
          <mat-select multiple [value]="value().roles" (selectionChange)="patch({ roles: $event.value })">
            <mat-select-trigger>
              @if (value().roles.length) {
              <mat-chip-set class="chips">
                @for (name of value().roles; track name) {
                  <mat-chip (removed)="drop('roles', name)">
                    {{ name }}
                    <button matChipRemove (click)="$event.stopPropagation()" [attr.aria-label]="name">
                      <mat-icon>cancel</mat-icon>
                    </button>
                  </mat-chip>
                }
              </mat-chip-set>
              }
            </mat-select-trigger>
            @for (r of roles(); track r.name) {
              <mat-option [value]="r.name">
                <span class="opt-main">{{ r.name }}</span>
                @if (r.description) {
                  <span class="opt-sub">{{ r.description }}</span>
                }
              </mat-option>
            }
          </mat-select>
          <mat-hint align="end" i18n="@@Roles_in_active_org_hint">Held in the active tenant. Left empty, any role passes.</mat-hint>
        </mat-form-field>
        }

        <!-- A role is granted by a tenant's groups, which its administrator
             composes: a screen that administers the platform asks for what
             the account IS instead, which nobody gives himself. -->
        @if (value().level === 'capabilities') {
          <mat-form-field class="field" subscriptSizing="dynamic">
            <mat-label i18n="@@Capabilities_any_of">Capabilities (any one grants access)</mat-label>
            <mat-select multiple [value]="caps()" (selectionChange)="patch({ capabilities: $event.value })">
              <mat-select-trigger>
                @if (caps().length) {
                <mat-chip-set class="chips">
                  @for (c of caps(); track c) {
                    <mat-chip (removed)="drop('capabilities', c)">
                      {{ capLabel(c) }}
                      <button matChipRemove (click)="$event.stopPropagation()" [attr.aria-label]="capLabel(c)">
                        <mat-icon>cancel</mat-icon>
                      </button>
                    </mat-chip>
                  }
                </mat-chip-set>
                }
              </mat-select-trigger>
              @for (c of capabilities(); track c.value) {
                <mat-option [value]="c.value">{{ c.label }}</mat-option>
              }
            </mat-select>
            <mat-hint align="end" i18n="@@Capabilities_hint">Root always passes.</mat-hint>
          </mat-form-field>
          @if (caps().includes('tenantAdmin')) {
            <mat-form-field class="field" subscriptSizing="dynamic">
              <mat-label i18n="@@Admin_of_tenants">Tenant admin of</mat-label>
              <mat-select multiple [value]="adminTenants()" (selectionChange)="patch({ adminTenants: $event.value })">
                <mat-select-trigger>
                  @if (adminTenants().length) {
                  <mat-chip-set class="chips">
                    @for (id of adminTenants(); track id) {
                      <mat-chip (removed)="drop('adminTenants', id)">
                        {{ tenantName(id) }}
                        <button matChipRemove (click)="$event.stopPropagation()" [attr.aria-label]="tenantName(id)">
                          <mat-icon>cancel</mat-icon>
                        </button>
                      </mat-chip>
                    }
                  </mat-chip-set>
                  }
                </mat-select-trigger>
                @for (t of tenants(); track t.id) {
                  <mat-option [value]="t.id">
                    <span class="opt-main">{{ t.name }}</span>
                    @if (t.description) {
                      <span class="opt-sub">{{ t.description }}</span>
                    }
                  </mat-option>
                }
              </mat-select>
              <mat-hint align="end" i18n="@@Admin_of_tenants_hint">The administrator of the active tenant. Left empty, of any tenant.</mat-hint>
            </mat-form-field>
          }
        }
      </div>
    }

    <!-- Answers no question above: it overrides all of them. Which is why it
         only shows when there IS something to override - under a delegated
         route everyone is already through, and naming someone says nothing. -->
    @if (value().level !== '') {
      <div class="exception">
        <div class="exception-head">{{ exceptionLabel() }}</div>
        <mat-form-field class="field" subscriptSizing="dynamic">
          <mat-label>{{ usersLabel() }}</mat-label>
          <mat-select multiple [value]="value().users" (selectionChange)="patch({ users: $event.value })">
            <mat-select-trigger>
              @if (value().users.length) {
              <mat-chip-set class="chips">
                @for (name of value().users; track name) {
                  <mat-chip (removed)="drop('users', name)">
                    {{ name }}
                    <button matChipRemove (click)="$event.stopPropagation()" [attr.aria-label]="name">
                      <mat-icon>cancel</mat-icon>
                    </button>
                  </mat-chip>
                }
              </mat-chip-set>
              }
            </mat-select-trigger>
            @for (u of users(); track u.id) {
              <mat-option [value]="u.username">
                <span class="opt-main">{{ u.username }}</span>
                @if (u.email) {
                  <span class="opt-sub">{{ u.email }}</span>
                }
              </mat-option>
            }
          </mat-select>
          <mat-hint align="end">{{ usersHint() }}</mat-hint>
        </mat-form-field>
      </div>
    }
  `,
  styles: [
    `
      :host {
        display: flex;
        flex-direction: column;
        align-items: stretch;
        gap: 22px;
      }
      .field {
        width: 100%;
      }
      /* The pivot answers with four short words: a full-width select for them
         reads as an empty field. */
      .level {
        width: 100%;
        max-width: 380px;
      }
      /* Set apart, and marked as belonging to the answer above: the rule is
         read as one question with its consequences, not as four questions. */
      /* One per row: their labels are sentences, and side by side both got
         truncated to say the same half-word. */
      .depends {
        display: flex;
        flex-direction: column;
        gap: 16px;
        padding: 4px 0 4px 16px;
        box-shadow: inset 3px 0 0 0 var(--mat-sys-outline-variant);
      }
      .exception {
        padding-top: 18px;
        border-top: 1px solid var(--mat-sys-outline-variant);
      }
      .exception-head {
        margin-bottom: 10px;
        font-size: 0.72rem;
        font-weight: 600;
        letter-spacing: 0.06em;
        text-transform: uppercase;
        color: var(--mat-sys-on-surface-variant);
      }
      /* Two lines per entry: the name is what is picked, the description is
         what tells them apart. Side by side they wrapped into each other. */
      .opt-main {
        display: block;
        line-height: 1.4;
      }
      .opt-sub {
        display: block;
        color: var(--mat-sys-on-surface-variant);
        font-size: 0.78rem;
        line-height: 1.35;
      }
      /* What is chosen, as chips that can be taken back one by one - a
         comma-separated line said the same thing but could not be undone
         without reopening the list. */
      .chips {
        display: flex;
        flex-wrap: wrap;
        gap: 4px;
        padding: 4px 0;
      }
      .chips mat-chip {
        --mat-chip-container-height: 26px;
        --mat-chip-label-text-size: 0.78rem;
      }
      .none-mapped {
        display: flex;
        align-items: center;
        gap: 8px;
        margin: 0;
        color: var(--mat-sys-error);
        font-size: 0.85rem;
      }
      .none-mapped mat-icon {
        flex: none;
      }
    `,
  ],
})
export class AccessEditorComponent {
  readonly value = input.required<AccessState>();
  // What this rule DOES with the callers it describes, which is not always
  // "let them through". A rate limit reuses this editor to say WHO a bound is
  // about, and there the same four fields select rather than admit - a field
  // labelled "users always allowed" inside a limit reads as a way to grant
  // access, which is the opposite of what it does.
  readonly purpose = input<'admits' | 'selects'>('admits');
  readonly users = input<User[]>([]);
  readonly roles = input<Role[]>([]);
  readonly tenants = input<Tenant[]>([]);
  // Offers the "With capabilities" level: a whole route's rule only. An
  // endpoint and a limit refuse it (the gateway says so too).
  readonly withCapabilities = input(false);
  // The catalogue roles the route's Role mapping names, which is what offers
  // the "With any mapped role" level: a whole route's rule only, as above.
  readonly mappedRoles = input<string[] | null>(null);
  readonly valueChange = output<AccessState>();

  private readonly me = inject(MeService);
  protected readonly caps = computed(() => this.value().capabilities ?? []);
  protected readonly adminTenants = computed(() => this.value().adminTenants ?? []);
  // Tenant admin means something only where there are tenants to administer;
  // in a single-tenant installation the app admin is that administrator. A
  // rule saved with it stays listed, so it can be seen and taken back.
  protected readonly capabilities = computed(() =>
    CAPABILITIES.filter((c) => c.value !== 'tenantAdmin' || this.me.multiTenant() || this.caps().includes('tenantAdmin')),
  );
  protected capLabel(c: Capability): string {
    return capabilityLabel(c);
  }

  // What the select OFFERS, which is not the same list in the two purposes.
  //
  // "Delegated" means no condition at all, so choosing it empties the rule -
  // and in a limit that is what the Everybody button beside it does, except
  // that it also makes the panel vanish under the mouse. Two controls for one
  // act, one of them by surprise. So the select only ever narrows here, and
  // widening has one door.
  //
  // "With capabilities" gates a whole route: an endpoint and a limit do not
  // offer it (a rule saved with it stays listed, so it reads true).
  protected readonly levels = computed(() =>
    ACCESS_LEVELS.filter(
      (l) =>
        !(this.purpose() === 'selects' && l.value === '') &&
        (l.value !== 'capabilities' || this.withCapabilities() || this.value().level === 'capabilities') &&
        (l.value !== 'mapped' || this.mappedRoles() !== null || this.value().level === 'mapped'),
    ),
  );
  protected readonly pivotLabel = computed(() =>
    this.purpose() === 'selects'
      ? $localize`:@@Which_callers:Which callers`
      : $localize`:@@Who_may_call_it:Who may call it`,
  );
  protected readonly exceptionLabel = computed(() =>
    this.purpose() === 'selects'
      ? $localize`:@@And_also:And also`
      : $localize`:@@Exception:Exception`,
  );
  protected readonly usersLabel = computed(() =>
    this.purpose() === 'selects'
      ? $localize`:@@Users_always_covered:Users always covered`
      : $localize`:@@Users_always_allowed:Users always allowed`,
  );
  protected readonly usersHint = computed(() =>
    this.purpose() === 'selects'
      ? $localize`:@@Users_covered_hint:They are covered whatever the condition above says.`
      : $localize`:@@Users_exception_hint:They pass whatever is required above.`,
  );
  protected readonly levelHint = computed(() => {
    // "Nobody" plus a name is how this product already writes "only these
    // people" (see Access.Grants: a named user is an exception, and an
    // exception needs something to be excepted from). As a SELECTOR that is a
    // perfectly ordinary thing to want, and the access wording - who gets
    // through - would be describing the wrong act.
    if (this.purpose() === 'selects' && this.value().level === 'deny') {
      return $localize`:@@Selects_nobody_hint:Only the users named below.`;
    }
    return ACCESS_LEVELS.find((l) => l.value === this.value().level)?.hint ?? '';
  });
  // Whether the rule can be narrowed further. Delegated lets everyone through
  // and deny lets nobody: neither has a caller left to filter on roles.
  protected readonly narrowable = computed(() => {
    const l = this.value().level;
    return l !== '' && l !== 'deny';
  });
  // Ids are what travels; names are what is read.
  protected tenantName(id: string): string {
    return this.tenants().find((t) => t.id === id)?.name ?? id;
  }

  // Taking one back from the chips, without reopening the list.
  protected drop(axis: 'tenants' | 'roles' | 'users' | 'capabilities' | 'adminTenants', value: string): void {
    const cur = (this.value()[axis] ?? []) as string[];
    this.patch({ [axis]: cur.filter((v) => v !== value) });
  }

  // Leaving a level drops what only that level meant: named organisations are
  // meaningless anywhere else, and a role filter cannot be evaluated with no
  // organisation to hold it. Keeping them would save a rule the gateway reads
  // differently from the screen that wrote it.
  protected patch(p: Partial<AccessState>): void {
    const next = { ...this.value(), ...p };
    if (next.level !== 'tenants') next.tenants = [];
    // No caller left to filter: everyone is through (delegated) or nobody is
    // (deny). And under delegated a named user excepts them from nothing.
    // What the account IS decides at the capabilities level, and nothing
    // else does: a role filter there would be a second rule out of sight.
    if (next.level === '' || next.level === 'deny' || next.level === 'capabilities' || next.level === 'mapped') next.roles = [];
    if (next.level === '') next.users = [];
    if (next.level !== 'capabilities') next.capabilities = [];
    if (!next.capabilities?.includes('tenantAdmin')) next.adminTenants = [];
    this.valueChange.emit(next);
  }
}
