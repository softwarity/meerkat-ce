import { NgTemplateOutlet } from '@angular/common';
import { HttpErrorResponse, httpResource, HttpResourceRef } from '@angular/common/http';
import { Component, computed, DestroyRef, inject, input, linkedSignal, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MAT_DIALOG_DATA, MatDialog, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { MatTabsModule } from '@angular/material/tabs';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatMenuModule } from '@angular/material/menu';
import { MatSelectModule } from '@angular/material/select';
import { MatSidenavModule } from '@angular/material/sidenav';
import { MatSlideToggleModule } from '@angular/material/slide-toggle';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { LiveTopic, LivewireClient } from '@softwarity/livewire';
import { DateTime } from 'luxon';
import { firstValueFrom, Observable } from 'rxjs';
import {
  AcmeAuthority,
  ApiService,
  CertConflict,
  Certificate,
  CertPlacement,
  CertManagerView,
  DoorView,
  Edition,
  TlsSettings,
  TlsState,
} from '../../api.service';
import { DialogsService } from '../../shared/dialogs.service';
import { covers, coversOne, onlyAmong } from './cert-names';
import { FormFieldComponent } from '../../shared/form-field.component';
import { LiveChangesService } from '../../shared/live-changes.service';
import { TrustedAuthoritiesComponent } from './trusted-authorities.component';
import { InternalHelpComponent } from './internal-help.component';
import { DoorNamesComponent } from './door-names.component';
import { SnippetComponent } from '../../shared/snippet.component';
import { zoned } from '../../shared/zoned-date.pipe';
import { AuthoritiesPanelComponent } from './authorities-panel.component';
import { MeService } from '../../me.service';
import { EeLockComponent } from '../../shared/ee-lock.component';
import type {
  CertificateDialogComponent,
  CertificateDialogData,
  CertificateDialogResult,
  CertificateDoor,
} from './certificate-dialog.component';
import { FileButtonComponent, FileDropDirective } from '../../shared/file-pick';
import { errorText, isRefusal } from '../../shared/http-error';
import { LoadFailedComponent } from '../../shared/load-failed.component';
import { saveText } from '../../shared/save-text';

// A pool, then a placement.
//
// Plane by plane (SSL-14): each plane adds its certificates from its own
// menu and deletes them from its own rows - no pool to drag from. A
// certificate's names are its own, read from the material, and a wildcard or
// a certificate carrying several names serves every one of them. A
// certificate placed on a plane is what opens that plane's HTTPS door, and
// taking it off is what closes it: there is no switch to disagree with.
export type Plane = 'console' | 'app' | 'internal';

const TAB_KEY = 'meerkat.tls.tab';

function readTab(): number {
  try {
    const v = Number(localStorage.getItem(TAB_KEY) ?? '0');
    return Number.isInteger(v) && v >= 0 && v < 4 ? v : 0;
  } catch {
    return 0;
  }
}

type Os = 'macos' | 'linux' | 'windows';

@Component({
  selector: 'app-tls-page',
  imports: [
    InternalHelpComponent,
    DoorNamesComponent,
    MatTabsModule,
    TrustedAuthoritiesComponent,
    NgTemplateOutlet,
    MatButtonModule,
    MatButtonToggleModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatMenuModule,
    MatSelectModule,
    MatSidenavModule,
    MatSlideToggleModule,
    MatTooltipModule,
    LoadingIndicatorComponent,
    LoadFailedComponent,
    FormFieldComponent,
    SnippetComponent,
    AuthoritiesPanelComponent,
    EeLockComponent,
  ],
  styleUrl: './tls-page.component.scss',
  templateUrl: './tls-page.component.html',
})
export class TlsPageComponent {
  private readonly api = inject(ApiService);
  private readonly snack = inject(MatSnackBar);
  private readonly dialog = inject(MatDialog);
  private readonly dialogs = inject(DialogsService);
  private readonly zone = inject(MeService).timezone;

  protected readonly loading = signal(true);
  // The settings or the certificates could not be read: said instead of a
  // page whose planes would look bare.
  protected readonly loadError = signal('');
  protected readonly saving = signal(false);
  protected readonly certificates = signal<Certificate[]>([]);
  protected readonly tls = signal<TlsSettings | null>(null);

  // ACME is Enterprise (SSL-05): on the community image the button is locked
  // and no Ask entry is offered.
  protected readonly enterprise = inject(MeService).enterprise;
  protected readonly acmeTip = $localize`:@@Acme_tooltip:Authorities (Let's Encrypt, ZeroSSL, your own) that issue and renew certificates automatically. Each one set up here is offered in Add certificate.`;

  // The ACME authorities set up: one Ask entry each in Add certificate.
  protected readonly authorities = signal<AcmeAuthority[]>([]);
  // Which providers do not issue for a name only this network knows.
  private readonly publicProviders = new Set(['letsencrypt', 'letsencrypt-staging', 'zerossl', 'google']);

  protected readonly state = computed(() => this.tls()?.state);
  protected readonly problems = computed(() => this.tls()?.state.problems ?? []);

  protected readonly planes: Plane[] = ['console', 'app', 'internal'];
  protected readonly onConsole = computed(() => this.certificates().filter((c) => c.console));
  protected readonly onApp = computed(() => this.certificates().filter((c) => c.app));
  protected readonly onInternal = computed(() => this.certificates().filter((c) => c.internal));

  // A plane asked for in the address (?plane=app): a link that sends the
  // reader to one tab, such as the OIDC / JWT drawer's "declare a public
  // name". Bound by the router (withComponentInputBinding).
  readonly plane = input<string>();

  // The tab asked for, else the one last looked at, kept for the next visit.
  protected readonly tab = linkedSignal(() => {
    const asked = this.planes.indexOf(this.plane() as Plane);
    return asked >= 0 ? asked : readTab();
  });

  protected setTab(i: number): void {
    this.tab.set(i);
    try {
      localStorage.setItem(TAB_KEY, String(i));
    } catch {
      // A private window: the first tab next time, nothing else.
    }
  }

  protected on(plane: Plane): Certificate[] {
    return plane === 'console' ? this.onConsole() : plane === 'app' ? this.onApp() : this.onInternal();
  }

