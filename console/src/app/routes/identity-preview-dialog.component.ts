import { Component, computed, inject, signal } from '@angular/core';
import { MAT_DIALOG_DATA, MatDialogModule } from '@angular/material/dialog';
import { MatButtonModule } from '@angular/material/button';
import { MatExpansionModule } from '@angular/material/expansion';
import { MatIconModule } from '@angular/material/icon';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { ApiService, IdentityForward, IdentityPreview } from '../api.service';
import { errorText } from '../shared/http-error';

// What the route's identity forwarding actually sends upstream, for a FICTIONAL
// caller the server picks (never the real session, and never values chosen by
// the console: a signed preview is a real token). Opened from the Identity
// section, it previews the DRAFT config - no save needed.
export interface IdentityPreviewData {
  routeName: string;
  identity: IdentityForward;
  // Set on a UI route: the page is previewed too, its role names read
  // through the route's role mapping.
  page?: { roleMap?: Record<string, string> };
}

@Component({
  selector: 'app-identity-preview-dialog',
  imports: [
    MatButtonModule,
    MatDialogModule,
    MatExpansionModule,
    MatIconModule,
    MatProgressBarModule,
    MatTooltipModule,
  ],
  styleUrl: './identity-preview-dialog.component.scss',
  templateUrl: './identity-preview-dialog.component.html',
})
export class IdentityPreviewDialogComponent {
  private readonly api = inject(ApiService);
  private readonly snack = inject(MatSnackBar);
  private readonly input = inject<IdentityPreviewData>(MAT_DIALOG_DATA);

  protected readonly loading = signal(true);
  protected readonly error = signal('');
  protected readonly data = signal<IdentityPreview | null>(null);
  protected readonly claimsJson = computed(() => JSON.stringify(this.data()?.claims ?? {}, null, 2));

  constructor() {
    this.api.previewIdentity(this.input.routeName, this.input.identity, this.input.page).subscribe({
      next: (d) => {
        this.data.set(d);
        this.loading.set(false);
      },
      error: (err: unknown) => {
        this.error.set(
          errorText(err),
        );
        this.loading.set(false);
      },
    });
  }

  protected copy(text: string): void {
    void navigator.clipboard?.writeText(text);
    this.snack.open($localize`:@@Copied:Copied`, undefined, { duration: 1500 });
  }
}
