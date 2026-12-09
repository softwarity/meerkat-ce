import { HttpErrorResponse } from '@angular/common/http';
import { Component, computed, inject, input, linkedSignal, output, signal } from '@angular/core';
import { MatDialog } from '@angular/material/dialog';
import { MatTooltipModule } from '@angular/material/tooltip';
import { FormField, applyEach, form, validate } from '@angular/forms/signals';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { ApiService, Role, RoleMapSave } from '../../api.service';
import { errorText } from '../../shared/http-error';

// Anything a catalogue role name cannot hold becomes a hyphen, runs collapsed.
function catalogueSafe(name: string): string {
  return name.replace(/[^A-Za-z0-9_-]+/g, '-');
}

// What a catalogue role name may hold, as the gateway checks it.
const ROLE_NAME_OK = /^[A-Za-z0-9_-]+$/;

interface MapRow {
  declared: string;
  // A catalogue role name, or '' for "not mapped".
  target: string;
}
interface MapDraft {
  rows: MapRow[];
}

// The roles a route's OpenAPI spec declares, each mapped onto a catalogue role.
//
// The application names its roles the way it likes (ROLE_ADMIN), the catalogue
// holds the estate's, and two applications both saying ROLE_ADMIN do not mean
// the same person. So each declared role points at one catalogue role - one
// that exists, or one created here from its row, named as the integrator
// wants - and Auth forward then sends the declared roles whose catalogue role
// the person holds, under the APPLICATION's names. Nothing declared is
// forwarded until it is mapped.
//
// One explicit Save, unlike the rest of this screen: the mapping is read as a
// whole, and a select should not rewrite it while somebody is still choosing.
@Component({
  selector: 'app-role-map',
  imports: [FormField, MatButtonModule, MatFormFieldModule, MatIconModule, MatInputModule, MatSelectModule, MatTooltipModule],
  template: `
    <p class="hint" i18n="@@Role_map_intro">
      Roles named in the application's spec. Import each into the catalogue, under its own name with the
      arrow or onto another role: Auth forward then sends the ones the person holds, under the application's
      names. A role not imported is never sent.
    </p>

    <div class="rows">
      @for (row of f.rows; track $index; let i = $index) {
        <code class="declared">{{ row.declared().value() }}</code>
        <button
          matIconButton
          type="button"
          [matTooltip]="sameNameTip(i)"
          [attr.aria-label]="sameNameTip(i)"
          [disabled]="!canUseSameName(i)"
          (click)="useSameName(i)"
        >
          <mat-icon>arrow_forward</mat-icon>
        </button>
        <div class="target">
        <mat-form-field subscriptSizing="dynamic">
          <mat-label i18n="@@Role_map_maps_to">Maps to</mat-label>
          <mat-select [formField]="row.target">
            @if (gone(row.target().value()); as g) {
              <mat-option [value]="g">{{ g }}</mat-option>
            }
            @for (r of catalogue(); track r) {
              <mat-option [value]="r">
                {{ r }}
                @if (toCreate().includes(r)) {
                  <span class="new" i18n="@@Role_map_new">new</span>
                }
              </mat-option>
            }
            <mat-option value="" i18n="@@Role_map_not_imported">Not imported</mat-option>
          </mat-select>
        </mat-form-field>
        <button
          matIconButton
          type="button"
          i18n-matTooltip="@@Role_map_create"
          matTooltip="Create a role"
          i18n-aria-label="@@Role_map_create"
          aria-label="Create a role"
          (click)="createFor(i)"
        >
          <mat-icon>add</mat-icon>
        </button>
        </div>
        @if (row.target().errors()[0]?.message; as m) {
          <p class="gone">
            <mat-icon inline>warning</mat-icon>
            {{ m }}
          </p>
        }
      }
    </div>

    @if (!rolesReadable()) {
      <p class="hint" i18n="@@Role_map_catalogue_unreadable">
        The catalogue is not readable with your rights: only new roles can be chosen.
      </p>
    }

    <div class="actions">
      <button matButton="tonal" type="button" [disabled]="saving() || f().invalid()" (click)="save()">
        <ng-container i18n="@@Save">Save</ng-container>
      </button>
      @if (error(); as e) {
        <span class="err">{{ e }}</span>
      } @else if (done()) {
        <span class="ok">
          <mat-icon inline>check_circle</mat-icon>
          <ng-container i18n="@@Role_map_saved">Saved</ng-container>
        </span>
      }
    </div>
  `,
  styles: [
    `
      :host {
        display: block;
      }
      .hint {
        margin: 0 0 16px;
        font-size: 0.82rem;
        line-height: 1.45;
        color: var(--mat-sys-on-surface-variant);
        max-width: 72ch;
      }
      .target {
        display: flex;
        align-items: center;
        gap: 4px;
      }
      .target mat-form-field {
        flex: 1;
        min-width: 0;
      }
      .rows {
        display: grid;
        grid-template-columns: minmax(0, 1fr) auto minmax(0, 1.4fr);
        gap: 8px 8px;
        align-items: center;
      }
      .declared {
        font-family: var(--mk-mono);
        font-size: 0.85rem;
        word-break: break-all;
      }
      .new {
        margin-left: 8px;
        font-size: 0.75rem;
        color: var(--mat-sys-on-surface-variant);
      }
      .gone {
        grid-column: 1 / -1;
        margin: -4px 0 4px;
        font-size: 0.8rem;
        color: var(--mat-sys-error);
      }
      .actions {
        display: flex;
        align-items: center;
        flex-wrap: wrap;
        gap: 12px;
        margin-top: 20px;
      }
      .actions .hint {
        margin: 0;
      }
      .err {
        font-size: 0.85rem;
        color: var(--mat-sys-error);
      }
      .ok {
        font-size: 0.85rem;
        color: var(--mat-sys-on-surface-variant);
      }
    `,
  ],
})
export class RoleMapComponent {
  private readonly api = inject(ApiService);

