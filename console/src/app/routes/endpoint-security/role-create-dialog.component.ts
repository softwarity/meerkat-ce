import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, inject, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { ApiService, Role } from '../../api.service';
import { errorText } from '../../shared/http-error';

export interface RoleCreateDialogData {
  // What the name starts with: the route's prefix, to be completed.
  name: string;
  // The tag the role is filed under: the route's name.
  tag: string;
  // The role of the application it is created for, said in the title.
  declared: string;
}

// What a session can carry, and so what a catalogue role may be called.
const ROLE_NAME_OK = /^[A-Za-z0-9_-]+$/;

// A catalogue role created from the roles an application declares: named as
// the integrator wants, the route's prefix and tag only offered. Created here,
// at once, so the mapping that follows ties onto a role that exists.
@Component({
  selector: 'app-role-create-dialog',
  imports: [MatButtonModule, MatDialogModule, MatFormFieldModule, MatInputModule],
  styles: [
    `
      mat-form-field {
        width: 100%;
      }
      .err {
        margin: -8px 0 12px;
        font-size: 0.85rem;
        color: var(--mat-sys-error);
      }
    `,
  ],
  template: `
    <h2 mat-dialog-title i18n="@@Role_create_for">A role for {{ data.declared }}</h2>
    <mat-dialog-content>
      <mat-form-field>
        <mat-label i18n="@@Role_name">Role name</mat-label>
        <input
          matInput
          spellcheck="false"
          [value]="name()"
          (input)="name.set($any($event.target).value)"
          (keydown.enter)="create()"
          cdkFocusInitial
        />
      </mat-form-field>
      @if (nameProblem(); as p) {
        <p class="err">{{ p }}</p>
      }
      <mat-form-field>
        <mat-label i18n="@@Description">Description</mat-label>
        <textarea matInput rows="2" [value]="description()" (input)="description.set($any($event.target).value)"></textarea>
      </mat-form-field>
      <mat-form-field>
        <mat-label i18n="@@Tag">Tag</mat-label>
        <input matInput spellcheck="false" [value]="tag()" (input)="tag.set($any($event.target).value)" />
      </mat-form-field>
      @if (error(); as e) {
        <p class="err">{{ e }}</p>
      }
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton mat-dialog-close i18n="@@Cancel">Cancel</button>
      <button matButton="filled" [disabled]="!canCreate() || saving()" (click)="create()" i18n="@@Create">Create</button>
    </mat-dialog-actions>
  `,
})
export class RoleCreateDialogComponent {
  protected readonly data = inject<RoleCreateDialogData>(MAT_DIALOG_DATA);
  private readonly ref = inject(MatDialogRef<RoleCreateDialogComponent, Role>);
  private readonly api = inject(ApiService);

  protected readonly name = signal(this.data.name);
  protected readonly description = signal(`Declared by the application as ${this.data.declared}`);
  protected readonly tag = signal(this.data.tag);
  protected readonly saving = signal(false);
  protected readonly error = signal('');

  protected readonly nameProblem = computed(() => {
    const n = this.name().trim();
    return n && !ROLE_NAME_OK.test(n)
      ? $localize`:@@Role_name_pattern:A role name is letters, digits, - and _ only.`
      : '';
  });
  protected readonly canCreate = computed(() => !!this.name().trim() && !this.nameProblem());

  protected create(): void {
    if (!this.canCreate() || this.saving()) return;
    this.saving.set(true);
    this.error.set('');
    const tag = this.tag().trim();
    this.api
      .createRole({ name: this.name().trim(), description: this.description().trim(), tags: tag ? [tag] : [] })
      .subscribe({
        next: (role) => this.ref.close(role),
        error: (e: HttpErrorResponse) => {
          this.saving.set(false);
          this.error.set(
            e.status === 403
              ? $localize`:@@Role_create_forbidden:Creating roles needs the right to write the catalogue: root or an application admin.`
              : errorText(e),
          );
        },
      });
  }
}
