import { Component, computed, inject, model, output, signal } from '@angular/core';
import { HttpErrorResponse, httpResource } from '@angular/common/http';
import { FormField, form } from '@angular/forms/signals';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatChipsModule } from '@angular/material/chips';
import { MatExpansionModule } from '@angular/material/expansion';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatTabsModule } from '@angular/material/tabs';
import { ApiService, AppMail, AppMailMessage, Edition } from '../api.service';
import { SchedulerAccessComponent } from '../scheduler/scheduler-access.component';
import { pickFiles } from '../shared/file-pick';
import { errorText } from '../shared/http-error';
import { devDocsUrl } from '../shared/dev-docs';
import { SnippetComponent } from '../shared/snippet.component';

const SAMPLE_TEXT = `Hello,

Your invoice for November is attached.
Amount: 1 240.00 EUR, due on 2026-12-31.`;

const SAMPLE_HTML = `<h1 style="color:$theme.primary">Your invoice is ready</h1>
<p>November, 1 240.00 EUR. The PDF is attached.</p>
<a href="https://portal.example.com/account"
   style="background:$theme.primary;color:$theme.onPrimary;padding:10px 18px">
  Open my account</a>`;

// Application mail (NOTIF-06), in the Mail relay's drawer: the services
// behind the gateway send e-mail through the relay, from the internal plane.
//
// Two things an operator comes here for, one tab each: who may send (Access -
// the scheduler's own access form, aimed at this API, with the switch and the
// limits), and a real message to see it work (Try it), which shows beside the
// form the call a service would make for the same message. What a service
// writes is described in the developer docs, a link away.
//
// The theme tokens have their own panel, opened beside the drawer: they need
// an explanation - why a colour has to be written into the message - and a
// list long enough to push the form off the screen if it sat in it.
@Component({
  selector: 'app-application-mail',
  imports: [
    FormField,
    MatButtonModule,
    MatButtonToggleModule,
    MatChipsModule,
    MatExpansionModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatTabsModule,
    SchedulerAccessComponent,
    SnippetComponent,
  ],
  templateUrl: './application-mail.component.html',
  styleUrl: './application-mail.component.scss',
})
export class ApplicationMailComponent {
  private readonly api = inject(ApiService);

  // The tokens panel, opened from here and drawn here; the page widens its
  // drawer for it.
  readonly tokensOpen = model(false);
  readonly closed = output<void>();
  // Said when the setting was saved, so the page's button shows it.
  readonly saved = output<AppMail>();

  protected readonly settings = httpResource<AppMail>(() => '/api/settings/mail-relay/application');
  protected readonly tokens = computed(() => this.settings.value()?.tokens ?? []);

  // The internal plane, by the name a service reaches it under from inside
  // the cluster, as the scheduler's panel names it.
  private readonly editionRes = httpResource<Edition>(() => '/api/edition');
  protected readonly endpoint = computed(() => {
    const e = this.editionRes.value();
    const origin = e?.internalOrigin || `http://meerkat:${e?.internalPort || '7070'}`;
    return origin + (this.settings.value()?.path ?? '/api/mail');
  });
  // What a service writes is described in the developer docs.
  protected readonly apiDocs = devDocsUrl('mail');

  protected onSaved(m: AppMail): void {
    this.settings.reload();
    this.saved.emit(m);
  }

  // ---- Try it ----

  protected readonly draft = signal({
    to: '',
    subject: 'Your invoice for November',
    format: 'text' as 'text' | 'html',
    text: SAMPLE_TEXT,
    html: SAMPLE_HTML,
    replyTo: '',
    fromName: '',
  });
  protected readonly f = form(this.draft);
  protected readonly files = signal<File[]>([]);
  protected readonly sending = signal(false);
  protected readonly problem = signal('');
  protected readonly outcome = signal('');

  private readonly recipients = computed(() =>
    this.draft()
      .to.split(/[,;\s]+/)
      .map((s) => s.trim())
      .filter(Boolean),
  );

  // The message as a service would write it: what Send posts, and what the
  // snippet shows.
  private message(): AppMailMessage {
    const d = this.draft();
    const m: AppMailMessage = { to: this.recipients(), subject: d.subject.trim() };
    if (d.format === 'html') m.html = d.html;
    else m.text = d.text;
    if (d.replyTo.trim()) m.replyTo = d.replyTo.trim();
    if (d.fromName.trim()) m.fromName = d.fromName.trim();
    return m;
  }

  protected readonly canSend = computed(() => {
    const d = this.draft();
    const body = d.format === 'html' ? d.html : d.text;
    return !this.sending() && this.recipients().length > 0 && !!d.subject.trim() && !!body.trim();
  });

  // The same call, as a service makes it. The content type says what is
  // sent: JSON for a message alone, multipart for a message and its files.
  protected readonly call = computed(() => {
    const head = `curl -X POST ${this.endpoint()} \\\n  -H "Authorization: Bearer $TOKEN" \\\n`;
    const files = this.files();
    if (!files.length) return head + `  -H "Content-Type: application/json" --data @mail.json`;
    return (
      head +
      `  -F "message=@mail.json;type=application/json"` +
      files.map((a) => ` \\\n  -F "attachments=@${a.name}${a.type ? ';type=' + a.type : ''}"`).join('')
    );
  });
  protected readonly payload = computed(() => JSON.stringify(this.message(), null, 2));

  protected async attach(): Promise<void> {
    const picked = await pickFiles({ multiple: true });
    this.files.update((list) => [...list, ...picked.filter((a) => !list.some((b) => b.name === a.name))]);
  }

  protected detach(name: string): void {
    this.files.update((list) => list.filter((a) => a.name !== name));
  }

  protected sizeOf(a: File): string {
    return a.size >= 1 << 20 ? `${(a.size / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(a.size / 1024))} kB`;
  }

  protected send(): void {
    if (!this.canSend()) return;
    this.sending.set(true);
    this.problem.set('');
    this.outcome.set('');
    this.api.tryAppMail(this.message(), this.files()).subscribe({
      next: (sent) => {
        this.sending.set(false);
        const at = new Date().toLocaleTimeString();
        const to = sent.accepted.join(', ');
        this.outcome.set($localize`:@@App_mail_accepted:Accepted by the relay at ${at}:TIME: for ${to}:TO:`);
      },
      error: (e: HttpErrorResponse) => {
        this.sending.set(false);
        this.problem.set(errorText(e, e.message));
      },
    });
  }
}