  // The names the services behind the gateway call it by, as its runtime says
  // (a Kubernetes Service in its four forms, a Swarm or compose service), the
  // advertised one first: what a certificate on the internal plane must carry
  // one of.
  protected readonly edition = httpResource<Edition>(() => '/api/edition');
  // Whether the gateway may ask cert-manager for a plane's certificate - the
  // internal plane's (SSL-13), the console's or the application's hop from a
  // proxy in front (SSL-14) - and why not: another runtime, a chart that did
  // not grant it, a plane serving its public names itself.
  protected readonly certManager: Record<Plane, HttpResourceRef<CertManagerView | undefined>> = {
    internal: httpResource<CertManagerView>(() => '/api/certificates/cert-manager?plane=internal'),
    console: httpResource<CertManagerView>(() => '/api/certificates/cert-manager?plane=console'),
    app: httpResource<CertManagerView>(() => '/api/certificates/cert-manager?plane=app'),
  };
  // Why the entry is greyed: the gateway's own reason, or that it is still
  // asked, or that asking failed - never greyed with nothing said.
  protected certManagerReady(plane: Plane): boolean {
    const r = this.certManager[plane];
    return !r.isLoading() && !!r.value()?.available;
  }

  protected reloadCertManager(plane: Plane): void {
    this.certManager[plane].reload();
  }

  protected certManagerWhy(plane: Plane): string {
    const r = this.certManager[plane];
    if (r.isLoading()) return $localize`:@@Cert_manager_looking:Looking for cert-manager...`;
    const err = r.error();
    if (err) return $localize`:@@Cert_manager_unknown:Could not check for cert-manager: ${errorText(err)}:error:`;
    const v = r.value();
    return v && !v.available ? (v.why ?? '') : '';
  }
  protected readonly internalNames = computed(() => this.edition.value()?.internalNames ?? []);
  // Whether a door takes c. The internal one only a certificate carrying one
  // of its names; the console and the application never one carrying ONLY
  // them - those names reach the internal plane's ports, nothing else.
  // Unknown names, nothing to hold it to.
  // Behind a proxy, the console and the application take a certificate for
  // their runtime names, which on Swarm and compose are the internal plane's
  // too (SSL-14).
  protected fits(c: Certificate, plane: Plane): boolean {
    const names = this.internalNames();
    if (!names.length) return true;
    if (plane !== 'internal' && this.door(plane).proxied) return true;
    return plane === 'internal' ? coversOne(this.namesOf(c), names) : !onlyAmong(this.namesOf(c), names);
  }


  // Whether a certificate served there answers for the name n.
  protected internalCovers(n: string): boolean {
    return this.onInternal().some((c) => !c.pending && covers(this.namesOf(c), n));
  }

  protected readonly internalUncovered = computed(() => {
    const list = this.onInternal().filter((c) => !c.pending);
    const names = this.internalNames();
    return !!names.length && list.length > 0 && !list.some((c) => coversOne(this.namesOf(c), names));
  });

  // The name this console is reached by: what a first certificate is most
  // often for, and what the commands of the help drawer start with.
  protected readonly here = location.hostname;

  constructor() {
    this.load();
    this.loadAuthorities();
    // An authority answered - a certificate issued, a request refused - and
    // the pool is read again. Heard on the live channel, not asked for every
    // few seconds while a request is out.
    //
    // The doors with them: a certificate cert-manager writes after the click
    // opens HTTPS on its own, and the lock has to say so (2026-10-15).
    new LiveTopic(inject(LivewireClient), 'certificates')
      .open(null)
      .pipe(takeUntilDestroyed(inject(DestroyRef)))
      .subscribe(() => {
        this.loadCertificates();
        this.reloadState();
      });
    // Somebody else's write (CONSOLE-13), and only the CERTIFICATES: the rest
    // of this screen is a form, and re-applying the settings under somebody
    // typing in it would throw their work away for news they did not ask for.
    // Which of the console's doors is called moved (SSL-15).
    new LiveTopic(inject(LivewireClient), 'door-traffic')
      .open(null)
      .pipe(takeUntilDestroyed(inject(DestroyRef)))
      .subscribe(() => this.reloadState());
    inject(LiveChangesService).on('certificate', () => {
      this.loadCertificates();
      this.reloadState();
    });
  }

  protected loadCertificates(): void {
    this.api.listCertificates().subscribe({
      next: (list) => {
        this.certificates.set(list);
      },
      error: (e) => {
        this.certificates.set([]);
        if (!isRefusal(e)) {
          this.loadError.set($localize`:@@Certificates_unread:Could not read the certificates: ${errorText(e)}:reason:`);
        }
      },
    });
  }

  private loadAuthorities(): void {
    this.api.listAcmeAuthorities().subscribe({
      next: (r) => this.authorities.set(r.authorities),
      error: () => this.authorities.set([]),
    });
  }

  private load(): void {
    this.loading.set(true);
    this.loadError.set('');
    this.loadCertificates();
    this.api.getTls().subscribe({
      next: (t) => {
        this.apply(t);
        this.loading.set(false);
      },
      error: (e) => {
        if (!isRefusal(e)) {
          this.loadError.set($localize`:@@Tls_unread:Could not read the TLS settings: ${errorText(e)}:reason:`);
        }
        this.loading.set(false);
      },
    });
  }

  protected reread(): void {
    this.load();
  }

  // The door state follows the certificates: re-read after a placement, so
  // the links and Force HTTPS say what is open now.
  // Only what the gateway runs - the doors open, the problems - so a form
  // being typed in keeps its values.
  private reloadState(): void {
    this.api.getTls().subscribe({
      next: (t) =>
        this.tls.update((cur) =>
          cur
            ? { ...cur, state: t.state, doors: t.doors, closed: t.closed, consoleTraffic: t.consoleTraffic, trafficWindow: t.trafficWindow }
            : t,
        ),
    });
  }

  protected apply(t: TlsSettings): void {
    this.tls.set(t);
  }

  // ── settings ───────────────────────────────────────────────────────────────

  protected toggleRedirect(on: boolean): void {
    this.save({ redirect: on });
  }

  // HSTS (SSL-06) follows Force HTTPS; only its length is chosen, a DAY until
  // somebody says otherwise: a browser keeps the promise for the whole
  // duration even if the certificates are taken away, so the first setting is
  // the one that is cheap to be wrong about.
  protected readonly hstsSeconds = computed(() => this.tls()?.hstsMaxAge || 86400);
  protected readonly hstsDurations = [
    { seconds: 86400, label: $localize`:@@Hsts_day:1 day` },
    { seconds: 7 * 86400, label: $localize`:@@Hsts_week:1 week` },
    { seconds: 30 * 86400, label: $localize`:@@Hsts_month:1 month` },
    { seconds: 182 * 86400, label: $localize`:@@Hsts_six_months:6 months` },
    { seconds: 365 * 86400, label: $localize`:@@Hsts_year:1 year` },
    { seconds: 730 * 86400, label: $localize`:@@Hsts_two_years:2 years` },
  ];

