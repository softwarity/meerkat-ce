import { HttpErrorResponse } from '@angular/common/http';
import { Component, inject, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatCardModule } from '@angular/material/card';
import { MatSnackBar } from '@angular/material/snack-bar';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { firstValueFrom } from 'rxjs';
import { ApiService, BusinessAccess, Settings } from '../api.service';
import { MatIconModule } from '@angular/material/icon';
import { MatSlideToggleModule } from '@angular/material/slide-toggle';
import { MeService } from '../me.service';
import { DialogsService } from '../shared/dialogs.service';
import { EeLockComponent } from '../shared/ee-lock.component';
import { BusinessAccessFormComponent } from '../identity/business-access-form.component';
import { LiveChangesService } from '../shared/live-changes.service';
import { errorText, isRefusal } from '../shared/http-error';
import { LoadFailedComponent } from '../shared/load-failed.component';

// Application-level General settings (root only): the GLOBAL working hours, the
// value every tenant inherits unless it overrides. Saved through
// updateSettings, which reads the other fields again just before writing. Two things are deliberately NOT here: the group
// mode (RBAC-03), a per-tenant call, and the session TTL, which is a security
// policy and lives on the Security page.
@Component({
  selector: 'app-general-page',
  imports: [
    MatButtonModule,
    MatCardModule,
    LoadingIndicatorComponent,
    LoadFailedComponent,
    BusinessAccessFormComponent,
    EeLockComponent,
    MatIconModule,
    MatSlideToggleModule,
  ],
  styleUrl: './general-page.component.scss',
  templateUrl: './general-page.component.html',
})
export class GeneralPageComponent {
  private readonly api = inject(ApiService);
  private readonly snack = inject(MatSnackBar);

  private readonly me = inject(MeService);
  private readonly dialogs = inject(DialogsService);

  protected readonly loading = signal(true);
  // Settings that could not be read are not blank ones: the form stays away,
  // or saving it would write the blanks over the real hours.
  protected readonly loadError = signal('');
  protected readonly saving = signal(false);
  protected readonly switching = signal(false);
  protected readonly multiTenant = this.me.multiTenant;
  private readonly settings = signal<Settings | null>(null);

  protected readonly businessAccess = signal<BusinessAccess>({ inherited: false });

  constructor() {
    this.load();
    // Somebody else's write (CONSOLE-13). OFFERED and not applied: this screen
    // is a form, and reloading it under somebody typing would throw their work
    // away for news they did not ask for. The same bargain the 409 does from
    // the other end - see stale.interceptor.ts.
    const live = inject(LiveChangesService);
    live.on('settings', (change) => {
      // What is stored moved: the screen's copy follows at once (it is what a
      // block compares its numbers with), the form only if asked.
      this.api.settings().subscribe({ next: (s) => this.settings.set(s), error: () => undefined });
      live.offer(change, () => this.load());
    });
  }

  private load(): void {
    this.api.settings().subscribe({
      next: (s) => {
        this.settings.set(s);
        this.businessAccess.set(s.businessAccess ?? { inherited: false });
        this.loadError.set('');
        this.loading.set(false);
      },
      error: (e) => {
        if (!isRefusal(e)) this.loadError.set($localize`:@@Settings_unread:Could not read the settings: ${errorText(e)}:reason:`);
        this.loading.set(false);
      },
    });
  }

  protected retry(): void {
    this.loading.set(true);
    this.load();
  }

  protected save(): void {
    const s = this.settings();
    if (!s || this.loadError()) return;
    this.saving.set(true);
    this.api
      .updateSettings({ businessAccess: { ...this.businessAccess(), inherited: false } })
      .subscribe({
        next: (saved) => {
          this.settings.set(saved);
          this.saving.set(false);
          this.snack.open($localize`:@@Settings_saved:Settings saved`, undefined, { duration: 2500 });
        },
        error: (err: unknown) => {
          this.saving.set(false);
          this.snack.open(
            errorText(err, $localize`:@@Save_failed:Save failed`),
            undefined,
            { duration: 4000 },
          );
        },
      });
  }

  // Switching the shape of the installation. Going DOWN is the dangerous
  // direction and the only one that asks: organisations stop being served,
  // which cuts access for everyone in them - so the confirmation counts them
  // rather than saying "are you sure".
  //
  // The classes on <body> are refreshed rather than the page reloaded: the
  // mode is read per request server-side, so the switch is already in force by
  // the time this returns.
  protected async setTenancy(multi: boolean): Promise<void> {
    if (!multi) {
      const ok = await this.dialogs.confirm({
        title: $localize`:@@Serve_one_organisation:Serve a single tenant?`,
        message: $localize`:@@Serve_one_organisation_message:The other tenants are no longer served and their users lose access. Nothing is deleted: switching back restores them.`,
        confirmLabel: $localize`:@@Switch:Switch`,
        danger: true,
      });
      if (!ok) return;
    }
    this.switching.set(true);
    // Under a license for one tenant the mode decides the watermark, which is
    // part of the page the console was loaded with.
    const before = await firstValueFrom(this.api.edition());
    this.api.setTenancy(multi ? 'multi' : 'single').subscribe({
      next: (e) => {
        if (!e.notice !== !before.notice) location.reload();
        void this.me.refreshEdition().then(() => this.switching.set(false));
        this.snack.open($localize`:@@Saved:Saved`, undefined, { duration: 2000 });
      },
      error: (e: HttpErrorResponse) => {
        this.switching.set(false);
        this.snack.open(errorText(e, $localize`:@@Save_failed:Save failed`), undefined, { duration: 4000 });
      },
    });
  }
}
