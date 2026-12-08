import { Component, computed, effect, inject, input, output, signal, untracked, viewChild } from "@angular/core";
import { HttpErrorResponse, httpResource } from "@angular/common/http";
import { COMMA, ENTER } from "@angular/cdk/keycodes";
import { FormField, disabled, form, max, min } from "@angular/forms/signals";
import {
  MatAutocompleteModule,
  MatAutocompleteSelectedEvent,
  MatAutocompleteTrigger,
} from "@angular/material/autocomplete";
import { MatButtonModule } from "@angular/material/button";
import { MatChipInputEvent, MatChipsModule } from "@angular/material/chips";
import { MatFormFieldModule } from "@angular/material/form-field";
import { MatIconModule } from "@angular/material/icon";
import { MatInputModule } from "@angular/material/input";
import { MatRadioModule } from "@angular/material/radio";
import { MatSlideToggleModule } from "@angular/material/slide-toggle";
import { RouterLink } from "@angular/router";
import { MatSnackBar } from "@angular/material/snack-bar";
import {
  ApiService,
  AppMail,
  IdentityApi,
  InternalAccess,
  InternalAccessCandidates,
  InternalAccessMode,
} from "../api.service";
import { errorText } from "../shared/http-error";

const MB = 1 << 20;

// Who may call the scheduler's API on the internal plane (SCHED-01), in the
// Scheduler's drawer: HOW a caller is recognised, then WHO gets in.
//
// The two answers are kept apart because they are two decisions. The mode
// says what a service has to present - nothing, a Meerkat token, its pod's
// ServiceAccount token - and the list is compared with the name that mode
// gives it. Each mode has its own list, kept while somebody switches between
// them: a token's name and a workload are not the same kind of name, and a
// list carried from one mode to the other would admit nobody.
//
// What neither decides is said under them, in one line, because it is the
// half people assume: the roles a task calls with are the ones it asks for,
// and the route it calls can be anybody's.
//
// An infrastructure administrator changes it; the Scheduler's other readers
// see it read-only. Read when the drawer opens: a form never reloads under
// somebody, and the save answers with what was stored.
@Component({
  selector: "app-scheduler-access",
  imports: [
    FormField,
    MatAutocompleteModule,
    MatButtonModule,
    MatChipsModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatRadioModule,
    MatSlideToggleModule,
    RouterLink,
  ],
  templateUrl: "./scheduler-access.component.html",
  styleUrl: "./scheduler-access.component.scss",
})
export class SchedulerAccessComponent {
  private readonly api = inject(ApiService);
  private readonly snack = inject(MatSnackBar);

  // Which API of the internal plane this drawer guards: the scheduler's, the
  // notifications' (NOTIF-05), application mail's (NOTIF-06) or the identity
  // API's, each with its own mode and list.
  readonly target = input<"schedules" | "notifications" | "mail" | "identity">("schedules");

  // The identity API carries a switch, saved with the access: off, the
  // internal plane lists nothing, whoever asks.
  private readonly identityStored = signal<IdentityApi | null>(null);
  protected readonly identity = signal({ enabled: false });
  protected readonly identityForm = form(this.identity, (p) => {
    disabled(p, () => !this.editable());
  });

  // Application mail carries three more answers, saved with the access: they
  // are the same decision - what the services may send through the relay.
  private readonly mailStored = signal<AppMail | null>(null);
  protected readonly mail = signal({ enabled: false, maxMb: 10, accountsOnly: false });
  protected readonly mailForm = form(this.mail, (p) => {
    disabled(p, () => !this.editable());
    min(p.maxMb, () => this.maxMbRange().min);
    max(p.maxMb, () => this.maxMbRange().max);
  });
  protected readonly maxMbRange = computed(() => {
    const s = this.mailStored();
    return s ? { min: 1, max: Math.floor(s.limitBytes / MB) } : { min: 1, max: 25 };
  });
  // Off, the mode and the list decide nothing: they stay out of sight.
  protected readonly showAccess = computed(() => {
    if (this.target() === "mail") return this.mail().enabled;
    if (this.target() === "identity") return this.identity().enabled;
    return true;
  });
  // Said to the screen that hosts the drawer, so it shows what was stored.
  readonly saved = output<AppMail>();

  // Said when the drawer may close: saved, or put down.
  readonly closed = output<void>();

