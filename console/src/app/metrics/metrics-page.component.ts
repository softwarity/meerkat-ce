import { DecimalPipe } from '@angular/common';
import { Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { MatIconModule } from '@angular/material/icon';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MatTooltipModule } from '@angular/material/tooltip';
import { MatRippleModule } from '@angular/material/core';
import { LiveWindowDataSource } from '@softwarity/livewire';
import { throttleTime } from 'rxjs';
import type { EChartsCoreOption } from 'echarts/core';

// A colour for a chart that paints from code. The canvas knows nothing of
// CSS: a token, or a light-dark() pair, is resolved here to the colour it
// comes to under the scheme in force - which is why every option below reads
// the scheme first, and is drawn again when it turns.
function paint(css: string): string {
  if (typeof document === 'undefined') return css;
  const probe = document.createElement('span');
  probe.style.color = css;
  document.body.appendChild(probe);
  const colour = getComputedStyle(probe).color;
  probe.remove();
  return colour || css;
}
import { ChartComponent } from './chart.component';
import { ColorSchemeService } from '../shared/color-scheme.service';
import {
  EndpointsAnswer,
  quantile,
  sumBuckets,
  TrafficSample,
  TrafficService,
} from './traffic.service';
import { MeService } from '../me.service';
import { zoned } from '../shared/zoned-date.pipe';

// What the gateway has actually served (OBS-01).
//
// The console has always shown what is CONFIGURED. This is the other half, and
// the one somebody is looking at when they are on call: a route that is
// failing and a route nobody calls look identical in a configuration.
//
// Fed by the live channel rather than polled: the gateway pushes an interval
// every five seconds, and what crosses the socket is one row a tick because a
// sample never changes once measured.
@Component({
  selector: 'app-metrics-page',
  imports: [
    MatRippleModule,
    ChartComponent,
    DecimalPipe,
    MatButtonToggleModule,
    MatIconModule,
    MatTooltipModule,
  ],
  templateUrl: './metrics-page.component.html',
  styleUrl: './metrics-page.component.scss',
})
export class MetricsPageComponent {
  private readonly traffic = inject(TrafficService);
  // Read by the options: a chart is painted in resolved colours, so it is
  // drawn again when the scheme turns.
  private readonly scheme = inject(ColorSchemeService);
  private readonly zone = inject(MeService).timezone;

  // Built here rather than in the service, and that is the library's own rule:
  // the source repaints the view it was created in, so one built outside a
  // component has nobody to answer.
  protected readonly source = new LiveWindowDataSource<TrafficSample>(
    () => this.traffic.resync(),
    200,
  );
  private readonly rows = toSignal(this.source.changes, { initialValue: [] });

  private readonly destroyRef = inject(DestroyRef);
  private readonly perEndpoint = signal<EndpointsAnswer>({});

  constructor() {
    this.source.reset((offset, limit) => this.traffic.window(offset, limit));
    // The endpoint ranking is read again when TRAFFIC arrives - a sample the
    // live channel pushes with requests in it - at most once in fifteen
    // seconds. Not on a timer: a gateway serving nothing has nothing new to
    // rank, and the channel already says when it serves something.
    //
    // Whether or not a route is open, for the reason the timer had: a deduced
    // endpoint appears with the traffic, so a route that went quiet at page
    // load would otherwise never grow the chevron that opens it.
    this.loadEndpoints();
    this.traffic
      .served()
      .pipe(throttleTime(15_000, undefined, { leading: true, trailing: true }), takeUntilDestroyed(this.destroyRef))
      .subscribe(() => this.loadEndpoints());
  }

  // Asked for over the period the table is DRAWING, so a route's endpoints add
  // up to the route's own row. They used to be totals since the gateway
  // started, and a reader was left with a row saying one failure over the last
  // seventeen minutes and three failing endpoints under it.
  private loadEndpoints() {
    const from = this.samples()[0];
    this.traffic
      .endpoints(from ? new Date(from.at).getTime() : 0)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe((answer) => this.perEndpoint.set(answer));
  }

