import { Service, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService, MobileTestAddress } from '../api.service';
import { MeService } from '../me.service';

// The phone test address (MOBILE-08), one state for the whole console: the
// shell's banner and the Mobile screen's section read the same signal, so they
// never disagree about whether the address is open.
//
// Read again when the live channel says a mobile setting moved (the shell
// subscribes), never on a timer. The one clock is local: at the end time the
// address closes on the gateway, and the state says so then without asking.
@Service()
export class TestAddressService {
  private readonly api = inject(ApiService);
  private readonly me = inject(MeService);

  // Who may read it: root and the application administrators, who own the
  // Mobile screen, on the Enterprise image. Anybody else is not asked, so no screen of theirs
  // carries a refused request.
  readonly mayRead = computed(() => this.me.enterprise() && (this.me.isRoot() || this.me.isAppAdmin()));

  // What the gateway said, or null when it cannot be read: the community
  // image (404) or a reader outside its perimeter (403). Nothing to show then.
  readonly state = signal<MobileTestAddress | null>(null);
  readonly open = computed(() => !!this.state()?.open);
  // The end time in unix seconds, as the zoned pipe takes it.
  readonly until = computed(() => seconds(this.state()?.expiresAt));

  private deadline?: ReturnType<typeof setTimeout>;

  read(): void {
    if (!this.mayRead()) return;
    this.api.mobileTestAddress().subscribe({
      next: (s) => this.set(isState(s) ? s : null),
      error: () => this.set(null),
    });
  }

  // Opening waits for the tunnel to answer: the caller shows its progress.
  openFor(minutes: number): Observable<MobileTestAddress> {
    return this.api.openMobileTestAddress(minutes).pipe(tap((s) => this.set(s)));
  }

  close(): Observable<MobileTestAddress> {
    return this.api.closeMobileTestAddress().pipe(tap((s) => this.set(s)));
  }

  private set(s: MobileTestAddress | null): void {
    this.state.set(s);
    clearTimeout(this.deadline);
    const end = seconds(s?.expiresAt);
    if (!s?.open || !end) return;
    // A local clock, not a read: the address is closed from that moment.
    // Past what a timer holds (about 24 days) it would fire at once: an
    // address open that long is not one this tab will see end.
    const wait = Math.max(0, end * 1000 - Date.now());
    if (wait > MAX_TIMER) return;
    this.deadline = setTimeout(
      () => this.state.update((v) => (v ? { ...v, open: false, address: undefined } : v)),
      wait,
    );
  }
}

// What a gateway that knows the endpoint answers; anything else (a page served
// in its place) is nothing to show.
function isState(s: unknown): s is MobileTestAddress {
  return typeof s === 'object' && s !== null && Array.isArray((s as MobileTestAddress).durations);
}

const MAX_TIMER = 2 ** 31 - 1;

function seconds(iso: string | undefined): number {
  const ms = iso ? Date.parse(iso) : NaN;
  return Number.isFinite(ms) ? Math.floor(ms / 1000) : 0;
}