  protected setHsts(seconds: number): void {
    this.save({ hstsMaxAge: seconds });
  }

  protected save(patch: { redirect?: boolean; hstsMaxAge?: number } = {}): void {
    const t = this.tls();
    if (!t) return;
    this.saving.set(true);
    this.api
      .saveTls({
        redirect: patch.redirect ?? t.redirect,
        hstsMaxAge: patch.hstsMaxAge ?? t.hstsMaxAge ?? 0,
      })
      .subscribe({
        next: (saved) => {
          this.apply(saved);
          this.saving.set(false);
        },
        error: (e) => {
          this.saving.set(false);
          this.snack.open(errorText(e), undefined, { duration: 6000 });
        },
      });
  }

  // ── the pool ───────────────────────────────────────────────────────────────

  // A certificate made or imported from a plane's menu lands on that plane.
  protected async add(door: CertificateDoor, authority?: AcmeAuthority, plane?: Plane): Promise<void> {
    const { CertificateDialogComponent: Dialog } = await import('./certificate-dialog.component');
    const res = await firstValueFrom(
      this.dialog
        .open<CertificateDialogComponent, CertificateDialogData, CertificateDialogResult | undefined>(
          Dialog,
          {
            data: {
              door,
              names: this.here,
              internalNames: this.internalNames(),
              authorityName: authority?.name,
              publicAuthority: !!authority && this.publicProviders.has(authority.provider),
            },
            restoreFocus: true,
          },
        )
        .afterClosed(),
    );
    if (!res) return;
    this.create(res, authority).subscribe({
      next: (created) => this.landOn(created, plane),
      error: (err) => this.snack.open(errorText(err), undefined, { duration: 8000 }),
    });
  }

  // Placed on the plane it was added from, unless it is there already or is
  // a signing request still waiting for its answer.
  private landOn(c: Certificate | undefined, plane?: Plane): void {
    if (!c || !plane || c.pending || c[plane]) {
      this.loadCertificates();
      this.reloadState();
      return;
    }
    void this.place(c, { console: c.console, app: c.app, internal: c.internal, [plane]: true });
  }

  // The file system door: what the runtime mounted here, picked in its own
  // dialog, loaded when it is opened. It lands on the plane it was added from,
  // a plane like any other.
  protected async addFromFiles(plane?: Plane): Promise<void> {
    const { FileCertificateDialogComponent } = await import('./file-certificate-dialog.component');
    // What the pool already reads from the file system is shown, not offered.
    const taken = this.certificates().map((c) => c.certPath).filter((p): p is string => !!p);
    const created = await firstValueFrom(
      this.dialog
        .open(FileCertificateDialogComponent, { data: { taken, internalNames: this.internalNames() }, restoreFocus: true, width: '680px', maxWidth: '92vw' })
        .afterClosed(),
    );
    if (created) this.landOn(created as Certificate, plane);
  }

  // A plane's certificate asked of cert-manager, the rest decided by the
  // gateway. One issuer fit for it: asked at once, nothing to choose - and
  // removing it is the way back. Several: picked in a dialog.
  protected async addFromCertManager(plane: Plane = 'internal'): Promise<void> {
    const view = this.certManager[plane].value();
    if (!view?.available) return;
    const fit = view.issuers.filter((i) => i.ready);
    if (fit.length === 1) {
      this.api.askCertManager({ kind: fit[0].kind, name: fit[0].name, plane }).subscribe({
        next: () => {
          this.snack.open($localize`:@@Asked_issuer:Certificate requested from ${fit[0].name}:issuer:`, undefined, { duration: 4000 });
          this.loadCertificates();
        },
        error: (e) => this.snack.open(errorText(e), undefined, { duration: 8000 }),
      });
      return;
    }
    const { CertManagerDialogComponent } = await import('./cert-manager-dialog.component');
    const created = await firstValueFrom(
      this.dialog.open(CertManagerDialogComponent, { data: { ...view, plane }, restoreFocus: true, width: '560px', maxWidth: '92vw' }).afterClosed(),
    );
    if (created) this.loadCertificates();
  }

  private create(res: CertificateDialogResult, authority?: AcmeAuthority): Observable<Certificate> {
    switch (res.door) {
      case 'pem':
        return this.api.importCertificate({ certPem: res.certPem, keyPem: res.keyPem });
      case 'keystore':
        return this.api.importCertificate({ keystore: res.keystore, password: res.password });
      case 'self-signed':
        return this.api.createSelfSigned(res.request!);
      case 'acme':
        return this.api.createAcmeOrder({ authority: authority!.id, names: res.request!.names });
      default:
        return this.api.createSigningRequest(res.request!);
    }
  }

  protected async adopt(c: Certificate): Promise<void> {
    const pem = await firstValueFrom(
      this.dialog
        .open<AdoptDialogComponent, Certificate, string | undefined>(AdoptDialogComponent, {
          data: c,
          restoreFocus: true,
          // Wider than Material's 560px: a PEM line is 64 characters.
          width: '680px',
          maxWidth: '92vw',
        })
        .afterClosed(),
    );
    if (!pem) return;
    this.api.adoptCertificate(c.id, pem).subscribe({
      next: () => {
        this.snack.open($localize`:@@Certificate_adopted:Certificate adopted`, undefined, {
          duration: 3000,
        });
        this.loadCertificates();
      },
      error: (e) => this.snack.open(errorText(e), undefined, { duration: 8000 }),
    });
  }

  // Deleting destroys the key. A certificate still served says which door
  // goes back to the clear, because that is the consequence nobody reads in
  // "delete".
  // The bin of a plane's row. Served on another plane too, it only leaves
  // this one; served here alone, the certificate is deleted - one gesture,
  // where a cross beside a bin asked which of the two was meant.
  protected async removeFrom(c: Certificate, plane: Plane): Promise<void> {
    const why = this.lastCertificateWhy(c, plane);
    if (why) {
      this.snack.open(why, undefined, { duration: 8000 });
      return;
    }
    const others = this.planes.filter((p) => p !== plane && c[p]);
    if (!others.length) {
      await this.remove(c);
      return;
    }
    const ok = await this.dialogs.confirm({
      title: $localize`:@@Remove_from_plane:Remove it from ${this.planeLabel(plane)}:plane:?`,
      message: $localize`:@@Remove_from_plane_message:${this.nameOf(c)}:name: stays on ${others.map((p) => this.planeLabel(p)).join(', ')}:others:.`,
      confirmLabel: $localize`:@@Remove:Remove`,
      danger: true,
    });
    if (!ok) return;
    void this.place(c, { console: c.console, app: c.app, internal: c.internal, [plane]: false });
  }

