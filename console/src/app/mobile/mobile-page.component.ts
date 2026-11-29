import { Component, computed, inject, signal } from '@angular/core';
import { form, FormField, validate } from '@angular/forms/signals';
import { CdkDrag, CdkDragDrop, CdkDragHandle, CdkDropList, moveItemInArray } from '@angular/cdk/drag-drop';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatCardModule } from '@angular/material/card';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatSidenavModule } from '@angular/material/sidenav';
import { MatSlideToggleModule } from '@angular/material/slide-toggle';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { ApiService, MobileEntry, MobileFormat, MobilePortal, Route } from '../api.service';
import { EeLockComponent } from '../shared/ee-lock.component';
import { FormFieldComponent } from '../shared/form-field.component';
import { LiveChangesService } from '../shared/live-changes.service';
import { ModuleDraft, ModuleEditorComponent, ModuleFormData } from '../portal/module-editor.component';
import { SvgIconComponent } from '../portal/svg-icon.component';

type FormatName = 'phone' | 'tablet';

// The mobile portal (MOBILE-03): the menu of the companion app, one list for
// phones and one for tablets. An entry is a page - a UI route, whose access
// decides who sees it, and a path inside it - so a tablet may open a richer
// page, another application, or the phone's own list when its format is off.
//
// Each change is saved at once, like the web portal: there is no draft to
// lose, and a refusal puts the list back as it was.
@Component({
  selector: 'app-mobile-page',
  imports: [
    CdkDrag,
    CdkDragHandle,
    CdkDropList,
    EeLockComponent,
    FormField,
    FormFieldComponent,
    LoadingIndicatorComponent,
    MatButtonModule,
    MatButtonToggleModule,
    MatCardModule,
    MatIconModule,
    MatInputModule,
    MatSidenavModule,
    MatSlideToggleModule,
    MatTooltipModule,
    ModuleEditorComponent,
    SvgIconComponent,
  ],
  templateUrl: './mobile-page.component.html',
  styleUrl: './mobile-page.component.scss',
})
export class MobilePageComponent {
  private readonly api = inject(ApiService);
  private readonly snack = inject(MatSnackBar);

  protected readonly loading = signal(true);
  // Why nothing can be shown: the community image, mostly.
  protected readonly unavailable = signal('');
  protected readonly portal = signal<MobilePortal>({ phone: { enabled: false }, tablet: { enabled: false } });
  protected readonly format = signal<FormatName>('phone');
  protected readonly uiRoutes = signal<Route[]>([]);

  protected readonly current = computed<MobileFormat>(() => this.portal()[this.format()]);
  protected readonly entries = computed<MobileEntry[]>(() => this.current().entries ?? []);

  // The drawer: the entry being edited (its index, or null for a new one).
  protected readonly editing = signal<ModuleFormData | null>(null);
  protected readonly editorKey = signal(0);
  private editingIndex: number | null = null;

  protected readonly noRoutes = $localize`:@@Portal_no_ui_routes:No UI route yet: create one first.`;

