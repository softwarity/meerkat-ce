import { Component, ElementRef, computed, inject, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatSnackBar } from '@angular/material/snack-bar';
import { MatTooltipModule } from '@angular/material/tooltip';
import { LoadingIndicatorComponent } from '@softwarity/loading-indicator';
import { LiveTopic, LivewireClient } from '@softwarity/livewire';
import { ApiService, LogEntry, LogLevel, LogsAnswer } from '../api.service';
import { MeService } from '../me.service';
import { zoned, zonedClock } from '../shared/zoned-date.pipe';
import { errorText, isRefusal } from '../shared/http-error';
import { LoadFailedComponent } from '../shared/load-failed.component';
import { saveText } from '../shared/save-text';

// How many lines the screen keeps: what the gateway keeps.
const KEPT = 5000;

const LEVELS: LogLevel[] = ['debug', 'info', 'warn', 'error'];

// The gateway's own log, live (OBS-03).
//
// What the node that answered wrote about itself, read from its buffer: the
// gateway keeps each line structured, so whatever its output format (text,
// JSON, OTel) the screen gets fields and lays them out. The socket only says
// that lines were written; the screen then asks for what came after the last
// one it holds.
//
// The level is the installation's, turned here for every node. One more
// talkative than the startup level goes back on its own after half an hour.
@Component({
  selector: 'app-logs-page',
  imports: [
    MatButtonModule,
    MatButtonToggleModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatSelectModule,
    MatTooltipModule,
    LoadingIndicatorComponent,
    LoadFailedComponent,
  ],
  styleUrl: './logs-page.component.scss',
  templateUrl: './logs-page.component.html',
})
export class LogsPageComponent {
  private readonly api = inject(ApiService);
  private readonly zone = inject(MeService).timezone;
  private readonly snack = inject(MatSnackBar);

  protected readonly levels = LEVELS;
  protected readonly loading = signal(true);
  // The last read failed: said above the lines held, which are not all
  // there is.
  protected readonly loadError = signal('');
  protected readonly entries = signal<LogEntry[]>([]);
  protected readonly state = signal<LogsAnswer | undefined>(undefined);

  // The filters, all on the screen's side: the gateway keeps five thousand
  // lines, which a browser filters faster than a round trip.
  protected readonly shown = signal<LogLevel[]>([...LEVELS]);
  protected readonly search = signal('');
  // Following the newest line, until somebody scrolls up to read.
  protected readonly following = signal(true);
  protected readonly open = signal<number | undefined>(undefined);

  protected readonly filtered = computed(() => {
    const levels = new Set(this.shown());
    const needle = this.search().trim().toLowerCase();
    return this.entries().filter(
      (e) => levels.has(e.level) && (!needle || this.text(e).toLowerCase().includes(needle)),
    );
  });

  // When a talkative level goes back: the hour it does, not a countdown that
  // a timer would have to keep redrawing.
  protected readonly revertsIn = computed(() => {
    const until = Date.parse(this.state()?.until ?? '');
    if (isNaN(until)) return '';
    const at = zoned(until / 1000, this.zone(), 'time');
    return $localize`:@@Logs_back_at:Resets to ${this.state()?.startup}:level: at ${at}:time:`;
  });

  private readonly scroller = viewChild<ElementRef<HTMLElement>>('scroller');
  private last = 0;
  private reading = false;
  private again = false;

  constructor() {
    this.read();
    new LiveTopic(inject(LivewireClient), 'logs')
      .open(null)
      .pipe(takeUntilDestroyed())
      .subscribe(() => this.read());
  }

  // What came after the last line held. One read at a time: a burst of lines
  // while one is in flight is one more read after it, not one each.
  private read(): void {
    if (this.reading) {
      this.again = true;
      return;
    }
    this.reading = true;
    this.api.logs(this.last).subscribe({
      next: (a) => {
        // A restarted gateway numbers from one again: start over.
        const restarted = a.last < this.last;
        this.state.set(a);
        const got = a.entries ?? [];
        const fresh = restarted ? got : got.filter((e) => e.seq > this.last);
        this.last = a.last;
        if (restarted || fresh.length) {
          this.entries.update((held) => (restarted ? fresh : [...held, ...fresh]).slice(-KEPT));
          if (this.following()) queueMicrotask(() => this.toBottom());
        }
        this.loadError.set('');
        this.done();
      },
      error: (e) => {
        if (!isRefusal(e)) this.loadError.set($localize`:@@Logs_unread:Could not read the log: ${errorText(e)}:reason:`);
        this.done();
      },
    });
  }

  protected retry(): void {
    this.read();
  }

  private done(): void {
    this.loading.set(false);
    this.reading = false;
    if (this.again) {
      this.again = false;
      this.read();
    }
  }

  protected setLevel(level: LogLevel): void {
    this.api.setLogLevel(level).subscribe({
      next: (s) => {
        this.state.update((a) => (a ? { ...a, ...s, until: s.until } : a));
      },
      error: (err) =>
        this.snack.open(errorText(err), undefined, {
          duration: 4000,
        }),
    });
  }

  // Scrolling up to read stops the following; coming back down resumes it.
  protected scrolled(): void {
    const el = this.scroller()?.nativeElement;
    if (!el) return;
    this.following.set(el.scrollHeight - el.scrollTop - el.clientHeight < 24);
  }

  protected follow(): void {
    this.following.set(true);
    this.toBottom();
  }

  private toBottom(): void {
    const el = this.scroller()?.nativeElement;
    if (el) el.scrollTop = el.scrollHeight;
  }

  protected toggle(e: LogEntry): void {
    this.open.update((s) => (s === e.seq ? undefined : e.seq));
  }

  // The clock in the reader's zone; the whole moment on hover.
  protected time(e: LogEntry): string {
    const ms = new Date(e.time).getTime();
    return isNaN(ms) ? '' : zonedClock(ms, this.zone());
  }

  protected moment(e: LogEntry): string {
    const ms = new Date(e.time).getTime();
    return isNaN(ms) ? '' : zoned(ms / 1000, this.zone(), 'long');
  }

  protected attrs(e: LogEntry): { key: string; value: string }[] {
    return Object.entries(e.attrs ?? {}).map(([key, v]) => ({
      key,
      value: typeof v === 'string' ? v : JSON.stringify(v),
    }));
  }

  private text(e: LogEntry): string {
    return [e.message, e.traceId ?? '', ...this.attrs(e).map((a) => `${a.key}=${a.value}`)].join(' ');
  }

  // The lines shown, one JSON object each: what a collector or `jq` reads.
  protected download(): void {
    const body = this.filtered()
      .map((e) => JSON.stringify(e))
      .join('\n');
    saveText(`meerkat-${this.state()?.node ?? 'logs'}.jsonl`, body + '\n', 'application/x-ndjson');
  }
}
