import { EeLockComponent } from '../../shared/ee-lock.component';
import { Component, computed, effect, inject, input, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatMenuModule } from '@angular/material/menu';
import { MatSelectModule } from '@angular/material/select';
import { MatSidenavModule } from '@angular/material/sidenav';
import { MatTooltipModule } from '@angular/material/tooltip';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { filter, map } from 'rxjs';
import { ApiService } from '../../api.service';
import { FormFieldComponent } from '../../shared/form-field.component';
import { TenantScope } from '../tenant-scope';
import { IdentityDrawer } from '../identity-drawer';
import { IdentityDrawerPanelComponent } from '../identity-drawer-panel.component';
import { LiveChangesService } from '../../shared/live-changes.service';
import { MeService } from '../../me.service';
import { TenantsService } from '../../shared/tenants.service';
import { errorText, isRefusal } from '../../shared/http-error';
import { LoadFailedComponent } from '../../shared/load-failed.component';

// One tenant's administration - a routed LAYOUT: every section is a child
// route (/tenants/:id/general|groups|members|notifications|danger), so deep links work and
// the active entry is plain routerLinkActive. Left: the tenant's name over
// the section nav. Right: a header owned by the layout (the active section's
// search, the enabled toggle - persisted immediately) above the section's
// router outlet. The same screen serves root and the tenant's OWNER/ADMIN
// (the API scopes every call).
@Component({
  selector: 'app-tenant-page',
  // The identity drawer - a member, a group - is the page's, drawn over its
  // whole height; the matrices in the routed sections only open it.
  providers: [TenantScope, IdentityDrawer],
  host: { '(document:keydown.escape)': 'drawer.escape()' },
  imports: [
    EeLockComponent,
    MatSidenavModule,
    IdentityDrawerPanelComponent,
    MatButtonModule,
    MatFormFieldModule,
    MatIconModule,
    MatMenuModule,
    MatTooltipModule,
    MatInputModule,
    MatSelectModule,
    RouterLink,
    RouterLinkActive,
    RouterOutlet,
    LoadingIndicatorComponent,
    LoadFailedComponent,
    FormFieldComponent,
  ],
  templateUrl: './tenant-page.component.html',
  styleUrl: './tenant-page.component.scss',
})
export class TenantPageComponent {
  readonly id = input.required<string>();

  private readonly api = inject(ApiService);
  private readonly router = inject(Router);
  protected readonly scope = inject(TenantScope);
  protected readonly drawer = inject(IdentityDrawer);
  protected readonly me = inject(MeService);
  protected readonly tenants = inject(TenantsService);

  protected readonly loading = signal(true);
  // A tenant that could not be read: said, rather than a blank page.
  protected readonly loadError = signal('');

  // The active child segment drives the header (which search to show).
  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.router.url),
    ),
    { initialValue: this.router.url },
  );
  protected readonly section = computed(() => this.url().split('/').pop() ?? '');

  // Changing tenant keeps the section one is in: comparing the members of two
  // tenants is the usual reason to change. Not the danger zone, which nobody
  // should land in without having asked for it.
  protected readonly sameSection = computed(() => {
    const at = this.url().split('?')[0].split('/')[3] ?? '';
    return ['groups', 'members', 'rules', 'notifications'].includes(at) ? at : 'general';
  });

  // The closed field shows the mode alone: mat-select would otherwise take the
  // option's whole text, the explanation under it included.
  protected modeLabel(mode: string | undefined): string {
    return mode === 'SINGLE'
      ? $localize`:@@Exclusive:Exclusive`
      : $localize`:@@Cumulative:Cumulative`;
  }

  constructor() {
    // The id input is router-bound: it changes when navigating from one tenant
    // to another - reload, and drop the previous tenant's search.
    effect(() => this.load(this.id()));
    // Somebody else's write (CONSOLE-13), and only this organisation's.
    // OFFERED and not applied: the sections under here are forms, and one of
    // them is where somebody is typing.
    const live = inject(LiveChangesService);
    live.on('tenant', (change) => {
      if (change.targetId && change.targetId !== this.id()) return;
      live.offer(change, () => this.load(this.id()));
    });
    effect(() => {
      this.section();
      this.drawer.close();
      this.scope.filter.set('');
      this.scope.tagFilter.set('');
    });
  }

  private load(id: string): void {
    this.loading.set(true);
    this.loadError.set('');
    this.api.getTenant(id).subscribe({
      next: (tenant) => {
        this.scope.tenant.set(tenant);
        this.loading.set(false);
      },
      error: (e) => {
        if (!isRefusal(e)) this.loadError.set($localize`:@@Tenant_unread:Could not read the tenant: ${errorText(e)}:reason:`);
        this.loading.set(false);
      },
    });
  }

  protected retry(): void {
    this.load(this.id());
  }

}