  // The push relay's address, typed here and saved with the menus.
  protected readonly relay = signal({ address: '' });
  protected readonly relayForm = form(this.relay, (p) => {
    validate(p.address, ({ value }) =>
      value().trim() && !/^https:\/\/[^\s/?#]+\/?$/.test(value().trim())
        ? [{ kind: 'https', message: $localize`:@@Mobile_relay_https:An https address alone, like https://push.example.com` }]
        : [],
    );
  });
  protected readonly relayChanged = computed(
    () => this.relay().address.trim().replace(/\/+$/, '') !== (this.portal().relay ?? ''),
  );
  protected readonly testing = signal(false);

  constructor() {
    this.load();
    this.loadRoutes();
    // Another administrator changed the menus, or a route moved: read again,
    // never on a timer.
    const live = inject(LiveChangesService);
    live.on('mobile', (change) => live.offer(change, () => this.load()));
    live.on('route', () => this.loadRoutes());
  }

  // The UI routes a menu entry may name. Refused to an application admin
  // (only an infra admin lists the routes): none to place, as on Portal.
  private loadRoutes(): void {
    this.api.listRoutes().subscribe({
      next: (rs) => this.uiRoutes.set(rs.filter((r) => r.isUi)),
      error: () => this.uiRoutes.set([]),
    });
  }

  private load(): void {
    this.api.mobilePortal().subscribe({
      next: (p) => {
        this.portal.set(p);
        this.relay.set({ address: p.relay ?? '' });
        this.loading.set(false);
      },
      error: (err: unknown) => {
        this.unavailable.set(this.message(err));
        this.loading.set(false);
      },
    });
  }

  protected setFormat(f: FormatName): void {
    if (f) this.format.set(f);
  }

  protected setEnabled(on: boolean): void {
    this.update((f) => ({ ...f, enabled: on }));
  }

  protected routeName(id: string): string {
    return this.uiRoutes().find((r) => r.id === id)?.name ?? '';
  }

  protected routeGone(id: string): boolean {
    return this.uiRoutes().length > 0 && !this.uiRoutes().some((r) => r.id === id);
  }

  protected routeOff(id: string): boolean {
    return this.uiRoutes().find((r) => r.id === id)?.enabled === false;
  }

  protected label(e: MobileEntry): string {
    return e.label || this.routeName(e.routeId) || e.routeId;
  }

  protected add(): void {
    this.open(null);
  }

  protected edit(i: number): void {
    this.open(i);
  }

  protected drop(ev: CdkDragDrop<MobileEntry[]>): void {
    if (ev.previousIndex === ev.currentIndex) return;
    this.update((f) => {
      const entries = [...(f.entries ?? [])];
      moveItemInArray(entries, ev.previousIndex, ev.currentIndex);
      return { ...f, entries };
    });
  }

  protected onSaved(m: ModuleDraft): void {
    const entry: MobileEntry = {
      routeId: m.routeId,
      ...(m.path ? { path: m.path } : {}),
      ...(m.label ? { label: m.label } : {}),
      ...(m.icon ? { icon: m.icon } : {}),
      ...(m.disabled ? { disabled: true } : {}),
    };
    const i = this.editingIndex;
    this.update((f) => {
      const entries = [...(f.entries ?? [])];
      if (i === null) entries.push(entry);
      else entries[i] = entry;
      return { ...f, entries };
    });
    this.onClosed();
  }

  protected onMove(delta: -1 | 1): void {
    const i = this.editingIndex;
    if (i === null) return;
    const to = i + delta;
    this.update((f) => {
      const entries = [...(f.entries ?? [])];
      moveItemInArray(entries, i, to);
      return { ...f, entries };
    });
    this.editingIndex = to;
    this.editing.update((d) => (d ? { ...d, canUp: to > 0, canDown: to < this.entries().length - 1 } : d));
  }

  protected onToggleDisabled(off: boolean): void {
    const i = this.editingIndex;
    if (i === null) return;
    this.update((f) => {
      const entries = [...(f.entries ?? [])];
      entries[i] = { ...entries[i], disabled: off || undefined };
      return { ...f, entries };
    });
  }

  protected onDelete(): void {
    const i = this.editingIndex;
    if (i === null) return;
    this.update((f) => ({ ...f, entries: (f.entries ?? []).filter((_, j) => j !== i) }));
    this.onClosed();
  }

  protected onClosed(): void {
    this.editing.set(null);
    this.editingIndex = null;
  }

  private open(i: number | null): void {
    const e = i === null ? null : this.entries()[i];
    this.editingIndex = i;
    this.editorKey.update((k) => k + 1);
    this.editing.set({
      title: e ? this.label(e) : $localize`:@@Mobile_new_entry:New entry`,
      module: {
        routeId: e?.routeId ?? '',
        icon: e?.icon ?? '',
        label: e?.label ?? '',
        description: '',
        disabled: !!e?.disabled,
        room: true,
        path: e?.path ?? '',
      },
      routes: this.uiRoutes(),
      kind: 'module',
      bar: true,
      existing: e !== null,
      canUp: i !== null && i > 0,
      canDown: i !== null && i < this.entries().length - 1,
      horizontal: false,
      parents: [],
      under: null,
      mobile: true,
    });
  }

  // Applies a change to the format on screen and saves the whole portal; a
  // refusal puts back what was there and says why.
  private update(change: (f: MobileFormat) => MobileFormat): void {
    const before = this.portal();
    const name = this.format();
    const next: MobilePortal = { ...before, [name]: change(before[name]) };
    this.portal.set(next);
    this.api.setMobilePortal(next).subscribe({
      next: (saved) => this.portal.set(saved),
      error: (err: unknown) => {
        this.portal.set(before);
        this.snack.open(this.message(err), undefined, { duration: 5000 });
      },
    });
  }

  protected saveRelay(): void {
    if (!this.relayChanged() || this.relayForm().invalid()) return;
    const before = this.portal();
    const next: MobilePortal = { ...before, relay: this.relay().address.trim() };
    this.api.setMobilePortal(next).subscribe({
      next: (saved) => {
        this.portal.set(saved);
        this.relay.set({ address: saved.relay ?? '' });
        this.snack.open($localize`:@@Mobile_relay_saved:Push relay saved`, undefined, { duration: 2500 });
      },
      error: (err: unknown) => this.snack.open(this.message(err), undefined, { duration: 5000 }),
    });
  }

  // A test notification to the caller's own phones: what the relay said.
  protected test(): void {
    if (this.testing()) return;
    this.testing.set(true);
    this.api.testMobilePush().subscribe({
      next: (t) => {
        this.testing.set(false);
        const accepted = t.results.filter((r) => r.status === 'accepted').length;
        const other = t.results.find((r) => r.status !== 'accepted');
        const said = other ? ` ${other.name || other.device}: ${other.status}${other.code ? ` (${other.code})` : ''}` : '';
        this.snack.open(
          $localize`:@@Mobile_test_sent:Test sent to ${t.devices}:COUNT: devices, ${accepted}:ACCEPTED: accepted by the push relay.` + said,
          undefined,
          { duration: 8000 },
        );
      },
      error: (err: unknown) => {
        this.testing.set(false);
        this.snack.open(this.message(err), undefined, { duration: 6000 });
      },
    });
  }

  private message(err: unknown): string {
    const e = err as { error?: { error?: string } };
    return typeof e?.error?.error === 'string' ? e.error.error : $localize`:@@Request_failed:Request failed`;
  }
}
