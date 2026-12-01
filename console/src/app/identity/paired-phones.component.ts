import { Component, effect, inject, input, signal, untracked } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatChipsModule } from '@angular/material/chips';
import { MatIconModule } from '@angular/material/icon';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { ApiService, PairedPhone } from '../api.service';
import { MeService } from '../me.service';
import { DialogsService } from '../shared/dialogs.service';
import { errorText } from '../shared/http-error';
import { ZonedDatePipe } from '../shared/zoned-date.pipe';

// The phones and tablets paired with an account through the companion app
// (Enterprise), read and removed by an administrator. With a tenantId, the
// tenant's own (its administrators); without, every tenant's (root, app
// admin). Removing one ends the sessions its app opened: the device asks to be
// paired again.
@Component({
  selector: 'app-paired-phones',
  imports: [MatButtonModule, MatChipsModule, MatIconModule, MatTooltipModule, LoadingIndicatorComponent, ZonedDatePipe],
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
      .name {
        font-size: 0.9rem;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }
      .meta {
        font-size: 0.72rem;
        color: var(--mat-sys-on-surface-variant);
      }
      .name-line {
        display: flex;
        align-items: center;
        gap: 8px;
        min-width: 0;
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
    @if (phones(); as list) {
      @for (p of list; track p.id) {
        <div class="row">
          <mat-icon>{{ p.format === 'tablet' ? 'tablet_android' : 'smartphone' }}</mat-icon>
          <div class="lines">
            <span class="name-line">
              <span class="name">{{ p.name }}</span>
              <!-- Paired through the phone test address: kept once it closes,
                   since the device then reaches the gateway another way. -->
              @if (p.testClosedAt) {
                <mat-chip-set><mat-chip disableRipple i18n="@@MobileTest_closed">Test address closed</mat-chip></mat-chip-set>
              } @else if (p.testAddress) {
                <mat-chip-set><mat-chip highlighted disableRipple i18n="@@MobileTest_chip">Test address</mat-chip></mat-chip-set>
              }
            </span>
            <span class="meta">{{ platformLabel(p.platform) }} - {{ formatLabel(p.format) }}{{ p.model ? ' - ' + p.model : '' }}</span>
            <span class="meta">
              @if (p.state === 'active') {
                <ng-container i18n="@@Paired_on">Paired</ng-container> {{ p.confirmedAt || p.createdAt | zoned: zone() }}
              } @else {
                <ng-container i18n="@@Pairing_waiting_for_code">Waiting for its code since</ng-container> {{ p.createdAt | zoned: zone() }}
              }
              @if (p.seenAt) {
                - <ng-container i18n="@@Last_activity">Last activity</ng-container> {{ p.seenAt | zoned: zone() }}
              }
            </span>
          </div>
          <button
            matIconButton
            (click)="remove(p)"
            i18n-matTooltip="@@Remove"
            matTooltip="Remove"
            i18n-aria-label="@@Remove"
            aria-label="Remove"
          >
            <mat-icon>delete</mat-icon>
          </button>
        </div>
      } @empty {
        <p class="empty" i18n="@@No_paired_phone">No phone is paired with this account.</p>
      }
    } @else {
      <loading-indicator />
    }
  `,
})
export class PairedPhonesComponent {
  readonly userId = input.required<string>();
  readonly tenantId = input('');

  private readonly api = inject(ApiService);
  private readonly dialogs = inject(DialogsService);
  private readonly snack = inject(MatSnackBar);
  protected readonly zone = inject(MeService).timezone;
  protected readonly phones = signal<PairedPhone[] | null>(null);

  constructor() {
    effect(() => {
      const userId = this.userId();
      const tenantId = this.tenantId();
      untracked(() => this.load(userId, tenantId));
    });
  }

  private load(userId: string, tenantId: string): void {
    this.phones.set(null);
    this.api.pairings(userId, tenantId).subscribe({
      next: (list) => this.phones.set(list),
      error: (err: unknown) => {
        this.phones.set([]);
        this.snack.open(errorText(err), undefined, { duration: 5000 });
      },
    });
  }

  protected platformLabel(platform: string): string {
    return platform === 'ios' ? 'iOS' : platform === 'android' ? 'Android' : platform;
  }

  protected formatLabel(format: string): string {
    return format === 'tablet' ? $localize`:@@Tablet:Tablet` : $localize`:@@Phone:Phone`;
  }

  protected async remove(p: PairedPhone): Promise<void> {
    const ok = await this.dialogs.confirm({
      title: $localize`:@@Remove_paired_phone_NAME:Remove "${p.name}:NAME:"?`,
      message: $localize`:@@Remove_paired_phone_message:The device is signed out and stops receiving notifications. It has to be paired again to be used.`,
      confirmLabel: $localize`:@@Remove:Remove`,
      danger: true,
    });
    if (!ok) return;
    this.api.removePairing(this.userId(), p.id, this.tenantId()).subscribe({
      next: () => this.phones.update((list) => (list ?? []).filter((x) => x.id !== p.id)),
      error: (err: unknown) => this.snack.open(errorText(err), undefined, { duration: 5000 }),
    });
  }
}
