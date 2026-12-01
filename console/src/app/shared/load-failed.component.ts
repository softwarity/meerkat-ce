import { Component, input, output } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatIconModule } from '@angular/material/icon';

// What a screen shows where its list would be when the list could not be
// read: one line saying so, and a way to ask again. Without it a failed read
// draws the empty state, and "No token yet" is a lie the operator acts on.
//
// The caller writes the sentence (`Could not read the tokens: <reason>`, the
// reason from errorText) and keeps a 403 out of it: a list a reader is not
// allowed to see is their perimeter, not a fault (see isRefusal).
@Component({
  selector: 'app-load-failed',
  imports: [MatButtonModule, MatIconModule],
  template: `
    <p class="load-failed" role="alert">
      <mat-icon>error</mat-icon>
      <span class="text">{{ message() }}</span>
      <button matButton type="button" (click)="retry.emit()" i18n="@@Retry">Retry</button>
    </p>
  `,
  styles: [
    `
      :host {
        display: block;
      }
      .load-failed {
        display: flex;
        align-items: center;
        gap: 8px;
        margin: 0 0 12px;
        color: var(--mat-sys-error);
      }
      .text {
        flex: 1 1 auto;
        min-width: 0;
      }
    `,
  ],
})
export class LoadFailedComponent {
  readonly message = input.required<string>();
  readonly retry = output<void>();
}
