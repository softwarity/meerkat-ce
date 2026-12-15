import { Component, computed, effect, inject, signal } from '@angular/core';
import { tap } from 'rxjs';
import { LatestSave } from '../../shared/latest-save';
import { MatCardModule } from '@angular/material/card';
import { MatButtonModule } from '@angular/material/button';
import { EeLockComponent } from '../../shared/ee-lock.component';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatSlideToggleModule } from '@angular/material/slide-toggle';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { ApiService, BusinessAccess, Settings, UserFieldDef } from '../../api.service';
import { FormFieldComponent } from '../../shared/form-field.component';
import { BusinessAccessFormComponent } from '../business-access-form.component';
import { UserFieldsFormComponent } from '../user-fields-form.component';
import { FieldDefsComponent } from '../../model/field-defs.component';
import { MeService } from '../../me.service';
import { TenantScope } from '../tenant-scope';
import { TenantsService } from '../../shared/tenants.service';
import { ZonedDatePipe } from '../../shared/zoned-date.pipe';
import { errorText } from '../../shared/http-error';

// The tenant's General section (a child route of the tenant layout): identity,
// the organisation's own fields (MODEL-03) and working hours, committed
// together with Save. The layout owns the tenant
// signal - a save pushes the fresh copy back so the left nav's name follows.
@Component({
  selector: 'app-tenant-general',
  imports: [
    EeLockComponent,
    ZonedDatePipe,
    MatButtonModule,
    MatCardModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
    MatSlideToggleModule,
    MatTooltipModule,
    FormFieldComponent,
    BusinessAccessFormComponent,
    UserFieldsFormComponent,
    FieldDefsComponent,
  ],
  styleUrl: './tenant-general.component.scss',
  templateUrl: './tenant-general.component.html',
})
export class TenantGeneralComponent {
  private readonly api = inject(ApiService);
  private readonly tenants = inject(TenantsService);
  private readonly snack = inject(MatSnackBar);
  protected readonly scope = inject(TenantScope);
  // Root and the app-admins write an organisation's fields; its own
  // administrators read them - the services behind the gateway trust them.
  private readonly me = inject(MeService);
  protected readonly zone = this.me.timezone;
  protected readonly fieldsReadonly = computed(() => !this.me.isAppAdmin());
  // A tenant defines fields of its own only where there are several.
  protected readonly multiTenant = this.me.multiTenant;
  // Switching the tenant on or off is the application's decision (root, app
  // admin): its own administrators would be the ones to switch it back on.
  protected readonly enabledLock = computed(() =>
    this.me.isAppAdmin()
      ? ''
      : $localize`:@@Tenant_switch_app_admin_only:Only root or an app admin switches a tenant on or off`,
  );

  // Closing the tenant to the routes that do not name it is the application's
  // decision too: a restriction its own administrators lift restricts nobody.
  protected readonly restrictedLock = computed(() =>
    this.me.isAppAdmin()
      ? ''
      : $localize`:@@Tenant_restricted_app_admin_only:Only root or an app admin restricts a tenant`,
  );

  protected readonly saving = signal(false);
  private readonly settings = signal<Settings | null>(null);

  // Editable copies, re-seeded whenever the layout loads another tenant.
  protected readonly name = signal('');
  protected readonly enabled = signal(true);
  protected readonly description = signal('');
  protected readonly restricted = signal(false);
  protected readonly businessAccess = signal<BusinessAccess>({ inherited: true });
  protected readonly fields = signal<Record<string, string>>({});
  protected readonly ownFields = signal<UserFieldDef[]>([]);
  protected readonly ownValues = signal<Record<string, string>>({});
  protected readonly memberFields = signal<UserFieldDef[]>([]);
  // The values form draws a field once it has a name: one being typed has
  // nothing to fill yet.
  protected readonly namedOwnFields = computed(() => this.ownFields().filter((f) => f.name.trim() !== ''));
  // '' in the store means "default cumulative"; the select surfaces it as MULTIPLE.
  // Not edited here any more - the group mode moved to the Groups screen,
  // which is what it describes. It is still carried so a save round-trips the
  // whole organisation instead of blanking it.
  protected readonly groupMode = signal('MULTIPLE');