  readonly routeId = input.required<string>();
  readonly routeName = input.required<string>();
  // Every distinct role the spec declares, and the saved mapping of each.
  readonly declared = input.required<string[]>();
  readonly roleMap = input<Record<string, string> | undefined>(undefined);
  // The catalogue, and whether it could be read at all: an app admin's
  // catalogue is never empty, but a caller without the right to read it gets
  // nothing, and then "existing role" is not a choice anybody can make here.
  readonly roles = input.required<Role[]>();
  readonly rolesReadable = input(true);
  // What the gateway kept, for the screen to mark its operations with.
  readonly saved = output<Record<string, string>>();
  // A role created from a row: the screen's catalogue gains it.
  readonly roleCreated = output<Role>();

  private readonly dialog = inject(MatDialog);
  // The roles created from this drawer since the catalogue was read: offered
  // at once in every row, the parent reads the catalogue again on save.
  private readonly created = signal<string[]>([]);

  // The declared names taken as they are (the arrow of a row) that the
  // catalogue does not hold yet: offered like any role, created by the save.
  private readonly sameName = signal<string[]>([]);

  protected readonly catalogue = computed(() =>
    [...new Set([...this.roles().map((r) => r.name), ...this.created(), ...this.sameName()])].sort((a, b) =>
      a.localeCompare(b),
    ),
  );
  // What the save has to create: a name taken as it is that a row still
  // points at. Choosing something else in the select takes it back.
  protected readonly toCreate = computed(() => {
    const exists = new Set([...this.roles().map((r) => r.name), ...this.created()]);
    const targets = new Set(this.draft().rows.map((r) => r.target));
    return this.sameName().filter((n) => !exists.has(n) && targets.has(n));
  });
  private readonly known = computed(() => new Set(this.catalogue()));

  // Reseeded whenever what it is built from changes: another route, a save
  // that came back. A declared role with no saved mapping starts on the
  // catalogue role of the same name when there is one, unmapped otherwise.
  protected readonly draft = linkedSignal<MapDraft>(() => {
    const map = this.roleMap() ?? {};
    const known = new Set(this.roles().map((r) => r.name));
    return {
      rows: this.declared().map((declared) => ({
        declared,
        target: map[declared] ?? (known.has(declared) ? declared : ''),
      })),
    };
  });

  protected readonly f = form(this.draft, (p) => {
    applyEach(p.rows, (row) => {
      validate(row.target, ({ value }) => {
        const v = value();
        if (!v || !this.rolesReadable() || this.known().has(v)) return [];
        return [{ kind: 'gone', message: $localize`:@@Role_map_target_gone:${v}:ROLE: is no longer in the catalogue: map this role again.` }];
      });
    });
  });

  // A saved target the catalogue no longer has: still offered, so the select
  // shows what was chosen rather than a blank that reads as "not mapped".
  // When the catalogue cannot be read, every saved target is one of those.
  protected gone(target: string): string {
    return target && !this.known().has(target) ? target : '';
  }

