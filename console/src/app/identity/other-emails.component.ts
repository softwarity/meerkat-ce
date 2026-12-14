import { COMMA, ENTER, SPACE } from '@angular/cdk/keycodes';
import { Component, effect, inject, input, signal, untracked } from '@angular/core';
import { MatChipInputEvent, MatChipsModule } from '@angular/material/chips';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatSnackBar } from '@angular/material/snack-bar';
import { ApiService } from '../api.service';
import { errorText, isRefusal } from '../shared/http-error';
import { LoadFailedComponent } from '../shared/load-failed.component';

// The OTHER addresses of an account: what the person is also known by at the
// authorities they sign in through (a private address at GitHub, a second one
// in the company directory), when that is not the address their mail goes to.
//
// They only RECOGNISE. An arrival through an authority that vouches for one of
// them names this account instead of opening a new one - and the account still
// proves it is theirs before the two are joined. No mail is ever sent to them.
//
// Saved as they are typed: one write carries the whole list, so there is no
// Save button to forget and nothing half applied.
@Component({
  selector: 'app-other-emails',
  imports: [LoadFailedComponent, MatChipsModule, MatFormFieldModule, MatIconModule],
  template: `
    @if (loadError()) {
      <app-load-failed [message]="loadError()" (retry)="load(userId())" />
    } @else {
      <mat-form-field class="wide">
        <mat-label i18n="@@Other_addresses">Other addresses</mat-label>
        <mat-chip-grid #grid [disabled]="saving()">
          @for (e of emails(); track e) {
            <mat-chip-row (removed)="remove(e)">
              {{ e }}
              <button matChipRemove [attr.aria-label]="e" type="button">
                <mat-icon>cancel</mat-icon>
              </button>
            </mat-chip-row>
          }
          <input
            type="email"
            placeholder="name@example.com"
            [matChipInputFor]="grid"
            [matChipInputSeparatorKeyCodes]="separators"
            [matChipInputAddOnBlur]="true"
            (matChipInputTokenEnd)="add($event)"
          />
        </mat-chip-grid>
        <mat-hint i18n="@@Other_addresses_hint">Recognised at sign-in through an authority. No mail goes to them.</mat-hint>
      </mat-form-field>
    }
  `,
  styles: `
    /* The section it sits in lays its children out from the start: this one
       takes the drawer's width, an address being long. */
    :host {
      display: block;
      align-self: stretch;
      margin-bottom: 16px;
    }
    .wide {
      width: 100%;
    }
  `,
})
export class OtherEmailsComponent {
  readonly userId = input.required<string>();

  private readonly api = inject(ApiService);
  private readonly snack = inject(MatSnackBar);
  protected readonly emails = signal<string[]>([]);
  protected readonly saving = signal(false);
  protected readonly loadError = signal('');
  protected readonly separators = [ENTER, COMMA, SPACE] as const;

  constructor() {
    effect(() => {
      const userId = this.userId();
      untracked(() => this.load(userId));
    });
  }

  protected load(userId: string): void {
    this.loadError.set('');
    this.api.userEmails(userId).subscribe({
      next: (list) => this.emails.set(list),
      error: (e: unknown) => {
        this.emails.set([]);
        if (!isRefusal(e)) {
          this.loadError.set($localize`:@@Other_addresses_unread:Could not read the other addresses of this account: ${errorText(e)}:reason:`);
        }
      },
    });
  }

  protected add(event: MatChipInputEvent): void {
    const value = event.value.trim().toLowerCase();
    event.chipInput.clear();
    if (!value || this.emails().includes(value)) return;
    this.save([...this.emails(), value]);
  }

  protected remove(email: string): void {
    this.save(this.emails().filter((e) => e !== email));
  }

  // The answer is the list as stored (lower-cased, sorted): shown as it is. A
  // refusal names the address and why, and the list on screen stays what it was.
  private save(next: string[]): void {
    this.saving.set(true);
    this.api.setUserEmails(this.userId(), next).subscribe({
      next: (saved) => {
        this.emails.set(saved);
        this.saving.set(false);
      },
      error: (e: unknown) => {
        this.saving.set(false);
        this.snack.open(errorText(e), undefined, { duration: 6000 });
      },
    });
  }
}