  protected readonly samples = computed(() => this.rows().filter((r): r is TrafficSample => !!r));
  protected readonly latest = computed(() => this.samples().at(-1));
  // How much of the window is actually there, so the table below can say what
  // it ranks over rather than implying an hour it may not have.
  protected readonly coveredMinutes = computed(() => {
    const seconds = this.samples().reduce((n, s) => n + s.seconds, 0);
    return Math.max(1, Math.round(seconds / 60));
  });

  // How many gateways the curves cover. NOT announced: a cluster summing its
  // nodes is what anybody expects, and saying so is a line every reader pays
  // for. It is read only to say the one thing that is NOT expected - that an
  // endpoint is counted on the node that answered, not across the cluster.
  protected readonly nodes = computed(() => this.latest()?.nodes ?? 0);

  // ── the numbers above the charts ──────────────────────────────────────────
  //
  // Over the LAST MINUTE, not over the window. The charts tell the story; these
  // five answer "how bad is it right now", and averaging seventeen minutes
  // makes a burst that stopped a quarter of an hour ago go on dominating the
  // headline long after it ended. The period is written on the screen rather
  // than left to be guessed.
  protected readonly recentSeconds = 60;
  private readonly recent = computed(() => {
    const samples = this.samples();
    const want = Math.ceil(this.recentSeconds / Math.max(samples.at(-1)?.seconds ?? 5, 1));
    return samples.slice(-want);
  });
  private readonly totals = computed(() => {
    let requests = 0;
    let errors = 0;
    let seconds = 0;
    let spent = 0;
    for (const s of this.recent()) {
      seconds += s.seconds;
      for (const r of s.routes) {
        const all = r.byClass.reduce((a, b) => a + b, 0);
        requests += all;
        errors += (r.byClass[5] ?? 0) + (r.byClass[4] ?? 0);
        spent += r.sumSecs;
      }
    }
    return { requests, errors, seconds, spent };
  });
  protected readonly perSecond = computed(() => {
    const { requests, seconds } = this.totals();
    return seconds > 0 ? requests / seconds : 0;
  });
  protected readonly errorRate = computed(() => {
    const { requests, errors } = this.totals();
    return requests > 0 ? (errors / requests) * 100 : 0;
  });
  protected readonly meanMs = computed(() => {
    const { requests, spent } = this.totals();
    return requests > 0 ? (spent / requests) * 1000 : 0;
  });
  // The mean hides the slow tail - ninety fast answers and ten of three
  // seconds average out to something nobody ever waited for. The p95 is the
  // time 95% of the answers came under: the one a user complaining is on.
  protected readonly p95Ms = computed(() => {
    const p = quantile(sumBuckets(this.recent().flatMap((s) => s.routes)), 0.95);
    return p === null ? 0 : p * 1000;
  });

  // ── traffic, by status class ─────────────────────────────────────────────
  protected readonly trafficOption = computed<EChartsCoreOption>(() => {
    this.scheme.dark();
    const samples = this.samples();
    const at = samples.map((s) => new Date(s.at).getTime());
    // Stacked, because the question is "how much, and how much of it went
    // wrong" - two lines side by side make the reader do the addition.
    const classAt = (s: TrafficSample, i: number) =>
      s.routes.reduce((n, r) => n + (r.byClass[i] ?? 0), 0) / Math.max(s.seconds, 1);
    return this.lines(at, [
      {
        name: $localize`:@@Metrics_ok:Succeeded`,
        colour: paint('var(--mk-success)'),
        data: samples.map((s) => classAt(s, 2) + classAt(s, 3)),
      },
      {
        name: $localize`:@@Metrics_refused:Refused`,
        colour: paint('var(--mk-warning)'),
        data: samples.map((s) => classAt(s, 4)),
      },
      {
        name: $localize`:@@Metrics_failed:Failed`,
        colour: paint('light-dark(#c62828, #ef5350)'),
        data: samples.map((s) => classAt(s, 5)),
      },
    ]);
  });