  protected async remove(c: Certificate): Promise<void> {
    const name = this.nameOf(c);
    const doors = this.planes
      .filter((p) => c[p])
      .map((p) => this.planeLabel(p))
      .join(', ');
    const away = this.cutsThisPage(c, false);
    const ok = await this.dialogs.confirm({
      title: $localize`:@@Delete_the_certificate:Delete the certificate`,
      message: away
        ? this.cutMessage(name) +
          ' ' +
          $localize`:@@Delete_destroys_key:Its private key is destroyed.`
        : doors
          ? $localize`:@@Delete_served_certificate:${name}:name: is served on ${doors}:doors:. Deleting it destroys its private key, and its names go back to plain HTTP.`
          : $localize`:@@Delete_spare_certificate:Delete ${name}:name:? Its private key is destroyed.`,
      confirmLabel: away ? this.cutLabel : $localize`:@@Delete:Delete`,
      danger: true,
    });
    if (!ok) return;
    this.api.deleteCertificate(c.id).subscribe({
      next: () => {
        if (away) {
          location.href = away;
          return;
        }
        this.loadCertificates();
        this.reloadState();
      },
      error: (err: HttpErrorResponse) => {
        if (away && err.status === 0) {
          location.href = away;
          return;
        }
        this.snack.open(errorText(err), undefined, { duration: 6000 });
      },
    });
  }

  // ── the door this page came through ────────────────────────────────────────
  //
  // This page may be reached over the console's HTTPS door, through the very
  // certificate being taken away. Without one carrying the name in the address
  // bar the door closes - or answers with a certificate the browser refuses -
  // and the page stops answering mid-click. So such an action is confirmed
  // first, and once done the browser is taken to the console's plain door,
  // which never moves.

  // The plain address to go to when c leaves the console (stays: whether it
  // stays there, for a move), or '' when this page is not cut off by it.
  private cutsThisPage(c: Certificate, stays: boolean): string {
    if (location.protocol !== 'https:' || !c.console || stays || this.throughProxy()) return '';
    const left = this.onConsole().filter((o) => o.id !== c.id && !o.pending);
    if (left.some((o) => covers(this.namesOf(o), this.here))) return '';
    const port = this.outsidePort('console', 'http');
    const host = this.here.includes(':') ? `[${this.here}]` : this.here;
    return `http://${host}${port && port !== '80' ? ':' + port : ''}${location.pathname}`;
  }

  private cutMessage(name: string): string {
    return $localize`:@@Cuts_this_page:You reach this console over HTTPS through ${name}:name:: without it, this address stops working. The page reopens over HTTP, where you sign in again.`;
  }

  protected readonly cutLabel = $localize`:@@Continue_over_http:Continue over HTTP`;

  // Ask again, once whatever the authority refused for is fixed.
  protected retry(c: Certificate): void {
    this.api.retryAcmeOrder(c.id).subscribe({
      next: () => this.loadCertificates(),
      error: (err) => this.snack.open(errorText(err), undefined, { duration: 8000 }),
    });
  }

  protected download(c: Certificate): void {
    const call = c.pending
      ? this.api.downloadSigningRequest(c.id)
      : this.api.downloadCertificate(c.id);
    const file = this.nameOf(c).replace('*', 'wildcard');
    call.subscribe({
      next: (text) => saveText(file + (c.pending ? '.csr' : '.pem'), text, 'application/x-pem-file'),
      error: (e) => this.snack.open(errorText(e), undefined, { duration: 6000 }),
    });
  }

  // ── placement ──────────────────────────────────────────────────────────────

  // A plane's tag on an unassigned certificate: served there, or taken off.
  protected toggle(c: Certificate, plane: Plane): void {
    // Said here rather than sent: the gateway would refuse it the same way.
    if (!c[plane] && !this.fits(c, plane)) {
      this.snack.open(this.serveOnTip(plane, c), undefined, { duration: 5000 });
      return;
    }
    void this.place(c, { console: c.console, app: c.app, internal: c.internal, [plane]: !c[plane] });
  }

  private async place(c: Certificate, p: CertPlacement): Promise<void> {
    const away = this.cutsThisPage(c, !!p.console);
    if (away && !p.replace) {
      const ok = await this.dialogs.confirm({
        title: $localize`:@@Take_it_off_the_console:Take it off the console?`,
        message: this.cutMessage(this.nameOf(c)),
        confirmLabel: this.cutLabel,
        danger: true,
      });
      if (!ok) return;
    }
    this.api.placeCertificate(c.id, p).subscribe({
      next: () => {
        if (away) {
          location.href = away;
          return;
        }
        this.loadCertificates();
        this.reloadState();
      },
      error: async (err: HttpErrorResponse) => {
        // The door closed under its own answer: the connection this request
        // rode on is gone, which is the change having been made.
        if (away && err.status === 0) {
          location.href = away;
          return;
        }
        const conflicts = (err.error?.conflicts ?? []) as CertConflict[];
        if (!conflicts.length) {
          this.snack.open(errorText(err), undefined, { duration: 8000 });
          return;
        }
        // Somebody already answers for one of these names on that door: say
        // who, and replace only when told to.
        const who = conflicts
          .map((x) => {
            const other = this.certificates().find((o) => o.id === x.id);
            const label = other ? `${this.namesOf(other).join(', ')} (${this.sourceLabel(other).toLowerCase()}, ${this.says(other).toLowerCase()})` : x.id;
            return $localize`:@@Conflict_line:${this.planeLabel(x.plane)}:plane: already serves ${label}:other: for ${x.names.join(', ')}:names:`;
          })
          .join('; ');
        // What the replaced one answered for and this one does not: those
        // names lose HTTPS on that door, which "replace" does not say.
        const mine = new Set(this.namesOf(c));
        const lost = [
          ...new Set(
            conflicts.flatMap((x) =>
              this.namesOf(this.certificates().find((o) => o.id === x.id) ?? c).filter((n) => !mine.has(n)),
            ),
          ),
        ];
        const ok = await this.dialogs.confirm({
          title: $localize`:@@Replace_the_certificate:Replace the certificate?`,
          message:
            $localize`:@@Replace_conflict_message2:${who}:who:. Replacing takes it off that plane; if no other plane serves it, it moves to Unassigned certificates.` +
            (lost.length
              ? ' ' + $localize`:@@Replace_loses_names:${lost.join(', ')}:names: will no longer be served over HTTPS there.`
              : ''),
          confirmLabel: $localize`:@@Replace:Replace`,
        });
        if (ok) void this.place(c, { ...p, replace: true });
      },
    });
  }

