import { Component, computed, inject } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatDialog } from '@angular/material/dialog';
import { MatIconModule, MatIconRegistry } from '@angular/material/icon';
import { MatSnackBar } from '@angular/material/snack-bar';
import { DomSanitizer } from '@angular/platform-browser';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { LiveIndicatorComponent } from '@softwarity/livewire';
import {
  RailnavComponent,
  RailnavContainerComponent,
  RailnavContentComponent,
  RailnavItemComponent,
  RailnavSpacerComponent,
} from '@softwarity/rail-nav';
import { filter, firstValueFrom, map } from 'rxjs';
import { ApiService } from './api.service';
import type { TenantDialogResult } from './identity/tenant-dialog.component';
import { LiveChangesService } from './shared/live-changes.service';
import { TenantsService } from './shared/tenants.service';
import { MeService } from './me.service';
import { SessionWatchService } from './session';
import { UserMenuComponent } from './shared/user-menu.component';
import { SchemeSwitchComponent } from './shared/scheme-switch.component';
import { PauseService } from './shared/pause.service';
import { InfrastructureService } from './shared/infrastructure.service';
import { VaultService } from './shared/vault.service';
import { UpdatesService } from './shared/updates.service';
import { TestAddressService } from './shared/test-address.service';
import { zoned } from './shared/zoned-date.pipe';
import { errorText } from './shared/http-error';

// Console scopes (CONSOLE-01): Infra (routing, relay, tokens), Application (the
// product - identity, RBAC, built-in pages), Tenants (drill into one org), plus
// the transverse screens (API, Vault, Audit). Each is a rail item; the two fixed
// planes are URL prefixes (/infra, /application) whose sections live in a left
// nav inside the page, the shape a tenant already had. Only Tenants still opens
// a drawer, because its entries are data.
@Component({
  selector: 'app-root',
  imports: [
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    MatButtonModule,
    MatIconModule,
    RailnavComponent,
    RailnavContainerComponent,
    RailnavContentComponent,
    RailnavItemComponent,
    RailnavSpacerComponent,
    LiveIndicatorComponent,
    UserMenuComponent,
    SchemeSwitchComponent,
  ],
  styleUrl: './app.component.scss',
  templateUrl: './app.component.html',
})
export class AppComponent {
  private readonly api = inject(ApiService);
  private readonly router = inject(Router);
  private readonly dialog = inject(MatDialog);
  private readonly snack = inject(MatSnackBar);

  // Tenants for the Tenants drawer, from the shared signal: they are created
  // here but renamed and deleted on screens this component knows nothing
  // about, and a drawer that keeps a deleted organisation offers a link to
  // something that is gone.
  private readonly tenantsService = inject(TenantsService);
  protected readonly pause = inject(PauseService);
  protected readonly updates = inject(UpdatesService);
  protected readonly infra = inject(InfrastructureService);
  // What lights the Vault entry: names an import brought without their value,
  // values past their reminder date.
  protected readonly vault = inject(VaultService);
  protected readonly tenants = this.tenantsService.tenants;
  // The phone test address (MOBILE-08): open, the whole console says so, since
  // the gateway answers on a public address for as long as it lasts.
  protected readonly testAddress = inject(TestAddressService);
  private readonly zone = inject(MeService).timezone;
  protected readonly testUntil = computed(() => zoned(this.testAddress.until(), this.zone(), 'time'));

  private loadTenants(): void {
    this.tenantsService.reload();
  }

  protected async createTenant(): Promise<void> {
    // Loaded when asked for: a dialog is not part of what every page needs,
    // and importing it here would ship its form, its select and its fields in
    // the bundle every screen waits for.
    const { TenantDialogComponent } = await import('./identity/tenant-dialog.component');
    const res = await firstValueFrom(
      this.dialog
        .open<InstanceType<typeof TenantDialogComponent>, void, TenantDialogResult | undefined>(TenantDialogComponent, {
          width: '480px',
          restoreFocus: true,
        })
        .afterClosed(),
    );
    if (!res) return;
    this.api
      .createTenant({
        name: res.name,
        groupMode: res.groupMode,
      })
      .subscribe({
        next: (t) => {
          this.loadTenants();
          void this.router.navigate(['/tenants', t.id]);
        },
        error: (err) => {
          this.snack.open(
            errorText(err),
            undefined,
            { duration: 4000 },
          );
        },
      });
  }

  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.router.url),
    ),
    { initialValue: this.router.url },
  );
  // A plane is a URL PREFIX now (/infra/..., /application/...), so "which rail entry
  // is active" is one startsWith, not a list of section names to keep in sync.
  protected readonly inApp = computed(() => this.url().startsWith('/application'));
  protected readonly inTenants = computed(() => /^\/tenants\/[^/]+/.test(this.url()));
  protected readonly inInfra = computed(() => this.url().startsWith('/infra'));
  // Audit is a transverse section of its own (not under Application): it scopes
  // itself server-side to the caller's domains (gateway/app/tenant).
  protected readonly inVault = computed(() => this.url().startsWith('/vault'));
  protected readonly inDataPlane = computed(() => this.url().startsWith('/data-plane'));
  protected readonly inSystem = computed(() => this.url().startsWith('/system'));

  constructor() {
    const icons = inject(MatIconRegistry);
    icons.setDefaultFontSetClass('material-symbols-outlined');
    // Brand SVG logos from public/, usable as <mat-icon svgIcon="jwt|openapi|swagger-ui|meerkat|docker">.
    const sanitizer = inject(DomSanitizer);
    for (const name of ['jwt', 'openapi', 'swagger-ui', 'meerkat', 'docker']) {
      icons.addSvgIcon(name, sanitizer.bypassSecurityTrustResourceUrl(`${name}.svg`));
    }
    // Role-based UI visibility (styles/_roles.scss): MeService loads /api/me and
    // mirrors the user's capabilities and tenant-admin status as classes on
    // <body>; `any-role="..."` elements show accordingly.
    const me = inject(MeService);
    void me.ensureLoaded();
    // Leave for the login page ON TIME rather than when a click finds out
    // (the 401 interceptor cannot fire before a request does), and tell the
    // other tabs so one sign-in serves them all.
    inject(SessionWatchService).start();
    this.loadTenants();
    // The drawer follows what OTHER people do to organisations (CONSOLE-13),
    // which is the same reason the shared signal exists: an organisation renamed
    // or deleted on another screen used to sit in the drawer until somebody
    // reloaded, offering a link to something that was gone. Subscribing here is
    // also what opens the one socket for the tab, so the indicator beside the
    // user menu reports the connection from the first paint rather than from
    // whichever screen happened to watch something.
    // Not for somebody who administers nothing: the channel refuses them.
    if (me.mayWatch()) inject(LiveChangesService).on('tenant', () => this.loadTenants());
    if (me.isRoot() || me.isInfraAdmin() || me.isAppAdmin()) {
      void this.vault.ensureLoaded();
      inject(LiveChangesService).on('vault', () => void this.vault.reload());
    }
    // Only an Enterprise image has a test address, and only a gateway
    // administrator reads it; a refusal shows nothing. Opened or closed
    // anywhere, the change comes on the live channel under "mobile" and the
    // state is read again.
    if (this.testAddress.mayRead()) {
      this.testAddress.read();
      inject(LiveChangesService).on('mobile', () => this.testAddress.read());
    }
  }

  // Clicking "Tenants" lands on the first org's options; the drawer lists the rest.
  protected openTenants(): void {
    this.loadTenants(); // freshly edited names/descriptions show up right away
    const first = this.tenants()[0];
    if (first) void this.router.navigate(['/tenants', first.id]);
  }
}