  // What the gateway holds, as it answered.
  protected readonly stored = signal<InternalAccess | null>(null);
  protected readonly editable = computed(() => this.stored()?.editable ?? false);
  protected readonly modes = computed<InternalAccessMode[]>(
    () => this.stored()?.modes ?? ["none", "token"],
  );

  // The two choices, as a form; the lists beside them, one per mode.
  protected readonly draft = signal<{ mode: InternalAccessMode; who: "everyone" | "only" }>({
    mode: "none",
    who: "everyone",
  });
  protected readonly f = form(this.draft, (p) => {
    disabled(p, () => !this.editable());
  });
  private readonly lists = signal<Record<InternalAccessMode, string[]>>({
    none: [],
    token: [],
    cluster: [],
  });
  protected readonly callers = computed(() => this.lists()[this.draft().mode]);

  protected readonly saving = signal(false);
  protected readonly problem = signal("");

  constructor() {
    effect(() => {
      const target = this.target();
      untracked(() => {
        if (target === "mail") {
          this.api.appMail().subscribe({
            next: (m) => this.takeMail(m),
            error: (e: HttpErrorResponse) => this.problem.set(errorText(e, e.message)),
          });
          return;
        }
        if (target === "identity") {
          this.api.identityApi().subscribe({
            next: (i) => this.takeIdentity(i),
            error: (e: HttpErrorResponse) => this.problem.set(errorText(e, e.message)),
          });
          return;
        }
        (target === "notifications" ? this.api.notifyAccess() : this.api.internalAccess()).subscribe({
          next: (a) => this.take(a),
          error: (e: HttpErrorResponse) => this.problem.set(errorText(e, e.message)),
        });
      });
    });
  }

  private takeMail(m: AppMail): void {
    this.mailStored.set(m);
    this.mail.set({
      enabled: m.enabled,
      maxMb: Math.max(1, Math.round(m.maxBytes / MB)),
      accountsOnly: m.accountsOnly,
    });
    this.take(m.access);
  }

  private takeIdentity(i: IdentityApi): void {
    this.identityStored.set(i);
    this.identity.set({ enabled: i.enabled });
    this.take(i.access);
  }

  private take(a: InternalAccess): void {
    this.stored.set(a);
    this.draft.set({ mode: a.mode, who: a.callers.length ? "only" : "everyone" });
    this.lists.set({ none: [], token: [], cluster: [], [a.mode]: [...a.callers] });
  }

  // What the mode's list can offer, asked when the mode changes.
  private readonly candidatesRes = httpResource<InternalAccessCandidates>(() =>
    this.stored()
      ? `/api/settings/internal-access/candidates?mode=${this.draft().mode}` +
        (this.target() === "schedules" ? "" : `&for=${this.target()}`)
      : undefined,
  );
  protected readonly unavailable = computed(() => this.candidatesRes.value()?.unavailable ?? "");
  protected readonly query = signal("");
  protected readonly options = computed(() => {
    const q = this.query().trim().toLowerCase();
    const taken = new Set(this.callers());
    return (this.candidatesRes.value()?.candidates ?? []).filter(
      (c) => !taken.has(c) && (!q || c.toLowerCase().includes(q)),
    );
  });

  // The list's label and its one-line help, in the words of the mode.
  protected readonly listLabel = computed(() => {
    switch (this.draft().mode) {
      case "token":
        return $localize`:@@Access_list_tokens:Tokens`;
      case "cluster":
        return $localize`:@@Access_list_service_accounts:ServiceAccounts`;
      default:
        return $localize`:@@Access_list_services:Services`;
    }
  });
  protected readonly listHint = computed(() => {
    switch (this.draft().mode) {
      case "token":
        return $localize`:@@Access_list_tokens_hint:Internal tokens, by name`;
      case "cluster":
        return $localize`:@@Access_list_sa_hint:namespace/serviceaccount`;
      default:
        return $localize`:@@Access_list_services_hint:namespace/Kind/name, or a Docker service`;
    }
  });

  // None and everyone: the one combination whose consequence nobody guesses.
  protected readonly wideOpen = computed(
    () => this.draft().mode === "none" && this.draft().who === "everyone",
  );

