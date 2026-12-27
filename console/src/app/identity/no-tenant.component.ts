import { Component, inject } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatIconModule } from '@angular/material/icon';
import { TenantsService } from '../shared/tenants.service';

// Where /tenants lands when there is no tenant to forward to.
@Component({
  selector: 'app-no-tenant',
  imports: [MatButtonModule, MatIconModule],
  styles: [
    `
      :host {
        display: flex;
        flex-direction: column;
        align-items: center;
        justify-content: center;
        gap: 8px;
        height: 100%;
        color: var(--mat-sys-on-surface-variant);
      }
    `,
  ],
  template: `
    <p i18n="@@No_tenant_yet">No tenant yet</p>
    <button matButton="tonal" (click)="tenants.create()" any-role="root tenant-creator">
      <mat-icon>add</mat-icon>
      <ng-container i18n="@@New_tenant">New tenant</ng-container>
    </button>
  `,
})
export class NoTenantComponent {
  protected readonly tenants = inject(TenantsService);
}
