import { Component, computed, inject, signal } from '@angular/core';
import { CdkDrag, CdkDragDrop, CdkDragHandle, CdkDropList, moveItemInArray } from '@angular/cdk/drag-drop';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatCardModule } from '@angular/material/card';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSelectModule } from '@angular/material/select';
import { MatSidenavModule } from '@angular/material/sidenav';
import { MatSlideToggle, MatSlideToggleChange, MatSlideToggleModule } from '@angular/material/slide-toggle';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { ApiService, MobileEntry, MobileFormat, MobilePortal, Route } from '../api.service';
import { EeLockComponent } from '../shared/ee-lock.component';
import { LiveChangesService } from '../shared/live-changes.service';
import { ModuleDraft, ModuleEditorComponent, ModuleFormData } from '../portal/module-editor.component';
import { SvgIconComponent } from '../portal/svg-icon.component';
import { errorText } from '../shared/http-error';
import { MeService } from '../me.service';
import { TestAddressService } from '../shared/test-address.service';
import { ZonedDatePipe } from '../shared/zoned-date.pipe';

// Where the documentation explains the phone test mode, in one place.
export const TEST_MODE_DOC = 'https://meerkat.softwarity.dev/docs/mobile/test-mode';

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
    LoadingIndicatorComponent,
    MatButtonModule,
    MatButtonToggleModule,
    MatCardModule,
    MatFormFieldModule,
    MatIconModule,
    MatProgressBarModule,
    MatSelectModule,
    MatSidenavModule,
    MatSlideToggleModule,
    MatTooltipModule,
    ModuleEditorComponent,
    SvgIconComponent,
    ZonedDatePipe,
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

  protected readonly testing = signal(false);

  // The phone test address (MOBILE-08): the shell's state, so the banner and
  // this section say the same thing. Hidden when it cannot be read.
  protected readonly testMode = inject(TestAddressService);
  protected readonly zone = inject(MeService).timezone;
  protected readonly testModeDoc = TEST_MODE_DOC;
  // The duration chosen, until one is: the gateway's default.
  private readonly chosen = signal<number | null>(null);
  protected readonly minutes = computed(() => this.chosen() ?? this.testMode.state()?.defaultMinutes ?? 60);
  // Opening waits for the tunnel, closing for its end: one at a time.
  protected readonly testBusy = signal(false);
  // The gateway's sentence when it refused, under the switch until the next try.
  protected readonly testError = signal('');

  // The preview: the application's name, logo and colours as the app shows
  // them, light or dark, and whether the app offers to approve sign-ins.
  protected readonly appName = signal('');
  protected readonly logo = signal('');
  private readonly tints = signal<{ light: string; dark: string }>({ light: '', dark: '' });
  protected readonly dark = signal(false);
  protected readonly tint = computed(() => (this.dark() ? this.tints().dark || this.tints().light : this.tints().light));
  protected readonly approval = signal(false);
  // No logo: the app draws the application's initials on its colour.
  protected readonly initials = computed(() =>
    (this.appName() || 'Meerkat')
      .split(/\s+/)
      .filter(Boolean)
      .slice(0, 2)
      .map((w) => w[0].toUpperCase())
      .join(''),
  );
  // The switches the app's menu offers, from the applications of the menu,
  // as the gateway works them out for a person who may open them all.
  private readonly apps = computed(() => {
    const ids = new Set(this.shown().filter((e) => !e.disabled).map((e) => e.routeId));
    return this.uiRoutes().filter((r) => ids.has(r.id) && r.enabled !== false);
  });
  protected readonly schemeOffered = computed(() =>
    this.apps().some((r) => r.ui?.scheme?.select && r.ui.scheme.mechanism !== 'none'),
  );
  protected readonly languages = computed(() => {
    const seen = new Map<string, string>();
    for (const r of this.apps()) {
      for (const code of r.locales?.speaks ?? []) {
        if (code.trim() && !seen.has(code.toLowerCase())) seen.set(code.toLowerCase(), code.trim());
      }
    }
    return [...seen.values()];
  });
  // Their names, as the app's language menu lists them.
  protected readonly languageNames = computed(() => {
    let names: Intl.DisplayNames | null = null;
    try {
      names = new Intl.DisplayNames(['en'], { type: 'language' });
    } catch {
      names = null;
    }
    return this.languages().map((code) => names?.of(code) ?? code).join(', ');
  });
  // The entries the app shows: a tablet whose menu is off gets the phone's,
  // and a removed route's entry is skipped there.
  protected readonly shown = computed(() => {
    const p = this.portal();
    const f = this.format() === 'tablet' && !p.tablet.enabled ? p.phone : this.current();
    return (f.entries ?? []).filter((e) => !this.routeGone(e.routeId));
  });

  constructor() {
    this.load();
    this.loadRoutes();
    this.loadPreview();
    this.testMode.read();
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
        this.loading.set(false);
      },
      error: (err: unknown) => {
        this.unavailable.set(this.message(err));
        this.loading.set(false);
      },
    });
  }

  // Best effort: the preview falls back on the console's own colours.
  private loadPreview(): void {
    this.api.branding().subscribe({
      next: (b) => {
        this.appName.set(b.appName ?? '');
        this.logo.set(b.logo ?? '');
      },
      error: () => {},
    });
    this.api.listThemes().subscribe({
      next: (ts) => {
        const t = ts.find((x) => x.active);
        this.tints.set({ light: t?.colors?.primary ?? t?.light?.['primary'] ?? '', dark: t?.dark?.['primary'] ?? '' });
      },
      error: () => {},
    });
    this.api.settings().subscribe({ next: (s) => this.approval.set(!!s.mfaPhoneApproval), error: () => {} });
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

  protected durationLabel(m: number): string {
    if (m < 60) return $localize`:@@MobileTest_minutes:${m}:COUNT: min`;
    const h = Math.floor(m / 60);
    const rest = m % 60;
    return rest
      ? $localize`:@@MobileTest_hours_minutes:${h}:HOURS: h ${rest}:MINUTES: min`
      : $localize`:@@MobileTest_hours:${h}:COUNT: h`;
  }

  protected chooseMinutes(m: number): void {
    this.chosen.set(m);
  }

  // On opens the address for the duration chosen, off closes it. A refusal
  // puts the switch back and says why, in the gateway's words.
  protected toggleTestMode(ev: MatSlideToggleChange): void {
    if (this.testBusy()) return;
    this.testBusy.set(true);
    this.testError.set('');
    const call = ev.checked ? this.testMode.openFor(this.minutes()) : this.testMode.close();
    call.subscribe({
      next: () => this.testBusy.set(false),
      error: (err: unknown) => {
        this.testBusy.set(false);
        this.putBack(ev.source);
        this.testError.set(this.message(err));
      },
    });
  }

  private putBack(toggle: MatSlideToggle): void {
    toggle.checked = this.testMode.open();
  }

  protected copyAddress(address: string): void {
    void navigator.clipboard?.writeText(address);
    this.snack.open($localize`:@@Copied:Copied`, undefined, { duration: 1500 });
  }

  private message(err: unknown): string {
    return errorText(err);
  }
}
