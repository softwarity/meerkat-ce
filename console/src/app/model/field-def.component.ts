import { Component, computed, input, model, output } from '@angular/core';
import { type FormValueControl } from '@angular/forms/signals';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatTooltipModule } from '@angular/material/tooltip';
import { UserFieldDef } from '../api.service';
import { FormFieldComponent } from '../shared/form-field.component';

// Whose field it is, which decides the name a service reads: the
// application's travel under their own name when a route picks them, a
// tenant's under tenant: and its members' under member:, always.
export type FieldTravel = 'app' | 'tenant' | 'member';

// One custom field's definition - its key, label, type and, for a choice, the
// list - as one control: bound with [(value)] or [formField] like any input,
// so the list around it only adds, removes and orders.
@Component({
  selector: 'app-field-def',
  imports: [
    FormFieldComponent,
    MatButtonModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatSelectModule,
    MatTooltipModule,
  ],
  template: `
    @let f = value();
    <div class="row">
      <!-- The prefix is the claim the service reads: the name typed here is
           only the end of it. -->
      <app-form-field class="name" i18n-label="@@Name" label="Name" [prefix]="prefix()">
        <input
          matInput
          spellcheck="false"
          placeholder="employeeNumber"
          [value]="f.name"
          (input)="patch({ name: $any($event.target).value })"
        />
      </app-form-field>
      <app-form-field class="label" i18n-label="@@Label" label="Label">
        <input matInput [value]="f.label ?? ''" (input)="patch({ label: $any($event.target).value })" />
      </app-form-field>
      <mat-form-field class="kind">
        <mat-label i18n="@@Type">Type</mat-label>
        <mat-select [value]="f.kind" (selectionChange)="patch({ kind: $event.value })">
          <mat-option value="text" i18n="@@Kind_text">Text</mat-option>
          <mat-option value="number" i18n="@@Kind_number">Number</mat-option>
          <mat-option value="date" i18n="@@Kind_date">Date</mat-option>
          <mat-option value="choice" i18n="@@Kind_choice">Choice</mat-option>
          <mat-option value="multichoice" i18n="@@Kind_multichoice">Multiple choice</mat-option>
          <mat-option value="list" i18n="@@Kind_list">List</mat-option>
          <mat-option value="bool" i18n="@@Kind_bool">Yes / no</mat-option>
        </mat-select>
      </mat-form-field>
      <span class="grow"></span>
      <button
        matIconButton
        (click)="removed.emit()"
        i18n-matTooltip="@@Remove"
        matTooltip="Remove"
        i18n-aria-label="@@Remove"
        aria-label="Remove"
      >
        <mat-icon>close</mat-icon>
      </button>
    </div>

    <!-- Where the service finds it: the name it reads is decided here,
         so it is said here. -->
    @if (f.name.trim(); as name) {
      <p class="sent">
        @switch (travel()) {
          @case ('tenant') {
            <ng-container i18n="@@Field_sent_tenant">
              Sent by every route that forwards the identity: <code>tenant:{{ name }}</code> in a JWT,
              <code>Tenant-{{ name }}</code> in a header.
            </ng-container>
          }
          @case ('member') {
            <ng-container i18n="@@Field_sent_member">
              Sent by every route that forwards the identity: <code>member:{{ name }}</code> in a JWT,
              <code>Member-{{ name }}</code> in a header.
            </ng-container>
          }
          @default {
            <ng-container i18n="@@Field_sent_app">
              Sent only by a route that picks it: <code>{{ name }}</code> in a JWT or a header, unless the
              route renames it.
            </ng-container>
          }
        }
        @if (f.kind === 'multichoice' || f.kind === 'list') {
          <ng-container i18n="@@Field_sent_several">
            Several values: an array in a JWT, one line separated by commas in a header.
          </ng-container>
        }
      </p>
    }

    <!-- The list is what earns the type: it turns a cost centre into
         data instead of three spellings of the same thing. -->
    @if (f.kind === 'choice' || f.kind === 'multichoice') {
      <app-form-field class="choices" i18n-label="@@Choices" label="Choices">
        <input
          matInput
          spellcheck="false"
          placeholder="A100, B200, C300"
          [value]="(f.choices ?? []).join(', ')"
          (input)="setChoices($any($event.target).value)"
        />
      </app-form-field>
    }
  `,
  styles: `
    :host {
      display: block;
      border: 1px solid var(--mat-sys-outline-variant);
      border-radius: 12px;
      padding: 12px 14px 0;
    }
    .grow {
      flex: 1;
    }
    .row {
      display: flex;
      align-items: center;
      gap: 12px;
      flex-wrap: wrap;
    }
    /* Wider than the label: the prefix takes its share of the box. */
    .name {
      width: 280px;
    }
    .label {
      width: 220px;
    }
    .kind {
      width: 190px;
    }
    .choices {
      width: 100%;
    }
    .sent {
      margin: 0 0 12px;
      font-size: 0.8rem;
      color: var(--mat-sys-on-surface-variant);
    }
  `,
})
export class FieldDefComponent implements FormValueControl<UserFieldDef> {
  readonly value = model<UserFieldDef>({ name: '', kind: 'text' });
  readonly travel = input<FieldTravel>('app');
  // Removing is the list's business: the field only asks.
  readonly removed = output<void>();

  protected readonly prefix = computed(() => {
    switch (this.travel()) {
      case 'tenant':
        return 'tenant:';
      case 'member':
        return 'member:';
      default:
        return '';
    }
  });

  protected patch(change: Partial<UserFieldDef>): void {
    this.value.update((f) => ({ ...f, ...change }));
  }

  // Typed as a line rather than as a repeater: a choice list is three or four
  // short values, and a row of inputs to add one at a time is more machinery
  // than the thing it holds.
  protected setChoices(raw: string): void {
    this.patch({ choices: raw.split(',').map((c) => c.trim()).filter(Boolean) });
  }
}