  // ── addresses ──────────────────────────────────────────────────────────────

  // The names a plane is reached by over HTTPS: those of the certificates
  // placed there, minus the wildcards - writing *.example.com into an address
  // bar reaches nothing.
  protected namesOn(plane: Plane): string[] {
    const list = this.on(plane);
    const out: string[] = [];
    for (const c of list) {
      for (const n of [...(c.info.dnsNames ?? []), ...(c.info.ipAddresses ?? [])]) {
        if (!n.startsWith('*') && !out.includes(n)) out.push(n);
      }
    }
    return out;
  }

  // The port a plane's door is reached on from outside.
  protected outsidePort(plane: Plane, scheme: 'http' | 'https'): string {
    const st = this.state();
    if (!st) return '';
    const addr = this.addrOf(st, plane, scheme);
    return this.outside(this.port(addr));
  }

  protected readonly closedTip = $localize`:@@Https_closed_tip:Closed: no certificate is placed here.`;

  // ── the plain door switched on or off (SSL-15) ────────────────────────────

  protected portOn(plane: Plane): boolean {
    return !(this.tls()?.closed?.[plane] ?? []).includes('http');
  }

  protected plainLoopback(plane: Plane): boolean {
    return !!this.state()?.plainLoopback?.[plane];
  }

  // Who last called one of the console's doors within the window, or ''.
  protected heard(scheme: 'http' | 'https'): string {
    return this.tls()?.consoleTraffic?.find((s) => s.scheme === scheme)?.peer ?? '';
  }

  // Whether one of the console's doors is in use: this page came through it,
  // or something called it within the window.
  private consoleInUse(scheme: 'http' | 'https'): boolean {
    return location.protocol === scheme + ':' || !!this.heard(scheme);
  }

  protected portTip(plane: Plane): string {
    return this.portOn(plane)
      ? ''
      : $localize`:@@Http_off_tip:Off: listens on 127.0.0.1 only, for a port-forward and the health checks.`;
  }

  protected httpsTip(plane: Plane): string {
    if (this.unpublished(plane)) {
      return $localize`:@@Https_port_unpublished_tip:HTTPS listens on this port, which the deployment does not publish.`;
    }
    return this.secure(plane)
      ? $localize`:@@Https_open_by_cert_tip:Open: a certificate is placed here. Removing the last one closes it.`
      : this.closedTip;
  }

  // The switch asks first, and on the console the door in use does not move:
  // the operator reaches the console through the other one first.
  protected async switchHttp(plane: Plane, on: boolean, toggle: { checked: boolean }): Promise<void> {
    const back = () => (toggle.checked = !on);
    if (!on) {
      if (!this.secure(plane)) {
        back();
        this.snack.open(
          $localize`:@@Http_off_needs_https:Add a certificate first: with HTTP off, HTTPS is the only way in.`,
          undefined,
          { duration: 8000 },
        );
        return;
      }
      if (plane === 'console' && this.consoleInUse('http')) {
        back();
        this.snack.open(
          $localize`:@@Http_in_use:Access the console through HTTPS:${this.outsidePort('console', 'https')}:port: before switching HTTP off.`,
          undefined,
          { duration: 8000 },
        );
        return;
      }
    }
    const ok = await this.dialogs.confirm(
      on
        ? {
            title: $localize`:@@Http_on_title:Switch HTTP on for ${this.planeLabel(plane)}:plane:?`,
            message: $localize`:@@Http_on_message:HTTP:${this.outsidePort(plane, 'http')}:port: listens on the network again.`,
            confirmLabel: $localize`:@@Apply:Apply`,
          }
        : {
            title: $localize`:@@Http_off_title:Switch HTTP off for ${this.planeLabel(plane)}:plane:?`,
            message: $localize`:@@Http_off_line:HTTP:${this.outsidePort(plane, 'http')}:port: listens on 127.0.0.1 only, for a port-forward and the health checks.`,
            confirmLabel: $localize`:@@Apply:Apply`,
            danger: true,
          },
    );
    if (!ok) {
      back();
      return;
    }
    this.saving.set(true);
    this.api.saveTlsPorts(plane, { http: on }).subscribe({
      next: (t) => {
        this.saving.set(false);
        this.apply(t);
      },
      error: (e) => {
        this.saving.set(false);
        back();
        this.snack.open(errorText(e), undefined, { duration: 12000 });
      },
    });
  }

  // Why removing c from plane would close a door that must stay, or '': its
  // last HTTPS certificate, on a plane whose HTTP is off, or on the console
  // while its HTTPS is in use. The gateway refuses the same.
  private lastCertificateWhy(c: Certificate, plane: Plane): string {
    if (!this.secure(plane) || this.unused(c, plane) || this.served(plane).some((o) => o.id !== c.id)) return '';
    if (!this.portOn(plane)) {
      return $localize`:@@Last_cert_http_off:Switch HTTP on before removing the last certificate: nothing else would answer.`;
    }
    if (plane === 'console' && this.consoleInUse('https')) {
      return $localize`:@@Last_cert_in_use:Access the console through HTTP:${this.outsidePort('console', 'http')}:port: before removing its last certificate.`;
    }
    return '';
  }


  // The console is served over HTTPS, and not one of its certificates carries
  // the name it was reached by: the browser gets the fallback, refuses it, and
  // nothing on this screen would otherwise say why. The name is known - it is
  // the address bar's.
  protected readonly uncovered = computed(() => {
    const list = this.onConsole().filter((c) => !c.pending);
    if (!list.length || this.throughProxy()) return false;
    return !list.some((c) => covers(this.namesOf(c), this.here));
  });

  // What a plane's door says (SSL-14), as the gateway answered it last.
  private readonly noDoor: DoorView = { proxied: false, names: [], proxyAddresses: [], runtime: { names: [] }, uncovered: [] };
  protected door(plane: Plane): DoorView {
    return this.tls()?.doors?.[plane] ?? this.noDoor;
  }

  // The names a proxy in front serves over HTTPS, none when the gateway
  // serves them itself.
  protected proxiedOn(plane: 'console' | 'app'): string[] {
    const d = this.door(plane);
    return d.proxied ? d.names : [];
  }

  // Who serves a door's public names over HTTPS: this gateway, with the
  // certificates placed on it, or a proxy in front. Switching keeps the
  // names and the certificates: what does not fit the new mode stays placed,
  // marked not used, and serves again on the way back.
  protected modeOf(plane: Plane): 'gateway' | 'proxy' {
    return plane !== 'internal' && this.door(plane).proxied ? 'proxy' : 'gateway';
  }

