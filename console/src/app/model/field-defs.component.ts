import { Component, input, model } from '@angular/core';
import { type FormValueControl } from '@angular/forms/signals';
import { MatButtonModule } from '@angular/material/button';
import { MatIconModule } from '@angular/material/icon';
import { UserFieldDef, UserFieldKind } from '../api.service';
import { FieldDefComponent, FieldTravel } from './field-def.component';

// One list of field definitions, edited in place: the application's (accounts,
// tenants), a tenant's own or its members'. The same kinds and the same rules
// everywhere, so one control per field (app-field-def) - this list adds and
// removes them, and the page around it says whose list it is and saves it.
@Component({
  selector: 'app-field-defs',
  imports: [FieldDefComponent, MatButtonModule, MatIconModule],
  template: `
    @for (f of value(); track $index) {
      <app-field-def
        [travel]="travel()"
        [value]="f"
        (valueChange)="replace($index, $event)"
        (removed)="remove($index)"
      />
    } @empty {
      <p class="empty" i18n="@@No_field_yet">
        No field yet.
      </p>
    }
    <button matButton (click)="add()">
      <mat-icon>add</mat-icon>
      <ng-container i18n="@@Add_a_field">Add a field</ng-container>
    </button>
  `,
  styles: `
    :host {
      display: block;
    }
    app-field-def {
      margin-bottom: 12px;
    }
    .empty {
      color: var(--mat-sys-on-surface-variant);
      font-size: 0.85rem;
      margin: 16px 0;
    }
  `,
})
export class FieldDefsComponent implements FormValueControl<UserFieldDef[]> {
  readonly value = model<UserFieldDef[]>([]);
  readonly travel = input<FieldTravel>('app');

  protected add(): void {
    this.value.update((l) => [...l, { name: '', kind: 'text' as UserFieldKind }]);
  }

  protected remove(i: number): void {
    this.value.update((l) => l.filter((_, n) => n !== i));
  }

  protected replace(i: number, f: UserFieldDef): void {
    this.value.update((l) => l.map((x, n) => (n === i ? f : x)));
  }
}
