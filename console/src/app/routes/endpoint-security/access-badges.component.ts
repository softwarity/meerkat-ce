import { Component, computed, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MatIconModule } from '@angular/material/icon';
import { MatTooltipModule } from '@angular/material/tooltip';
import { ACCESS_LEVELS, AccessState, capabilityLabel, isEmpty, levelShort } from './access-editor.component';

// The rule at a glance. The LEVEL is written, not drawn: a lit padlock said
// "some rule" and left "signed in", "in an organisation" and "in one of these
// two" looking identical, which is the one thing a list of routes has to make
// obvious. So it is a short word - AUTH, ORG, ORG-2 - and only the two lists
// and the endpoint count stay as icons, where a number IS the information.
//
// The counts sit in a FIXED-WIDTH slot right of their icon, so a number
// appearing never shifts the row.
//
// `unguarded` is the one thing drawn in the error tone: Meerkat poses NO
// condition here and none on any endpoint either. That is a legitimate choice -
// the service decides on its own - but on a list of forty routes it is the one
// state worth spotting without reading, because it is also what an unfinished
// route looks like.
@Component({
  selector: 'app-access-badges',
  imports: [MatIconModule, MatTooltipModule, RouterLink],
  template: `
    <span class="set" [class.delegated]="empty()" [class.unguarded]="unguarded()">
      <span
        class="lvl"
        [class.act]="pickable()"
        [class.on]="gated()"
        [matTooltip]="levelTip()"
        (click)="pick('access', $event)"
      >{{ levelShort() }}</span>
      <span class="d d-users" [class.on]="namedUsers()" [matTooltip]="usersTip()">
        <mat-icon>group</mat-icon><span class="n">{{ namedUsers() || '' }}</span>
      </span>
      <span class="d d-roles" [class.on]="grantCount() > 0" [matTooltip]="rolesTip()">
        <mat-icon>badge</mat-icon><span class="n">{{ grantCount() || '' }}</span>
      </span>
      @if (limits() !== null) {
        <span
          class="d d-limits"
          [class.act]="pickable()"
          [class.on]="(limits() ?? 0) > 0"
          [matTooltip]="limitsTip()"
          (click)="pick('limits', $event)"
        >
          <mat-icon>speed</mat-icon><span class="n">{{ limits() || '' }}</span>
        </span>
      }
      @if (endpoints() !== null) {
        @if (endpointsLink(); as link) {
          <a
            class="d d-endpoints act"
            [class.on]="(endpoints() ?? 0) > 0"
            [routerLink]="link"
            [queryParams]="endpointsQuery()"
            [matTooltip]="endpointsTip()"
            (click)="$event.stopPropagation()"
          >
            <mat-icon>api</mat-icon><span class="n">{{ endpoints() || '' }}</span>
          </a>
        } @else {
          <span class="d d-endpoints" [class.on]="(endpoints() ?? 0) > 0" [matTooltip]="endpointsTip()">
            <mat-icon>api</mat-icon><span class="n">{{ endpoints() || '' }}</span>
          </span>
        }
      }
    </span>
  `,
  styles: [
    `
      .set {
        display: inline-flex;
        align-items: center;
        gap: 10px;
      }
      .d {
        display: inline-flex;
        align-items: center;
        color: var(--mat-sys-outline);
        opacity: 0.5;
      }
      .d mat-icon {
        font-size: 20px;
        width: 20px;
        height: 20px;
      }
      // Every dimension reserves the same count slot, the level included even
      // though it never has a number: without it the icons that DO carry a
      // count trail two characters of nothing and the row reads unevenly
      // spaced.
      // The level, written. Sized for its widest form (TENANT and a count) so
      // the icons after it line up whatever the rule says, and none of them
      // is pushed out of its column by a longer word.
      .lvl {
        display: inline-block;
        min-width: 10ch;
        text-align: center;
        padding: 1px 6px;
        border-radius: 999px;
        font-size: 0.68rem;
        font-weight: 700;
        letter-spacing: 0.04em;
        color: var(--mat-sys-on-surface-variant);
        border: 1px solid var(--mat-sys-outline-variant);
      }
      .lvl.on {
        color: light-dark(#a85400, #d98420);
        border-color: currentColor;
      }
      .n {
        display: inline-block;
        width: 2ch;
        text-align: left;
        margin-left: 2px;
        font-size: 0.7rem;
        font-weight: 700;
      }
      .set.delegated .d {
        opacity: 0.32;
      }
      .d-users.on {
        color: light-dark(#1565c0, #2f6feb);
        opacity: 1;
      }
      .d-roles.on {
        color: var(--mk-signal);
        opacity: 1;
      }
      .d-endpoints.on {
        color: light-dark(#1565c0, #2f6feb);
        opacity: 1;
      }
      // A badge that is a door looks like one. Here and not in the screen
      // that uses it: a rule there cannot reach inside this component.
      .lvl.act,
      .d-limits.act {
        cursor: pointer;
      }
      // Actionable: this one goes somewhere, so it says so on hover.
      a.act {
        text-decoration: none;
        border-radius: 6px;
      }
      a.act:hover {
        background: var(--mat-sys-surface-container-high);
        opacity: 1;
      }
      // Nothing gated anywhere: the only state this row raises its voice for.
      .set.unguarded .d,
      .set.unguarded .lvl {
        color: var(--mat-sys-error);
        opacity: 0.85;
      }
      .set.unguarded .lvl {
        border-color: currentColor;
      }
    `,
  ],
})
export class AccessBadgesComponent {
  readonly access = input.required<AccessState>();
  // The number of per-endpoint overrides (RBAC-07). null - the default - means
  // the question does not arise here: a route exposing no OpenAPI spec has
  // nothing to override, and inside the endpoint screen a single operation is
  // one rule, not a set of them.
  // How many bounds this row carries (ROUTE-08/QUOTA-05). Null hides the slot
  // entirely, for the lists where the question does not arise.
  readonly limits = input<number | null>(null);
  readonly endpoints = input<number | null>(null);
  // Where that count is edited. Given, the badge becomes the way in - which is
  // the difference between reading "3 endpoints have their own rule" and being
  // able to do something about it.
  readonly endpointsLink = input<string | null>(null);
  readonly endpointsQuery = input<Record<string, string>>({});
  // Drawn in the error tone. The caller decides, because only it knows what
  // "nothing gated" means in its screen: on a list of routes it is a rule
  // gating nothing anywhere, inside the endpoint screen an operation with no
  // override simply follows the route.
  readonly unguarded = input(false);
  // Where a click on a badge should take the reader. Wired only where there is
  // somewhere to go: on a plain list these are a reading, not a control.
  readonly picked = output<'access' | 'limits'>();
  // Whether these badges are a way IN or only a reading. Stated rather than
  // inferred from whether anybody bound the output: a control that looks
  // clickable on a list where nothing happens is worse than a plain badge.
  readonly clickable = input(false);

