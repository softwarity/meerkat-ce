import { Component, effect, ElementRef, inject, input, signal, untracked, viewChild } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { ApiService, OtherEmail } from '../api.service';
import { errorText, isRefusal } from '../shared/http-error';
import { LoadFailedComponent } from '../shared/load-failed.component';

// The OTHER addresses of an account, under its own on the account's form: what
// the person is also known by at the authorities they sign in through (a
// private address at GitHub, a second one in the company directory), when
// that is not the address their mail goes to.
//
// They only RECOGNISE. An arrival through an authority that vouches for one of
// them names this account instead of opening a new one. One the person
// confirmed enters with no further proof; one typed here has been confirmed
// by nobody, so it says so, is mailed a confirmation the person answers signed
// in, and until then the account still proves it is theirs on arrival. No
// other mail is ever sent to them.
//
// One line per address, the + at the end of Email adding a line. Saved as
// they are typed: one write carries the whole list, so there is no Save
// button to forget and nothing half applied.
@Component({
  selector: 'app-other-emails',
  imports: [LoadFailedComponent, MatButtonModule, MatFormFieldModule, MatIconModule, MatInputModule, MatTooltipModule],
  template: `
    @if (loadError()) {
      <app-load-failed [message]="loadError()" (retry)="load(userId())" />
    } @else {
      @for (e of emails(); track e.email) {
        <mat-form-field class="wide" subscriptSizing="dynamic">
          <mat-label i18n="@@Other_address">Other address</mat-label>
          <textarea matInput rows="1" readonly [value]="e.email"></textarea>
          @if (!e.confirmed) {<mat-hint i18n="@@Other_address_unconfirmed">Not confirmed by the person yet</mat-hint>}
          <button
            matSuffix
            matIconButton
            type="button"
            [disabled]="saving()"
            (click)="remove(e.email)"
            i18n-matTooltip="@@Remove_this_address"
            matTooltip="Remove this address"
            i18n-aria-label="@@Remove_this_address"
            aria-label="Remove this address"
          >
            <mat-icon>close</mat-icon>
          </button>
        </mat-form-field>
      }
      @if (adding()) {
        <mat-form-field class="wide" subscriptSizing="dynamic">
          <mat-label i18n="@@Other_address">Other address</mat-label>
          <textarea
            #fresh
            matInput
            rows="1"
            spellcheck="false"
            autocapitalize="off"
            autocorrect="off"
            placeholder="name@example.com"
            [disabled]="saving()"
            (keydown.enter)="$event.preventDefault(); commit(fresh.value)"
            (keydown.escape)="adding.set(false)"
            (blur)="commit(fresh.value)"
          ></textarea>
          <mat-hint i18n="@@Other_address_hint">Recognises the person at sign-in through an authority. Enter to add.</mat-hint>
          <button
            matSuffix
            matIconButton
            type="button"
            (mousedown)="$event.preventDefault()"
            (click)="adding.set(false)"
            i18n-matTooltip="@@Cancel"
            matTooltip="Cancel"
            i18n-aria-label="@@Cancel"
            aria-label="Cancel"
          >
            <mat-icon>close</mat-icon>
          </button>
        </mat-form-field>
      }
    }
  `,
  styles: `
    :host {
      display: block;
    }
    .wide {
      width: 100%;
      margin-bottom: 12px;
    }
    textarea {
      resize: none;
    }
  `,
})
export class OtherEmailsComponent {
  readonly userId = input.required<string>();

  private readonly api = inject(ApiService);
  private readonly snack = inject(MatSnackBar);
  protected readonly emails = signal<OtherEmail[]>([]);
  protected readonly saving = signal(false);
  protected readonly loadError = signal('');
  // The empty line the + opens, until an address is typed in it or it is
  // closed.
  protected readonly adding = signal(false);
  private readonly fresh = viewChild<ElementRef<HTMLTextAreaElement>>('fresh');

  constructor() {
    effect(() => {
      const userId = this.userId();
      untracked(() => {
        this.adding.set(false);
        this.load(userId);
      });
    });
    // The line just opened takes the cursor: the + was pressed to type in it.
    effect(() => this.fresh()?.nativeElement.focus());
  }

  // Opens the line that takes one more address: what the + beside Email does.
  startAdding(): void {
    this.adding.set(true);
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

  // The line is left: an address typed in it is added, an empty one closes.
  protected commit(typed: string): void {
    if (!this.adding() || this.saving()) return;
    const value = typed.trim().toLowerCase();
    if (!value) {
      this.adding.set(false);
      return;
    }
    if (this.emails().some((e) => e.email === value)) {
      this.adding.set(false);
      return;
    }
    this.save([...this.emails().map((e) => e.email), value], true);
  }

  protected remove(email: string): void {
    this.save(this.emails().filter((e) => e.email !== email).map((e) => e.email), false);
  }

  // The answer is the list as stored (lower-cased, sorted, each with its
  // state): shown as it is. A refusal names the address and why, the list on
  // screen stays what it was, and a line being typed stays open to correct.
  private save(next: string[], fromLine: boolean): void {
    this.saving.set(true);
    this.api.setUserEmails(this.userId(), next).subscribe({
      next: (saved) => {
        this.emails.set(saved);
        this.saving.set(false);
        if (fromLine) this.adding.set(false);
      },
      error: (e: unknown) => {
        this.saving.set(false);
        this.snack.open(errorText(e), undefined, { duration: 6000 });
      },
    });
  }
}