  // ── latency ──────────────────────────────────────────────────────────────
  protected readonly latencyOption = computed<EChartsCoreOption>(() => {
    this.scheme.dark();
    const samples = this.samples();
    const at = samples.map((s) => new Date(s.at).getTime());
    const mean = samples.map((s) => {
      let n = 0;
      let spent = 0;
      for (const r of s.routes) {
        n += r.byClass.reduce((a, b) => a + b, 0);
        spent += r.sumSecs;
      }
      return n > 0 ? (spent / n) * 1000 : 0;
    });
    // Per interval, from the buckets of every route that answered in it. An
    // interval with no traffic draws nothing rather than a zero, which would
    // read as an instant answer.
    const p95 = samples.map((s) => {
      const p = quantile(sumBuckets(s.routes), 0.95);
      return p === null ? null : p * 1000;
    });
    return this.lines(at, [
      {
        name: $localize`:@@Metrics_mean_latency:Mean`,
        colour: paint('light-dark(#1565c0, #42a5f5)'),
        data: mean,
      },
      {
        name: $localize`:@@Metrics_p95_latency:p95`,
        colour: paint('light-dark(#7b1fa2, #ab47bc)'),
        data: p95,
      },
    ]);
  });

  // ── the ranking, on three axes ───────────────────────────────────────────
  //
  // Three questions, one table. The columns are the same for all three - only
  // the order changes - so three tables side by side would repeat the same
  // headers three times and put thirty rows of dense numbers in front of
  // somebody who, mid-incident, reads one.
  //
  // The axes are the ones a request-driven service is read on (the RED method:
  // rate, errors, duration), plus the one people reach for first and dashboards
  // usually leave out: the TIME SPENT. A route answering in 50 ms ten thousand
  // times costs this gateway more than one taking five seconds twice, and it is
  // neither the slowest nor the busiest.
  //
  // The selector carries the signal, which is what a selector normally fails to
  // do: the failing tab shows its count, so an eye is caught without a click.
  protected readonly axis = signal<'slow' | 'failing' | 'costly'>('slow');
  protected readonly axes = [
    { key: 'slow' as const, label: $localize`:@@Metrics_axis_slow:Slowest` },
    {
      key: 'failing' as const,
      label: $localize`:@@Metrics_axis_failing:Failing`,
    },
    {
      key: 'costly' as const,
      label: $localize`:@@Metrics_axis_costly:Most time spent`,
    },
  ];

  protected readonly ranked = computed(() => {
    const by = new Map<string, { name: string; requests: number; errors: number; spent: number }>();
    for (const s of this.samples()) {
      for (const r of s.routes) {
        const row = by.get(r.id) ?? {
          name: r.name || r.id,
          requests: 0,
          errors: 0,
          spent: 0,
        };
        row.requests += r.byClass.reduce((a, b) => a + b, 0);
        row.errors += (r.byClass[5] ?? 0) + (r.byClass[4] ?? 0);
        row.spent += r.sumSecs;
        by.set(r.id, row);
      }
    }
    return [...by.entries()]
      .map(([id, r]) => ({
        id,
        ...r,
        meanMs: r.requests > 0 ? (r.spent / r.requests) * 1000 : 0,
      }))
      .filter((r) => r.requests > 0)
      .sort((a, b) => {
        switch (this.axis()) {
          case 'failing':
            return b.errors - a.errors || b.requests - a.requests;
          case 'costly':
            return b.spent - a.spent;
          default:
            return b.meanMs - a.meanMs;
        }
      })
      .slice(0, 10);
  });

  // How many requests were refused or failed over the covered period. On the
  // selector, so nobody has to switch to find out there is nothing to switch
  // for - or that there is.
  protected readonly failingCount = computed(() => this.ranked().reduce((n, r) => n + r.errors, 0));

