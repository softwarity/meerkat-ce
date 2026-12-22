import { Component, computed, inject, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { MatIconModule } from '@angular/material/icon';
import { MatSidenavModule } from '@angular/material/sidenav';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTableModule } from '@angular/material/table';
import { MatTooltipModule } from '@angular/material/tooltip';
import { MatRippleModule } from '@angular/material/core';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { RowActionsDirective } from '@softwarity/row-actions';
import { ApiService, VaultEntry } from '../api.service';
import { DialogsService } from '../shared/dialogs.service';
import { VaultEntryFormComponent, VaultEntryFormData } from '../shared/vault-entry-form.component';
import { VaultService } from '../shared/vault.service';
import { MeService } from '../me.service';
import { ZonedDatePipe } from '../shared/zoned-date.pipe';
import type { VaultFileDialogComponent, VaultFileDialogData } from './vault-file-dialog.component';
import { LiveChangesService } from '../shared/live-changes.service';
import { errorText, isRefusal } from '../shared/http-error';
import { LoadFailedComponent } from '../shared/load-failed.component';

type Trouble = 'unreadable' | 'empty' | 'expired';
const TROUBLES: Trouble[] = ['unreadable', 'empty', 'expired'];
// How many names a "used by" chip spells out before it says +N.
const SHOWN_USES = 3;

// The vault (VAULT-01/02): every named value the configuration refers to, in
// one place. Secrets are encrypted at rest and never shown again; plain values
// are readable. Both are referenced the same way, by ${name}, so promoting a
// value to a secret never touches what points at it. The "used by" column is
// what tells a live entry from a leftover.
@Component({
  selector: 'app-vault-page',
  imports: [
    MatRippleModule,
    MatButtonModule,
    MatIconModule,
    MatSidenavModule,
    MatTableModule,
    MatTooltipModule,
    LoadingIndicatorComponent,
    LoadFailedComponent,
    RowActionsDirective,
    VaultEntryFormComponent,
   ZonedDatePipe],
  styleUrl: './vault-page.component.scss',
  templateUrl: './vault-page.component.html',
})
export class VaultPageComponent {
  // How a reference is written. Held here because braces and a dollar inside a
  // translated template text are read as syntax, by the compiler then by the
  // message itself.
  protected readonly refSample = '${name}';
  private readonly api = inject(ApiService);
  private readonly vault = inject(VaultService);
  private readonly dialog = inject(MatDialog);
  private readonly dialogs = inject(DialogsService);
  private readonly snack = inject(MatSnackBar);

  protected readonly loading = signal(true);
  protected readonly entries = computed(() => this.vault.entries());
  // A vault that could not be read is not an empty one.
  protected readonly loadError = computed(() => {
    const e = this.vault.failure();
    return e === undefined || isRefusal(e)
      ? ''
      : $localize`:@@Vault_unread:Could not read the vault: ${errorText(e)}:reason:`;
  });
  protected readonly unreadable = computed(() => this.entries().filter((e) => e.unreadable).length);
  // The holes an import leaves (its configuration names what its routes
  // expect, never a value) and the values past their reminder date.
  protected readonly empty = computed(() => this.entries().filter((e) => !e.readOnly && !e.hasValue).length);
  protected readonly expired = computed(() => this.entries().filter((e) => !e.readOnly && e.hasValue && e.expired).length);
  protected readonly zone = inject(MeService).timezone;

  // What an entry wants, if anything: the same tests as the counts above.
  protected issue(e: VaultEntry): Trouble | null {
    if (e.unreadable) return 'unreadable';
    if (e.readOnly) return null;
    if (!e.hasValue) return 'empty';
    if (e.expired) return 'expired';
    return null;
  }

  // A notice line narrows the table to what it counts. Once none is left (the
  // last one filled), the narrowing lapses on its own and the line goes.
  private readonly narrowed = signal<Trouble | null>(null);
  protected readonly filter = computed(() => {
    const f = this.narrowed();
    return f && this.entries().some((e) => this.issue(e) === f) ? f : null;
  });
  protected toggle(kind: Trouble): void {
    this.narrowed.set(this.filter() === kind ? null : kind);
  }

