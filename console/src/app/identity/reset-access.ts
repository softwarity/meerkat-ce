import { MatDialog } from '@angular/material/dialog';
import { MatSnackBar } from '@angular/material/snack-bar';
import { firstValueFrom, Observable } from 'rxjs';
import { ApiService, Edition, PasswordReset } from '../api.service';
import { errorText } from '../shared/http-error';

// Why the person signed in cannot reset this account's password, or '' when
// they can. Only root hands out a temporary password; anybody else's reset is
// the link mailed to the person, so without an address or a relay there is
// nothing the button could do, and it says so before the click.
export function resetLockReason(isRoot: boolean, email: string, edition: Edition | undefined): string {
  if (isRoot) return '';
  if (!email) {
    return $localize`:@@Reset_needs_an_email:No e-mail address to mail a reset link to: only root can give a temporary password`;
  }
  if (edition && !edition.mailReady) {
    return $localize`:@@No_link_can_be_mailed_WHY:No link can be mailed: ${edition.mailWhy}:WHY:.`;
  }
  return '';
}

// A password reset, from the account drawer or the members table (AUTH-25):
// the person's way back in is chosen first - a temporary password shown once,
// or a link mailed to them - then the reset is made that way and its outcome
// shown. reset is the call, told which of the two was chosen. mailOnly: the
// person signed in is not root, so the link is the only way and the dialog
// only confirms it.
export async function resetAccess(
  api: ApiService,
  dialog: MatDialog,
  snack: MatSnackBar,
  target: { username: string; email: string },
  reset: (byMail: boolean) => Observable<PasswordReset>,
  mailOnly = false,
): Promise<void> {
  const [edition, { ResetChoiceDialogComponent }] = await Promise.all([
    firstValueFrom(api.edition()),
    import('./reset-choice-dialog.component'),
  ]);
  const choice = await firstValueFrom(
    dialog
      .open(ResetChoiceDialogComponent, {
        width: '520px',
        data: { ...target, mailReady: !!edition.mailReady, mailWhy: edition.mailWhy, mailOnly },
      })
      .afterClosed(),
  );
  if (choice !== 'show' && choice !== 'mail') return;
  reset(choice === 'mail').subscribe({
    next: async ({ password, email, validHours }) => {
      if (choice === 'mail') {
        snack.open($localize`:@@Reset_link_mailed_EMAIL:Reset link mailed to ${email}:EMAIL:`, undefined, { duration: 4000 });
        return;
      }
      const { PasswordDialogComponent } = await import('./password-dialog.component');
      dialog.open(PasswordDialogComponent, { data: { username: target.username, password, validHours } });
    },
    error: (e: { error?: { error?: string } }) =>
      snack.open(errorText(e, $localize`:@@Reset_failed:Reset failed`), undefined, { duration: 5000 }),
  });
}