  protected readonly dirty = computed(() => {
    const s = this.stored();
    if (!s) return false;
    const now = this.payload();
    return (
      now.mode !== s.mode || now.callers.join("\n") !== s.callers.join("\n") ||
      this.mailDirty() ||
      (this.identityStored() !== null && this.identity().enabled !== this.identityStored()!.enabled)
    );
  });
  private readonly mailDirty = computed(() => {
    const s = this.mailStored();
    if (!s) return false;
    const m = this.mail();
    return (
      m.enabled !== s.enabled ||
      m.accountsOnly !== s.accountsOnly ||
      m.maxMb !== Math.max(1, Math.round(s.maxBytes / MB))
    );
  });
  private readonly maxMbOK = computed(() => {
    const { min, max } = this.maxMbRange();
    const v = this.mail().maxMb;
    return this.target() !== "mail" || (Number.isInteger(v) && v >= min && v <= max);
  });
  protected readonly canSave = computed(
    () =>
      this.editable() &&
      this.dirty() &&
      !this.saving() &&
      this.maxMbOK() &&
      (!this.showAccess() || this.draft().who === "everyone" || this.callers().length > 0),
  );

  private payload(): { mode: InternalAccessMode; callers: string[] } {
    const { mode, who } = this.draft();
    return { mode, callers: who === "only" ? this.callers() : [] };
  }

  protected readonly separators = [ENTER, COMMA];
  private readonly trigger = viewChild(MatAutocompleteTrigger);

  protected add(event: MatChipInputEvent): void {
    // Enter on a highlighted suggestion reaches both the autocomplete and the
    // chip input: that key is pick()'s, which adds the whole name.
    if (this.trigger()?.panelOpen && this.trigger()?.activeOption) return;
    this.push(event.value);
    event.chipInput.clear();
    this.query.set("");
  }

  protected pick(event: MatAutocompleteSelectedEvent, input: HTMLInputElement): void {
    this.push(event.option.value as string);
    input.value = "";
    this.query.set("");
    event.option.deselect();
  }

  private push(raw: string): void {
    const name = raw.trim();
    const mode = this.draft().mode;
    if (!name || this.lists()[mode].includes(name)) return;
    this.lists.update((l) => ({ ...l, [mode]: [...l[mode], name] }));
  }

  protected remove(name: string): void {
    const mode = this.draft().mode;
    this.lists.update((l) => ({ ...l, [mode]: l[mode].filter((c) => c !== name) }));
  }

  protected save(): void {
    if (!this.canSave()) return;
    const { mode, callers } = this.payload();
    this.saving.set(true);
    this.problem.set("");
    if (this.target() === "mail") {
      const m = this.mail();
      this.api
        .setAppMail({ enabled: m.enabled, access: { mode, callers }, maxBytes: m.maxMb * MB, accountsOnly: m.accountsOnly })
        .subscribe({
          next: (stored) => {
            this.saving.set(false);
            this.takeMail(stored);
            this.snack.open($localize`:@@Application_mail_saved:Application mail saved`, undefined, {
              duration: 2500,
            });
            this.saved.emit(stored);
          },
          error: (e: HttpErrorResponse) => {
            this.saving.set(false);
            this.problem.set(errorText(e, e.message));
          },
        });
      return;
    }
    if (this.target() === "identity") {
      this.api.setIdentityApi(this.identity().enabled, mode, callers).subscribe({
        next: (stored) => {
          this.saving.set(false);
          this.takeIdentity(stored);
          this.snack.open($localize`:@@Identity_api_saved:Identity API saved`, undefined, { duration: 2500 });
          this.closed.emit();
        },
        error: (e: HttpErrorResponse) => {
          this.saving.set(false);
          this.problem.set(errorText(e, e.message));
        },
      });
      return;
    }
    const notifications = this.target() === "notifications";
    (notifications ? this.api.setNotifyAccess(mode, callers) : this.api.setInternalAccess(mode, callers)).subscribe({
      next: (a) => {
        this.saving.set(false);
        this.take(a);
        this.snack.open(
          notifications
            ? $localize`:@@Access_notifications_saved:Who may publish notifications saved`
            : $localize`:@@Access_saved:Access to the scheduler saved`,
          undefined,
          { duration: 2500 },
        );
        this.closed.emit();
      },
      error: (e: HttpErrorResponse) => {
        this.saving.set(false);
        this.problem.set(errorText(e, e.message));
      },
    });
  }
}