  // A mode picked on the toggle and not applied yet. Switching who serves a
  // plane changes whose headers Meerkat believes: on the console, the wrong
  // choice signs out the operator making it (2026-10-15, on the eval). So the
  // toggle only proposes; Apply, then a confirmation, saves.
  protected readonly picked = signal<Partial<Record<Plane, 'gateway' | 'proxy'>>>({});

  protected shownMode(plane: Plane): 'gateway' | 'proxy' {
    return this.picked()[plane] ?? this.modeOf(plane);
  }

  protected pick(plane: Plane, mode: 'gateway' | 'proxy'): void {
    this.picked.update((p) => ({ ...p, [plane]: mode === this.modeOf(plane) ? undefined : mode }));
  }

  protected unpick(plane: Plane): void {
    this.picked.update((p) => ({ ...p, [plane]: undefined }));
  }

  protected async applyMode(plane: Plane): Promise<void> {
    const mode = this.picked()[plane];
    if (plane === 'internal' || !mode) return;
    const d = this.door(plane);
    const names = d.names.length ? d.names.join(', ') : $localize`:@@Its_public_names:its public names`;
    const ok = await this.dialogs.confirm(
      mode === 'gateway'
        ? {
            title: $localize`:@@Mode_to_meerkat_title:Let Meerkat serve HTTPS for ${this.planeLabel(plane)}:plane:?`,
            message:
              $localize`:@@Mode_to_meerkat_message:Meerkat presents ${names}:names: itself with this plane's certificates, and stops trusting the X-Forwarded headers of a proxy.` +
              (plane === 'console'
                ? ' ' + $localize`:@@Mode_to_meerkat_console:Refused while you reach this console through a proxy: it would end your session.`
                : ''),
            confirmLabel: $localize`:@@Apply:Apply`,
            danger: true,
          }
        : {
            title: $localize`:@@Mode_to_proxy_title:Let a proxy serve HTTPS for ${this.planeLabel(plane)}:plane:?`,
            message: $localize`:@@Mode_to_proxy_message:A proxy in front presents ${names}:names: over HTTPS, and Meerkat trusts its X-Forwarded headers. A certificate here then only secures the link from the proxy to Meerkat.`,
            confirmLabel: $localize`:@@Apply:Apply`,
          },
    );
    if (!ok) return;
    this.saving.set(true);
    this.api.saveDoor(plane, { proxied: mode === 'proxy', names: d.names, proxyAddresses: d.proxyAddresses }).subscribe({
      next: (t) => {
        this.saving.set(false);
        this.unpick(plane);
        this.apply(t);
        this.loadCertificates();
        this.certManager[plane].reload();
      },
      error: (e) => {
        this.saving.set(false);
        this.unpick(plane);
        this.snack.open(errorText(e), undefined, { duration: 12000 });
      },
    });
  }

  // How the runtime names a plane: the names a certificate for the hop from a
  // proxy - or for the internal plane - carries.
  protected runtimeNames(plane: Plane): string[] {
    // The runtime's names are left out of the answer when it has none.
    return plane === 'internal' ? this.internalNames() : (this.door(plane).runtime?.names ?? []);
  }

  // Whether a certificate served on the plane answers for the name n.
  protected runtimeCovers(plane: Plane, n: string): boolean {
    return this.on(plane).some((c) => !c.pending && !this.unused(c, plane) && covers(this.namesOf(c), n));
  }

  // Placed on the plane and not served there, the door's mode wanting other
  // names (SSL-14).
  protected unused(c: Certificate, plane: Plane): boolean {
    return !!c.unused?.includes(plane);
  }

  // What a plane actually serves with: placed there, and fitting its mode.
  protected served(plane: Plane): Certificate[] {
    return this.on(plane).filter((c) => !this.unused(c, plane));
  }

  // The certificates placed on no plane, kept to be placed or deleted.
  protected readonly unplaced = computed(() => this.certificates().filter((c) => !c.console && !c.app && !c.internal));

  // This console reached by one of them: its HTTPS is the proxy's, so no
  // certificate placed here is what the browser was shown, and taking one
  // off cuts nothing.
  private readonly throughProxy = computed(() => covers(this.proxiedOn('console'), this.here));

  protected link(plane: Plane, host: string, scheme: 'http' | 'https'): string {
    const st = this.state();
    if (!st) return '';
    const addr = this.addrOf(st, plane, scheme);
    const p = this.outside(this.port(addr));
    const implied = scheme === 'http' ? '80' : '443';
    const h = host.includes(':') ? `[${host}]` : host;
    return `${scheme}://${p && p !== implied ? h + ':' + p : h}`;
  }

  private addrOf(st: TlsState, plane: Plane, scheme: 'http' | 'https'): string {
    switch (plane) {
      case 'console':
        return scheme === 'http' ? st.consolePlainAddr : st.consoleAddr;
      case 'internal':
        return scheme === 'http' ? st.internalPlainAddr : st.internalAddr;
    }
    return scheme === 'http' ? st.appPlainAddr : st.appAddr;
  }

  // The port the world reaches an inside one on, when the runtime says
  // (a Service publishing 9443 as 19443). Otherwise the inside one.
  private outside(inside: string): string {
    const pub = this.tls()?.published?.ports?.[inside];
    return pub ? String(pub) : inside;
  }

  // Said when the runtime was asked and does not publish this HTTPS door: the
  // link would reach nothing, and the fix is in the deployment, not here.
  protected unpublished(plane: Plane): string {
    const pub = this.tls()?.published;
    const st = this.state();
    // The internal plane is published nowhere, by design: inside the cluster
    // its port is the one the services call.
    // Behind a proxy neither is the world's business: the proxy reaches the
    // plane inside the runtime.
    if (!pub?.source || !st || plane === 'internal' || this.modeOf(plane) === 'proxy') return '';
    const inside = this.port(plane === 'console' ? st.consoleAddr : st.appAddr);
    return inside && !pub.ports?.[inside] ? inside : '';
  }

  // Whether this plane currently serves HTTPS.
  protected secure(plane: Plane): boolean {
    const st = this.state();
    return plane === 'console' ? !!st?.console : plane === 'app' ? !!st?.app : !!st?.internal;
  }

  protected port(addr: string | undefined): string {
    const i = (addr ?? '').lastIndexOf(':');
    return i < 0 ? '' : (addr ?? '').slice(i + 1);
  }