  // ── which endpoint of the route ──────────────────────────────────────────
  //
  // A route is a hundred endpoints, and "this route is slow" is where the
  // question starts, not where it ends. Opening a row answers the next one.
  //
  // Opened rather than shown as a second table: an endpoint only means
  // something under the route it belongs to, and two hundred rows of
  // "GET /x on route Y" is a list nobody reads mid-incident. One route at a
  // time, and the table stays the size of the routing table.
  protected readonly open = signal<string | null>(null);
  protected toggle(id: string) {
    this.open.update((current) => (current === id ? null : id));
    // Opened: answer now rather than up to fifteen seconds from now.
    if (this.open()) this.loadEndpoints();
  }

  // The routes that have something to open. Every route with traffic does now:
  // a spec names its endpoints exactly, and without one the shape of the paths
  // is folded into templates instead. What is left out is a route this node
  // has not seen a request for since it started counting.
  protected readonly named = computed(
    () => new Set((this.perEndpoint().endpoints ?? []).map((e) => e.routeId)),
  );

  protected readonly openEndpoints = computed(() => {
    const id = this.open();
    if (!id) return [];
    return (this.perEndpoint().endpoints ?? [])
      .filter((e) => e.routeId === id)
      .map((e) => ({
        key: `${e.method} ${e.path}`,
        method: e.method,
        path: e.path,
        deduced: !!e.deduced,
        requests: e.requests,
        errors: e.errors,
        spent: e.sumSecs,
        meanMs: e.requests > 0 ? (e.sumSecs / e.requests) * 1000 : 0,
      }))
      .filter((e) => e.requests > 0)
      .sort((a, b) => {
        // The same axis as the table it hangs under. Two orders on one screen
        // would make the reader ask which one they are reading.
        switch (this.axis()) {
          case 'failing':
            return b.errors - a.errors || b.requests - a.requests;
          case 'costly':
            return b.spent - a.spent;
          default:
            return b.meanMs - a.meanMs;
        }
      })
      .slice(0, 10);
  });

  private lines(
    at: number[],
    series: { name: string; colour: string; data: (number | null)[] }[],
  ): EChartsCoreOption {
    const zone = this.zone();
    const ink = paint('var(--mat-sys-on-surface-variant)');
    return {
      animation: false,
      grid: { left: 48, right: 12, top: 24, bottom: 24 },
      tooltip: { trigger: 'axis' },
      legend: { top: 0, textStyle: { color: ink } },
      // The chart library writes times in the browser's zone: the reader's
      // own one is given to it, the clock on the axis, the moment on hover.
      xAxis: {
        type: 'time',
        axisLabel: { color: ink, formatter: (v: number) => zoned(v / 1000, zone, 'time') },
        axisPointer: { label: { formatter: (p: { value: number }) => zoned(p.value / 1000, zone, 'long') } },
        splitLine: { show: false },
      },
      yAxis: {
        type: 'value',
        axisLabel: { color: ink },
        splitLine: { lineStyle: { color: paint('color-mix(in srgb, var(--mat-sys-on-surface-variant) 15%, transparent)') } },
      },
      series: series.map((s) => {
        const stacked = series.length > 1;
        return {
          name: s.name,
          type: 'line',
          stack: stacked ? 'total' : undefined,
          // Stacked bands are read by their FILL, and their stroke lies. Each
          // series' line is drawn at the running total, so a series
          // contributing nothing still paints its colour along the boundary
          // below it - and being drawn last, the worst one covers the rest.
          // A chart claiming everything failed while nothing did is worse than
          // no chart. So: no stroke when stacked, and the bands say it.
          lineStyle: stacked ? { width: 0 } : { width: 2 },
          areaStyle: stacked ? { opacity: 0.55 } : undefined,
          showSymbol: false,
          smooth: 0.2,
          itemStyle: { color: s.colour },
          data: at.map((t, i) => [t, s.data[i] ?? 0]),
        };
      }),
    };
  }
}
