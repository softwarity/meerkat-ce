import { Component, effect, inject, input, signal, untracked } from '@angular/core';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { catchError, of } from 'rxjs';
import { ApiService, LoginEvent } from '../api.service';
import { MeService } from '../me.service';
import { ZonedDatePipe } from '../shared/zoned-date.pipe';
import { errorText, isRefusal } from '../shared/http-error';
import { LoadFailedComponent } from '../shared/load-failed.component';

// A user's sign-in history, read-only: the same data the user sees on
// /profile/history. Loads itself - with a tenantId the tenant-scoped endpoint
// answers (OWNER/ADMIN), otherwise the root one.
@Component({
  selector: 'app-login-history',
  imports: [LoadFailedComponent, LoadingIndicatorComponent, ZonedDatePipe],
  styles: [
    `
      :host {
        display: block;
      }
      .row {
        display: flex;
        align-items: center;
        gap: 10px;
        padding: 8px 0;
      }
      .row + .row {
        border-top: 1px solid var(--mat-sys-outline-variant);
      }
      .lines {
        flex: 1;
        min-width: 0;
        display: grid;
        gap: 2px;
      }
      .label {
        font-size: 0.9rem;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }
      .meta {
        font-size: 0.72rem;
        color: var(--mat-sys-on-surface-variant);
      }
      .method {
        font-size: 0.62rem;
        text-transform: uppercase;
        letter-spacing: 0.08em;
        border: 1px solid var(--mat-sys-outline-variant);
        border-radius: 999px;
        padding: 2px 8px;
        color: var(--mat-sys-on-surface-variant);
        white-space: nowrap;
      }
      .when {
        font-size: 0.75rem;
        color: var(--mat-sys-on-surface-variant);
        white-space: nowrap;
      }
      .empty {
        margin: 0;
        padding: 8px 0;
        color: var(--mat-sys-on-surface-variant);
        font-size: 0.85rem;
      }
    `,
  ],
  template: `
    @if (events(); as list) {
      @for (e of list; track e.id) {
        <div class="row">
          <div class="lines">
            <span class="label">{{ e.label }}</span>
            @if (e.ip || e.country) {
              <span class="meta">{{ e.ip }}@if (e.peer) { <ng-container i18n="@@Ip_via_peer">via</ng-container> {{ e.peer }}}{{ e.country ? ' - ' + e.country : '' }}</span>
            }
            <!-- The whole history spans tenants: each line says which one it
                 entered. A tenant's own history needs no such line. -->
            @if (!tenantId() && e.tenantName) {
              <span class="meta"><ng-container i18n="@@Tenant_colon">Tenant:</ng-container> {{ e.tenantName }}</span>
            }
          </div>
          <span class="method">{{ methodLabel(e.method) }}</span>
          <span class="when">{{ e.at | zoned: zone() }}</span>
        </div>
      } @empty {
        @if (loadError()) {
          <app-load-failed [message]="loadError()" (retry)="retry()" />
        } @else {
          <p class="empty" i18n="@@No_sign_in_recorded_yet">No sign-in recorded yet.</p>
        }
      }
    } @else {
      <loading-indicator />
    }
  `,
})
export class LoginHistoryComponent {
  readonly userId = input.required<string>();
  readonly tenantId = input('');

  private readonly api = inject(ApiService);
  protected readonly zone = inject(MeService).timezone;
  protected readonly events = signal<LoginEvent[] | null>(null);
  // A history that could not be read is not one with no sign-in in it.
  protected readonly loadError = signal('');

  constructor() {
    effect(() => {
      const userId = this.userId();
      const tenantId = this.tenantId();
      untracked(() => this.load(userId, tenantId));
    });
  }

  private load(userId: string, tenantId: string): void {
    this.events.set(null);
    this.loadError.set('');
    (tenantId ? this.api.memberLogins(tenantId, userId) : this.api.userLogins(userId))
      .pipe(
        catchError((e: unknown) => {
          if (!isRefusal(e)) {
            this.loadError.set($localize`:@@Sign_ins_unread:Could not read the sign-ins: ${errorText(e)}:reason:`);
          }
          return of<LoginEvent[]>([]);
        }),
      )
      .subscribe((list) => this.events.set(list));
  }

  protected retry(): void {
    this.load(this.userId(), this.tenantId());
  }

  protected methodLabel(method: string): string {
    switch (method) {
      case 'tenant':
        return $localize`:@@method_tenant_switch:tenant switch`;
      case 'passkey':
        return $localize`:@@method_passkey:passkey`;
      case 'totp':
        return $localize`:@@method_password_code:password + code`;
      default:
        return $localize`:@@method_password:password`;
    }
  }
}