  // ── labels ─────────────────────────────────────────────────────────────────

  protected serveOnTip(plane: Plane, c?: Certificate): string {
    if (plane === 'internal' && c && !this.fits(c, plane)) {
      return $localize`:@@Internal_needs_names:It covers none of the internal names: ${this.internalNames().join(', ')}:names:`;
    }
    if (c && !this.fits(c, plane)) {
      return $localize`:@@Only_internal_names:It covers only internal names, which do not reach ${this.planeLabel(plane)}:plane:`;
    }
    return $localize`:@@Serve_on_plane:Serve on ${this.planeLabel(plane)}:plane:`;
  }

  protected takeOffTip(plane: Plane): string {
    return $localize`:@@Take_off_plane:Take it off ${this.planeLabel(plane)}:plane:`;
  }

  protected planeLabel(plane: Plane): string {
    switch (plane) {
      case 'console':
        return $localize`:@@Console:Console`;
      case 'internal':
        return $localize`:@@Internal:Internal`;
    }
    return $localize`:@@Application:Application`;
  }

  protected nameOf(c: Certificate): string {
    const all = [...(c.info.dnsNames ?? []), ...(c.info.ipAddresses ?? []), ...(c.csr?.dnsNames ?? [])];
    return all[0] ?? c.id;
  }

  protected namesOf(c: Certificate): string[] {
    if (c.pending && c.csr) return [...(c.csr.dnsNames ?? []), ...(c.csr.ipAddresses ?? [])];
    return [...(c.info.dnsNames ?? []), ...(c.info.ipAddresses ?? [])];
  }

  protected day(ts: number): string {
    return zoned(ts, this.zone(), 'day');
  }

  // What one certificate says about itself, in a line. The wording answers
  // "will this work", never "here is a status code".
  protected says(c: Certificate): string {
    if (c.pending) return $localize`:@@Awaiting_signature:Awaiting signature`;
    if (c.source === 'cert-manager') {
      if (c.error) return $localize`:@@Cert_manager_says:cert-manager: ${c.error}:error:`;
      if (c.waiting) return $localize`:@@Being_issued_by:Being issued by ${c.authorityName || 'cert-manager'}:issuer:`;
      if (c.renewsAt) return $localize`:@@Renews_on:Renews on ${this.day(c.renewsAt)}:date:`;
    }
    if (c.source === 'acme' && !c.issued?.length) {
      if (c.status === 'failed') {
        return $localize`:@@Authority_refused:The authority refused: ${c.error}:error:`;
      }
      if (c.status === 'requesting') {
        return $localize`:@@Asking_the_authority:Asking the authority...`;
      }
      return c.console || c.app || c.internal
        ? $localize`:@@Waiting_for_the_authority:Waiting for the authority`
        : $localize`:@@Asked_once_placed:Requested once placed on a plane`;
    }
    const days = Math.floor(DateTime.fromSeconds(c.info.notAfter).diffNow('days').days);
    if (days < 0) return $localize`:@@Expired_on:Expired on ${this.day(c.info.notAfter)}`;
    // Soon is said by the row's mark (level 'soon'); the text gives the day,
    // not a count of days that would be wrong tomorrow.
    if (days <= 30) return $localize`:@@Expires_on_DATE:Expires on ${this.day(c.info.notAfter)}`;
    return $localize`:@@Valid_until_DATE:Valid until ${this.day(c.info.notAfter)}`;
  }

  // The same, in the few words a door's row has room for.
  protected short(c: Certificate): string {
    if (c.source === 'acme' && !c.issued?.length) {
      if (c.status === 'failed') return $localize`:@@Refused_short2:Refused - the reason is on its row`;
      return $localize`:@@Waiting_for_the_authority_short:Waiting for the authority`;
    }
    return this.says(c);
  }

  protected level(c: Certificate): string {
    if (c.source === 'cert-manager' && c.error) return 'bad';
    if (c.source === 'cert-manager' && c.waiting) return 'wait';
    if (c.source === 'acme' && !c.issued?.length && c.status === 'failed') return 'bad';
    if (c.pending || (c.source === 'acme' && !c.issued?.length)) return 'wait';
    const days = Math.floor(DateTime.fromSeconds(c.info.notAfter).diffNow('days').days);
    if (days < 0) return 'bad';
    return days <= 30 ? 'soon' : 'ok';
  }

  protected icon(c: Certificate): string {
    switch (this.level(c)) {
      case 'ok':
        return 'lock';
      case 'soon':
        return 'schedule';
      case 'wait':
        return 'hourglass_top';
      default:
        return 'error';
    }
  }

  protected readonly selfSignedWarning = $localize`:@@Self_signed_tooltip:Browsers will warn about this certificate.`;

  protected sourceLabel(c: Certificate): string {
    switch (c.source) {
      case 'self-signed':
        return $localize`:@@Self_signed:Self-signed`;
      case 'csr':
        return $localize`:@@Signed_on_request:Signed on request`;
      case 'acme':
        return c.authorityName || $localize`:@@Automatic:Automatic`;
      case 'file':
        return $localize`:@@From_file_system:File system`;
      case 'cert-manager':
        // Who signed it, said where it came from.
        return c.authorityName ? `cert-manager: ${c.authorityName}` : 'cert-manager';
      default:
        return $localize`:@@Imported:Imported`;
    }
  }

  // ── the help drawer: HTTPS on a machine of one's own ───────────────────────
  //
  // A laptop or a lab has no public name and no public authority: the names
  // go in the hosts file, a local authority is made and trusted by this
  // machine's browsers (mkcert), it signs ONE certificate for every name, and
  // that is imported here and placed. Help rather than configuration, so in a
  // drawer.
  protected readonly helpOpen = signal(false);
  // What the drawer holds: the local-machine help, or the authorities.
  protected readonly drawer = signal<'local' | 'authorities' | 'internal'>('local');

  protected openDrawer(what: 'local' | 'authorities' | 'internal'): void {
    this.drawer.set(what);
    this.helpOpen.set(true);
  }
  protected readonly os = signal<Os>(guessOs());
  // The names the commands are written for: the ones the doors are declared
  // reached by, when there are some - they are the names this installation
  // answers to - else the one this console is reached by. Follows the doors
  // until somebody types; only changes the commands, nothing is saved.
  protected readonly localNames = linkedSignal(() => {
    const declared = [...new Set([...this.proxiedOn('console'), ...this.proxiedOn('app')])];
    if (declared.length) return declared.join(', ');
    return isAddress(location.hostname) ? 'console.local.test' : location.hostname;
  });
  // Where the names should lead: the address this console was reached by when
  // it is one - the gateway is in a VM or on another machine - and this
  // machine otherwise.
  protected readonly address = signal(isAddress(location.hostname) ? location.hostname : '127.0.0.1');