  // The entries that want a hand first, worst first, then the rest in the
  // vault's own order: on a vault of forty names, the three holes are not
  // scattered among them.
  protected readonly shown = computed(() => {
    const f = this.filter();
    const rank = (e: VaultEntry) => TROUBLES.indexOf(this.issue(e) as Trouble) >>> 0;
    const list = f ? this.entries().filter((e) => this.issue(e) === f) : this.entries();
    return [...list].sort((a, b) => rank(a) - rank(b));
  });

  // "Used by", one chip per kind of user: "git location: platform, billing, storefront +2"
  // rather than six chips each saying git location. The full list in the
  // tooltip when some are left out.
  protected uses(e: VaultEntry): { kind: string; text: string; hidden: number; all: string }[] {
    const groups = new Map<string, string[]>();
    for (const u of e.usedBy ?? []) {
      const at = u.indexOf(': ');
      const kind = at < 0 ? u : u.slice(0, at);
      const name = at < 0 ? '' : u.slice(at + 2);
      const names = groups.get(kind) ?? [];
      if (name) names.push(name);
      groups.set(kind, names);
    }
    return [...groups].map(([kind, names]) => {
      const kept = names.slice(0, SHOWN_USES);
      return {
        kind,
        text: names.length ? `${kind}: ${kept.join(', ')}` : kind,
        hidden: names.length - kept.length,
        all: names.join(', '),
      };
    });
  }
  protected readonly columns = ['name', 'kind', 'value', 'usedBy'];

  // The editor lives in a right drawer here (the routes/users pattern), holding
  // the shared form. null = shut; a value carries what the form seeds from.
  protected readonly editor = signal<VaultEntryFormData | null>(null);

  constructor() {
    this.retry();
    // Somebody else's write (CONSOLE-13). Through the SHARED service, which is
    // what every field offering the vault picker reads: an entry created on
    // another screen must not still be missing from the picker two screens
    // away.
    inject(LiveChangesService).on('vault', () => void this.vault.reload());
  }

  protected retry(): void {
    this.loading.set(true);
    void this.vault.reload().then(() => this.loading.set(false));
  }

  // The encrypted vault file: taking the values somewhere else, or bringing
  // them in. An import may fill entries a configuration import left empty, so
  // the table is reloaded after it.
  protected async exportFile(): Promise<void> {
    const { VaultFileDialogComponent: Dialog } = await import('./vault-file-dialog.component');
    this.dialog.open<VaultFileDialogComponent, VaultFileDialogData>(Dialog, {
      data: { mode: 'export' },
      width: '560px',
      restoreFocus: true,
    });
  }

  protected async importFile(): Promise<void> {
    const { VaultFileDialogComponent: Dialog } = await import('./vault-file-dialog.component');
    this.dialog
      .open<VaultFileDialogComponent, VaultFileDialogData>(Dialog, {
        data: { mode: 'import' },
        width: '560px',
        restoreFocus: true,
      })
      .afterClosed()
      .subscribe(() => void this.vault.reload());
  }

  protected create(): void {
    this.editor.set({});
  }

  protected edit(entry: VaultEntry): void {
    this.editor.set({ entry });
  }

  // The form reloads the vault itself; here we just shut the drawer.
  protected onSaved(): void {
    this.editor.set(null);
  }

  protected async remove(entry: VaultEntry): Promise<void> {
    const ok = await this.dialogs.confirm({
      title: $localize`:@@Delete_vault_entry_NAME:Delete "${entry.name}:NAME:"?`,
      confirmLabel: $localize`:@@Delete:Delete`,
      danger: true,
    });
    if (!ok) return;
    this.api.deleteVaultEntry(entry.scope, entry.name).subscribe({
      next: () => void this.vault.reload(),
      error: (err: unknown) => {
        this.snack.open(
          errorText(err),
          undefined,
          { duration: 5000 },
        );
      },
    });
  }
}