  // The mapping a save sends. The names the spec does not declare are kept as
  // they are: given in the route's Role mapping section (a page's own, a role
  // the application uses without declaring it), they are not this screen's to
  // drop, and the save replaces the whole mapping.
  private readonly body = computed<RoleMapSave>(() => {
    const declared = new Set(this.declared());
    const roleMap: Record<string, string> = Object.fromEntries(
      Object.entries(this.roleMap() ?? {}).filter(([app]) => !declared.has(app)),
    );
    for (const row of this.draft().rows) {
      if (row.target) roleMap[row.declared] = row.target;
    }
    const name = this.routeName();
    return { roleMap, create: this.toCreate().map((n) => ({ name: n, tags: name ? [name] : [] })) };
  });

  // The arrow between the two: the application's own name is the role. Ties
  // the row onto the catalogue role of that name, which the save creates when
  // there is none - no dialog, since there is nothing left to decide. A name
  // the catalogue cannot hold (admin:write) has to go through Create a role.
  protected canUseSameName(i: number): boolean {
    const row = this.draft().rows[i];
    return !!row && ROLE_NAME_OK.test(row.declared) && row.target !== row.declared;
  }

  protected sameNameTip(i: number): string {
    const declared = this.draft().rows[i]?.declared ?? '';
    if (!ROLE_NAME_OK.test(declared)) {
      return $localize`:@@Role_map_same_name_refused:A catalogue role name is letters, digits, - and _ only: create a role under another name.`;
    }
    return this.known().has(declared) && !this.sameName().includes(declared)
      ? $localize`:@@Role_map_same_name_existing:Map to the catalogue role of the same name`
      : $localize`:@@Role_map_same_name_create:Use this name: the role is added to the catalogue on save`;
  }

  protected useSameName(i: number): void {
    if (!this.canUseSameName(i)) return;
    const declared = this.draft().rows[i].declared;
    if (!this.known().has(declared)) this.sameName.update((c) => [...c, declared]);
    this.draft.update((d) => ({
      ...d,
      rows: d.rows.map((r, j) => (j === i ? { ...r, target: declared } : r)),
    }));
  }

  // A role created for one row, named as the integrator wants: the route's
  // prefix and its tag are only offered. Created by the dialog itself, so the
  // row ties onto a role that exists, and every other row can pick it too.
  protected async createFor(i: number): Promise<void> {
    const declared = this.draft().rows[i]?.declared ?? '';
    const name = this.routeName();
    const prefix = name ? `${catalogueSafe(name).replace(/^-+|-+$/g, '')}-` : '';
    const { RoleCreateDialogComponent } = await import('./role-create-dialog.component');
    this.dialog
      .open(RoleCreateDialogComponent, { width: '480px', data: { name: prefix, tag: name, declared } })
      .afterClosed()
      .subscribe((role?: Role) => {
        if (!role) return;
        this.created.update((c) => [...c, role.name]);
        this.draft.update((d) => ({
          ...d,
          rows: d.rows.map((r, j) => (j === i ? { ...r, target: role.name } : r)),
        }));
        this.roleCreated.emit(role);
      });
  }

  protected readonly saving = signal(false);
  protected readonly error = signal('');
  // "Saved" holds while the screen still shows what was saved: the next
  // change takes it away rather than leaving a claim the draft no longer backs.
  private readonly savedAs = signal('');
  protected readonly done = computed(() => this.savedAs() === JSON.stringify(this.body().roleMap));

  protected save(): void {
    if (this.f().invalid()) return;
    this.saving.set(true);
    this.error.set('');
    this.savedAs.set('');
    const body = this.body();
    this.api.saveRoleMap(this.routeId(), body).subscribe({
      next: (res) => {
        this.saving.set(false);
        // As the gateway kept it, which is also what the reseeded draft will
        // read once the screen hands the mapping back.
        this.savedAs.set(JSON.stringify(res.roleMap ?? {}));
        // What this save created is in the catalogue now, like a role made
        // from the dialog.
        if (body.create.length) {
          this.created.update((c) => [...c, ...body.create.map((r) => r.name)]);
          this.sameName.set([]);
        }
        this.saved.emit(res.roleMap ?? {});
      },
      error: (e: HttpErrorResponse) => {
        this.saving.set(false);
        this.error.set(
          e.status === 403
            ? $localize`:@@Role_map_forbidden:Creating roles needs the right to write the catalogue. Map onto existing roles, or ask an application admin.`
            : (errorText(e)),
        );
      },
    });
  }
}