  private readonly shown = computed(() => {
    const list = this.localNames()
      .split(/[\s,;]+/)
      .map((n) => n.trim().toLowerCase())
      .filter(Boolean);
    return list.length ? [...new Set(list)] : ['console.local.test'];
  });

  protected readonly hostsCmd = computed(() => {
    const names = this.shown().filter((n) => n !== 'localhost' && !isAddress(n) && !n.startsWith('*'));
    const ip = this.address().trim() || '127.0.0.1';
    if (!names.length) return '';
    const line = `${ip} ${names.join(' ')}`;
    switch (this.os()) {
      case 'windows':
        return (
          `# PowerShell, run as Administrator\n` +
          `Add-Content -Path "$env:windir\\System32\\drivers\\etc\\hosts" -Value "${line}"\n` +
          `ipconfig /flushdns\n`
        );
      case 'macos':
        return (
          `echo "${line}" | sudo tee -a /etc/hosts\n` +
          `sudo dscacheutil -flushcache; sudo killall -HUP mDNSResponder\n`
        );
      default:
        return `echo "${line}" | sudo tee -a /etc/hosts\n`;
    }
  });

  protected readonly caCmd = computed(() => {
    switch (this.os()) {
      case 'windows':
        return (
          `# PowerShell, with Chocolatey (or: scoop bucket add extras; scoop install mkcert)\n` +
          `choco install mkcert\n` +
          `mkcert -install\n`
        );
      case 'macos':
        return `brew install mkcert nss\nmkcert -install\n`;
      default:
        return (
          `# Debian, Ubuntu (Fedora: sudo dnf install nss-tools)\n` +
          `sudo apt install libnss3-tools\n` +
          `curl -JLO "https://dl.filippo.io/mkcert/latest?for=linux/amd64"\n` +
          `chmod +x mkcert-v*-linux-amd64\n` +
          `sudo mv mkcert-v*-linux-amd64 /usr/local/bin/mkcert\n` +
          `mkcert -install\n`
        );
    }
  });

  // ONE certificate for every name: imported once, placed on both planes.
  protected readonly certCmd = computed(
    () => `mkcert -cert-file meerkat.pem -key-file meerkat-key.pem ${this.shown().join(' ')}\n`,
  );
}

// The answer of an authority, pasted back - or its file chosen or dropped. A
// dedicated dialog rather than the shared prompt: a certificate is twenty lines
// of base64, and a single-line box would make checking what was pasted
// impossible.
@Component({
  selector: 'app-adopt-dialog',
  imports: [MatButtonModule, MatDialogModule, MatFormFieldModule, MatIconModule, MatInputModule, FormFieldComponent, FileButtonComponent, FileDropDirective],
  template: `
    <h2 mat-dialog-title i18n="@@Adopt_the_signed_certificate">Adopt the signed certificate</h2>
    <mat-dialog-content class="adopt" appFileDrop dropClass="over" accept=".pem,.crt,.cer,.txt" (filesDropped)="read($event[0])">
      <p i18n="@@Adopt_note2">
        Paste, choose or drop the certificate the authority signed for this request. It must
        match this request's private key.
      </p>
      <div class="file">
        <app-file-button appearance="outlined" icon="folder_open" accept=".pem,.crt,.cer,.txt" (picked)="read($event[0])">
          <ng-container i18n="@@Choose_the_file">Choose the file</ng-container>
        </app-file-button>
        @if (fileName()) {
          <span class="picked">{{ fileName() }}</span>
        }
      </div>
      <app-form-field i18n-label="@@Certificate_PEM" label="Certificate (PEM)">
        <textarea
          matInput
          rows="10"
          [value]="pem()"
          (input)="pem.set($any($event.target).value)"
          placeholder="-----BEGIN CERTIFICATE-----"
        ></textarea>
      </app-form-field>
      @if (error()) {
        <p class="error">{{ error() }}</p>
      }
    </mat-dialog-content>
    <mat-dialog-actions align="end">
      <button matButton mat-dialog-close i18n="@@Cancel">Cancel</button>
      <button matButton="filled" [disabled]="!pem().trim()" [mat-dialog-close]="pem()" i18n="@@Adopt">
        Adopt
      </button>
    </mat-dialog-actions>
  `,
  styles: `
    /* A grid, so the field takes the dialog's width: app-form-field sizes
       to its content otherwise, and twenty lines of base64 wrapped in a
       narrow box cannot be checked by eye. */
    .adopt {
      display: grid;
      gap: 4px;
      border-radius: 8px;
      outline: 2px dashed transparent;
      outline-offset: -4px;
    }
    .adopt.over {
      outline-color: var(--mat-sys-primary);
    }
    .adopt p {
      color: var(--mat-sys-on-surface-variant);
      font-size: 0.85rem;
      margin: 0 0 8px;
    }
    .adopt .error {
      color: var(--mat-sys-error);
    }
    .file {
      display: flex;
      align-items: center;
      gap: 12px;
      margin-bottom: 8px;
    }
    .picked {
      color: var(--mat-sys-on-surface-variant);
      font-size: 0.85rem;
    }
    .adopt textarea {
      font-family: var(--mk-mono);
      font-size: 0.75rem;
    }
  `,
})
export class AdoptDialogComponent {
  protected readonly data = inject<Certificate>(MAT_DIALOG_DATA);
  protected readonly ref = inject(MatDialogRef<AdoptDialogComponent, string>);
  protected readonly pem = signal('');
  protected readonly fileName = signal('');
  protected readonly error = signal('');

  // Only the certificate blocks: an authority often sends the chain in the
  // same file, which is welcome, and sometimes more, which is not.
  protected async read(file: File): Promise<void> {
    this.error.set('');
    const certs = (await file.text()).match(/-----BEGIN CERTIFICATE-----[\s\S]*?-----END CERTIFICATE-----/g);
    if (!certs) {
      this.error.set($localize`:@@Not_a_certificate_file:${file.name}:name: holds no certificate`);
      return;
    }
    this.pem.set(certs.join('\n') + '\n');
    this.fileName.set(file.name);
  }
}
function guessOs(): Os {
  const ua = navigator.userAgent;
  if (/Windows/i.test(ua)) return 'windows';
  if (/Mac/i.test(ua)) return 'macos';
  return 'linux';
}

function isAddress(name: string): boolean {
  return /^[\d.]+$/.test(name) || name.includes(':');
}