  protected readonly empty = computed(() => isEmpty(this.access()));
  protected readonly gated = computed(() => this.access().level !== '');
  // The written form. Kept to a few characters because it sits in a table
  // column: the full sentence is one hover away, and the organisations it
  // names come with it rather than needing a second badge.
  protected readonly levelShort = computed(() => levelShort(this.access()));
  // The full sentence on hover, carried by the level chip alone - the set used
  // to hold one too, and every icon then answered twice. The organisations
  // themselves are not listed: the rule carries ids, which say nothing to a
  // reader, and the route's own screen shows them by name.
  protected readonly levelTip = computed(() => {
    if (this.unguarded()) return this.unguardedTip;
    if (this.empty()) return this.delegatedTip;
    return ACCESS_LEVELS.find((l) => l.value === this.access().level)?.label ?? '';
  });
  protected readonly delegatedTip = $localize`:@@Delegated_to_backend:No rule here: the service decides`;
  protected readonly unguardedTip = $localize`:@@Nothing_gated_here:No rule on the route or any endpoint: the service decides.`;
  protected readonly pickable = this.clickable;

  protected pick(what: 'access' | 'limits', e: Event): void {
    if (!this.clickable()) return;
    e.stopPropagation();
    this.picked.emit(what);
  }

  protected readonly limitsTip = computed(() => {
    const n = this.limits() ?? 0;
    return n === 0
      ? $localize`:@@No_bound_here:No limit of its own: only the route's apply.`
      : $localize`:@@Bounds_here:${n}:count: limit(s) of its own, on top of the route's.`;
  });

  protected readonly endpointsTip = computed(() => {
    const n = this.endpoints() ?? 0;
    return n
      ? $localize`:@@Endpoints_with_their_own_rule:Endpoints with their own rule` + ': ' + n
      : $localize`:@@Every_endpoint_follows_the_route:Every endpoint follows the route's rule`;
  });
  // Named users count only where the rule can USE them. On a rule that poses
  // no condition they except nobody from anything (see isEmpty), and lighting
  // the badge there said "alice is allowed on this route" about a route open
  // to the whole world - which is how one leftover name reads as a security
  // decision somebody made on purpose.
  protected readonly namedUsers = computed(() => (this.empty() ? 0 : this.access().users.length));
  protected readonly usersTip = computed(() => {
    const u = this.access().users;
    if (this.empty() && u.length) {
      // Say it rather than hide it: the name is really in there, it will go on
      // the next save, and until then somebody looking at the data would
      // otherwise wonder which of the two screens is lying.
      return $localize`:@@Users_listed_but_ignored:Ignored, this rule sets no condition: ${u.join(', ')}:USERS:`;
    }
    return u.length ? $localize`:@@Users:Users` + ': ' + u.join(', ') : $localize`:@@Users:Users`;
  });
  // Roles and capabilities are one axis - any one of them grants - so they
  // share the badge, and the tooltip tells them apart.
  protected readonly grantCount = computed(
    () => this.access().roles.length + (this.access().capabilities?.length ?? 0),
  );
  protected readonly rolesTip = computed(() => {
    const r = this.access().roles;
    const c = this.access().capabilities ?? [];
    const parts: string[] = [];
    if (r.length) parts.push($localize`:@@Roles:Roles` + ': ' + r.join(', '));
    if (c.length) parts.push($localize`:@@Capabilities:Capabilities` + ': ' + c.map(capabilityLabel).join(', '));
    return parts.length ? parts.join(' / ') : $localize`:@@Roles:Roles`;
  });
}