  protected readonly globalBusinessAccess = computed<BusinessAccess>(
    () => this.settings()?.businessAccess ?? { inherited: false },
  );

  protected readonly dirty = computed(() => {
    const t = this.scope.tenant();
    if (!t) return false;
    return (
      this.name().trim() !== t.name ||
      this.enabled() !== t.enabled ||
      this.description().trim() !== t.description ||
      this.restricted() !== !!t.restricted ||
      this.groupMode() !== (t.groupMode || 'MULTIPLE') ||
      JSON.stringify(sorted(this.fields())) !== JSON.stringify(sorted(t.fields ?? {})) ||
      JSON.stringify(this.ownFields()) !== JSON.stringify(t.ownFields ?? []) ||
      JSON.stringify(sorted(this.ownValues())) !== JSON.stringify(sorted(t.ownValues ?? {})) ||
      JSON.stringify(this.memberFields()) !== JSON.stringify(t.memberFields ?? [])
    );
  });

  constructor() {
    effect(() => this.seed());
    this.api.settings().subscribe({ next: (s) => this.settings.set(s) });
  }

  // The editable copies, from the tenant as stored.
  private seed(): void {
    const t = this.scope.tenant();
    if (!t) return;
    this.businessAccess.set(t.businessAccess);
    // The hours just saved themselves: what is being typed in the form above
    // is not theirs to throw away.
    if (this.hoursOnly) {
      this.hoursOnly = false;
      return;
    }
    this.name.set(t.name);
    this.enabled.set(t.enabled);
    this.description.set(t.description);
    this.restricted.set(!!t.restricted);
    this.groupMode.set(t.groupMode || 'MULTIPLE');
    this.fields.set(t.fields ?? {});
    this.ownFields.set(t.ownFields ?? []);
    this.ownValues.set(t.ownValues ?? {});
    this.memberFields.set(t.memberFields ?? []);
  }

  // Drops what was typed since the last save.
  protected cancel(): void {
    this.seed();
  }

  // The hours save themselves, at the end of each change, and ONLY themselves:
  // the tenant as stored with the new hours, so a name being typed above is
  // neither saved nor lost.
  private readonly hoursSave = new LatestSave();
  private hoursOnly = false;

  protected saveHours(): void {
    this.hoursSave.run(() => {
      const t = this.scope.tenant();
      if (!t) return null;
      return this.api.updateTenant({ ...t, businessAccess: this.businessAccess() }).pipe(
        tap({
          next: (saved) => {
            this.hoursOnly = true;
            this.scope.tenant.set(saved);
            this.tenants.replace(saved);
          },
          error: (err) => this.snack.open(errorText(err), undefined, { duration: 4000 }),
        }),
      );
    });
  }

  protected save(): void {
    const t = this.scope.tenant();
    if (!t) return;
    this.saving.set(true);
    this.api
      .updateTenant({
        ...t,
        name: this.name().trim(),
        enabled: this.enabled(),
        description: this.description().trim(),
        restricted: this.restricted(),
        groupMode: this.groupMode(),
        fields: this.fields(),
        ownFields: this.ownFields(),
        ownValues: this.ownValues(),
        memberFields: this.memberFields(),
      })
      .subscribe({
        next: (saved) => {
          this.saving.set(false);
          this.scope.tenant.set(saved);
          // And the rail's drawer, which shows the NAME: a stale one there is
          // worse than a stale entry, because nothing looks broken.
          this.tenants.replace(saved);
          this.snack.open($localize`:@@Tenant_NAME_saved:Tenant "${saved.name}:NAME:" saved`, undefined, { duration: 2500 });
        },
        error: (err) => {
          this.saving.set(false);
          this.snack.open(
            errorText(err),
            undefined,
            { duration: 4000 },
          );
        },
      });
  }
}

// Key order is not a change: the form rebuilds the object it edits.
function sorted(m: Record<string, string>): [string, string][] {
  return Object.entries(m).sort(([a], [b]) => a.localeCompare(b));
}
