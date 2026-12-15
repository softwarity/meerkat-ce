import { booleanAttribute, Component, computed, inject, input, LOCALE_ID, output } from '@angular/core';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSlideToggleModule } from '@angular/material/slide-toggle';
import { RangeSlider } from '@softwarity/sliders';
import { TimezoneSelectComponent } from '@softwarity/timezone-select';
import { DateTime, Info } from 'luxon';
import { BusinessAccess, DayRange } from '../api.service';

// Working-hours editor with the inherit toggle (TENANT-04, archway's
// BusinessAccessCtrl pattern): while inherited, the fields are disabled and
// display the inherited value; switching off inheritance seeds the override
// from it. The timezone comes first (browser default): each DAY is a row whose
// hour ranges are set in that local timezone, on one track from midnight to
// midnight - several ranges per day (split days), by the quarter of an hour,
// read back in text beside it with the UTC equivalent. The server always evaluates
// in UTC. Rows start on the locale's first day of week. Controlled component -
// value in, every edit emits a fresh value.
@Component({
  selector: 'app-business-access-form',
  imports: [
    MatFormFieldModule,
    MatInputModule,
    MatSlideToggleModule,
    RangeSlider,
    TimezoneSelectComponent,
  ],
  styleUrl: './business-access-form.component.scss',
  templateUrl: './business-access-form.component.html',
})
export class BusinessAccessFormComponent {
  readonly value = input.required<BusinessAccess>();
  // What this level inherits from (the level above), used for display while
  // inherited and to seed an override. Absent at the top (global) level.
  readonly inherited = input<BusinessAccess>({ inherited: false });
  // topLevel = the global level: no level above, so no inherit toggle - the
  // fields are always editable.
  readonly topLevel = input(false);
  // What the toggle says instead of "Inherited (tz)": an account's own window
  // has nothing to inherit, only "none of its own".
  readonly inheritText = input<string>();
  // A member's window also bounds by dates (from, until), which hold whether
  // its hours are its own or its organisation's.
  readonly withDates = input(false, { transform: booleanAttribute });
  readonly valueChange = output<BusinessAccess>();
  // A change that is DONE: a range let go of, a timezone picked, a date set,
  // the inheritance switched. The hours are saved on it, with no button: a
  // drag emits a value at every step, and only its end is a decision.
  readonly committed = output<BusinessAccess>();
  // What was last emitted: what a finished drag commits.
  private last: BusinessAccess | null = null;

  private emit(value: BusinessAccess, done = true): void {
    this.last = value;
    this.valueChange.emit(value);
    if (done) this.committed.emit(value);
  }

  // The track let go of what it was dragging, or a key changed it.
  protected commit(): void {
    if (this.last) this.committed.emit(this.last);
  }

  private readonly locale = inject(LOCALE_ID);
  private readonly browserTz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

  // Full localized weekday names (Monday-first, matching the 1..7 ISO codes),
  // and the row order starting on the locale's first day of week.
  private readonly dayNames = Info.weekdays('long', { locale: this.locale });
  protected readonly weekDays = (() => {
    const start = Info.getStartOfWeek({ locale: this.locale }) || 1;
    return Array.from({ length: 7 }, (_, i) => ((start - 1 + i) % 7) + 1);
  })();

  protected dayLabel(d: number): string {
    const name = this.dayNames[d - 1] ?? String(d);
    return name.charAt(0).toLocaleUpperCase(this.locale) + name.slice(1);
  }

  protected readonly shown = computed<BusinessAccess>(() =>
    !this.topLevel() && this.value().inherited ? this.inherited() : this.value(),
  );
  protected readonly dim = computed(() => !this.topLevel() && this.value().inherited);
  protected readonly displayTz = computed(() => this.shown().timezone || this.browserTz);

  // A day's ranges, earliest first. Mutations address ranges by reference.
  protected rangesFor(day: number): DayRange[] {
    return (this.shown().days ?? [])
      .filter((r) => r.day === day)
      .sort((a, b) => a.from.localeCompare(b.from));
  }

  // The day's ranges as the track reads them: minutes since midnight. The
  // last minute of the day stands for its end, so 23:59 is the end of the
  // track and comes back as 23:59.
  protected minutesFor(day: number): [number, number][] {
    return this.rangesFor(day).map((r) => [minutes(r.from), minutes(r.to)]);
  }

  // What the track holds after a drag, an added or a removed range.
  protected setRanges(day: number, ranges: [number, number][] | null): void {
    const others = (this.shown().days ?? []).filter((r) => r.day !== day);
    const mine = (ranges ?? []).map(([from, to]) => ({ day, from: clock(from), to: clock(to) }));
    this.emitDays([...others, ...mine], this.displayTz(), false);
  }

  protected readonly clock = clock;

  protected summary(day: number): string {
    return this.rangesFor(day).map((r) => `${r.from} - ${r.to}`).join(', ');
  }

  protected utcSummary(day: number): string {
    const tz = this.displayTz();
    return this.rangesFor(day).map((r) => `${utcTime(r.from, tz)} - ${utcTime(r.to, tz)}`).join(', ') + ' UTC';
  }

  protected inheritLabel(): string {
    const text = this.inheritText();
    if (text) return text;
    const tz = this.inherited().timezone || 'UTC';
    return $localize`:@@Inherited_TZ:Inherited (${tz}:TZ:)`;
  }

  protected toggleInherited(inherited: boolean): void {
    if (inherited) {
      this.emit({ inherited: true });
    } else {
      // Seed the override from the inherited value so editing starts from it;
      // an inherited value with no timezone lands on the browser's.
      const seed = this.inherited();
      this.emit({ ...seed, timezone: seed.timezone || this.browserTz, inherited: false });
    }
  }

  // The dates ride on the value as it is, inherited or not: they bound the
  // member's access in both cases.
  protected patchDate(key: 'dateFrom' | 'dateTo', v: string): void {
    this.emit({ ...this.value(), [key]: v || undefined });
  }

  protected patchTimezone(tz: string): void {
    this.emitDays(this.shown().days ?? [], tz);
  }

  // Every edit pins the effective timezone so the first change persists the
  // browser default the hours were entered in.
  private emitDays(days: DayRange[], tz = this.displayTz(), done = true): void {
    const { dateFrom, dateTo } = this.value();
    this.emit({ ...this.shown(), timezone: tz, inherited: false, days, dateFrom, dateTo }, done);
  }
}

// "09:30" -> 570; the last minute of the day is the end of the track.
function minutes(time: string): number {
  const [hour, minute] = time.split(':').map(Number);
  if (isNaN(hour) || isNaN(minute)) return 0;
  const m = hour * 60 + minute;
  return m >= 1439 ? 1440 : m;
}

// 570 -> "09:30"; the end of the track is the last minute a time can say.
function clock(m: number): string {
  if (m >= 1440) return '23:59';
  const hour = Math.floor(m / 60);
  return `${String(hour).padStart(2, '0')}:${String(Math.round(m - hour * 60)).padStart(2, '0')}`;
}

// "09:00" wall-clock today in tz -> "HH:MM" in UTC (DST-correct for today).
function utcTime(time: string, tz: string): string {
  const [hour, minute] = time.split(':').map(Number);
  if (isNaN(hour) || isNaN(minute)) return '';
  const dt = DateTime.now().setZone(tz).set({ hour, minute });
  return dt.isValid ? dt.toUTC().toFormat('HH:mm') : '';
}
