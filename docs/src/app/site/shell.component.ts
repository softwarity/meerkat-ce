import { Component, computed, effect, inject, signal, CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { MatIconModule, MatIconRegistry } from '@angular/material/icon';
import { DomSanitizer } from '@angular/platform-browser';
import { MatMenuModule } from '@angular/material/menu';
import { NavigationEnd, Router, RouterLink, RouterOutlet } from '@angular/router';
import {
  RailnavComponent,
  RailnavContainerComponent,
  RailnavContentComponent,
  RailnavItemComponent,
  RailnavSpacerComponent,
} from '@softwarity/rail-nav';
import { filter, map, startWith } from 'rxjs';
import { Lang, LANG_NAMES, LANGS, WORDS } from './i18n';
import { Hit, LANG_PARAM, Nav, NavArea, Scheme, Shot, SiteService } from './site.service';
import { VersionService } from '../version.service';
import { AnalyticsService } from './analytics.service';

const MEERKAT_MARK = `
<svg viewBox="2 4 60 60" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="#CB6B4A" stroke-width="5" stroke-linecap="round" stroke-linejoin="round">
  <circle cx="32" cy="34" r="24" fill="none"/>
  <path fill="#CB6B4A" d="M14 18C8 14 3 22 9 27M50 18C56 14 61 22 55 27"/>
  <g fill="var(--meerkat-eye)" stroke="none"><path d="M28.5 35c0 5.5-2 9-4.6 9-4.4 0-9.4-6.5-9.4-11.3 0-4.2 3.2-6.2 7.2-6.2 4.4 0 6.800 3.2 6.800 8.5ZM35.5 35c0 5.5 2 9 4.6 9 4.4 0 9.4-6.500 9.4-11.300 0-4.200-3.200-6.200-7.200-6.200-4.400 0-6.800 3.200-6.800 8.500Z"/><ellipse cx="32" cy="47" rx="4.2" ry="3.1"/></g>
</svg>`;

// An area owns an address when one of its prefixes is the whole slug or its
// first segments. `index` is a prefix like any other: it owns the home page
// and nothing else.
const owns = (area: { prefixes: string[] }, slug: string): boolean =>
  area.prefixes.some((p) => slug === p || slug.startsWith(`${p}/`));

// The frame every page is read in: the Softwarity bar on top, the rail down
// the left, and the page itself in between.
//
// ONE menu, not two, and ONE entry lit at a time. The rail says which part of
// the site you are in - the product, the gallery, the documentation, the
// company, the project - and a click goes to its first page. What is INSIDE
// that part is listed by the page itself, in the column beside it: see
// page.component. The home page is not one of those parts: it is the Meerkat
// button in the bar, and the rail is dark while it is read.
//
// There was a contextual drawer on these entries, and it had to go. The
// library opens it on click as well as on hover, which is the only path a
// touch device has; ours also navigate, so the drawer stayed open on top of
// the page just reached - on top of that page's own column, which is how one
// menu came to look like two stacked on each other.
@Component({
  selector: 'app-shell',
  imports: [
    RouterOutlet,
    RouterLink,
    MatIconModule,
    MatMenuModule,
    RailnavComponent,
    RailnavContainerComponent,
    RailnavContentComponent,
    RailnavItemComponent,
    RailnavSpacerComponent,
  ],
  schemas: [CUSTOM_ELEMENTS_SCHEMA],
  templateUrl: './shell.component.html',
  styleUrl: './shell.component.scss',
})
export class ShellComponent {
  private readonly site = inject(SiteService);
  private readonly router = inject(Router);

  protected readonly langs = LANGS;
  protected readonly langNames = LANG_NAMES;
  protected readonly schemes: Scheme[] = ['system', 'light', 'dark'];
  protected readonly scheme = this.site.scheme;

  // The address is the truth for the page, and for the language when it
  // forces one (?lg=fr); otherwise the reader's own preference decides.
  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      map((e) => e.urlAfterRedirects),
      startWith(this.router.url),
    ),
    { initialValue: this.router.url },
  );

  protected readonly lang = computed<Lang>(() => this.site.langOf(this.url()));
  protected readonly words = computed(() => WORDS[this.lang()]);
  // What every link of the shell carries: the forced language, or nothing.
  protected readonly langQuery = computed(() => this.site.langQuery(this.url()));

  protected readonly slug = computed(() => this.site.slugOf(this.url()));

  protected readonly nav = signal<Nav | null>(null);
  private readonly allAreas = computed<NavArea[]>(() => this.nav()?.areas ?? []);
  // The rail shows the areas that have an entry. The home page has an area of
  // its own without one: it is reached by the Meerkat button in the bar.
  protected readonly areas = computed<NavArea[]>(() => this.allAreas().filter((a) => !a.hidden));

  // ONE entry is lit, or none. Which addresses an entry owns is declared in
  // content/areas.json and carried by nav.json - the shell does not guess it,
  // and the page beside it reads the same list.
  protected readonly currentArea = computed(() => {
    const slug = this.slug();
    return this.allAreas().find((a) => owns(a, slug))?.id ?? '';
  });
  protected readonly atHome = computed(() => this.currentArea() === 'home');

  // The release the site describes, resolved at build time. There is no chip
  // before the first release: "v0.0.0" says less than nothing.
  private readonly version = inject(VersionService);
  protected readonly tag = computed(() => {
    const v = this.version.tag();
    return v && v !== '0.0.0' ? v : '';
  });

  // The picture viewer. The page being read finds the pictures and hands them
  // to the service; the overlay is drawn HERE, at the shell's root, because
  // the rail's container is a stacking context and nothing inside it can be
  // painted over the bar - the search panel is next door for the same reason.
  protected readonly shots = this.site.shots;
  protected readonly at = this.site.at;
  protected readonly shot = computed<Shot | null>(() => this.shots()[this.at()] ?? null);

  // Audience measurement, and the question it asks first.
  protected readonly analytics = inject(AnalyticsService);

  protected readonly searchOpen = signal(false);
  protected readonly query = signal('');
  protected readonly hits = signal<Hit[]>([]);

  constructor(iconRegistry: MatIconRegistry, sanitizer: DomSanitizer) {
    iconRegistry.setDefaultFontSetClass('material-symbols-outlined');
    // The product's own mark, for the rail entry that is the product. The bar
    // above stays Softwarity: the company is the brand, this is one of the
    // things it makes.
    iconRegistry.addSvgIconLiteral('meerkat', sanitizer.bypassSecurityTrustHtml(MEERKAT_MARK));
    effect(() => {
      const lang = this.lang();
      document.documentElement.lang = lang;
      void this.site.nav(lang).then((nav) => this.nav.set(nav));
    });

  }

  // "/" opens the search the way it does everywhere else, and Escape closes
  // it. Both are ignored while the reader is typing in a field.
  protected onKey(event: KeyboardEvent): void {
    // The viewer is above the search panel and answers Escape itself.
    if (this.at() >= 0) return;
    if (event.key === 'Escape' && this.searchOpen()) {
      this.closeSearch();
      return;
    }
    const target = event.target as HTMLElement | null;
    const typing = !!target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName);
    if (typing || event.metaKey || event.ctrlKey || event.altKey) return;
    if (event.key === '/') {
      event.preventDefault();
      this.openSearch();
    }
  }

  // An area names either a Material symbol or, with an svg: prefix, one of the
  // marks registered above.
  protected svgIcon(area: NavArea): string {
    return area.icon.startsWith('svg:') ? area.icon.slice(4) : '';
  }

  protected areaLabel(id: string): string {
    return this.allAreas().find((a) => a.id === id)?.label ?? '';
  }

  protected path(slug: string): string {
    return this.site.pathFor(slug);
  }

  // The same page in the other language. Content is written page for page in
  // both, so the address holds - and when it does not, the home page is a
  // better answer than a dead link. The choice is written in the address
  // (?lg=fr), so what the reader copies from the bar opens in what they read,
  // and it is remembered for the addresses that say nothing.
  protected async switchLang(lang: Lang): Promise<void> {
    const slug = this.slug();
    this.site.rememberLang(lang);
    let target = slug;
    try {
      await this.site.page(lang, slug);
    } catch {
      target = 'index';
    }
    void this.router.navigateByUrl(`${this.site.pathFor(target)}?${LANG_PARAM}=${lang}`);
  }

  protected closeShot(): void {
    this.site.closeShot();
  }

  protected stepShot(by: number): void {
    this.site.stepShot(by);
  }

  protected onZoomKey(event: KeyboardEvent): void {
    if (this.at() < 0) return;
    if (event.key === 'Escape') this.closeShot();
    else if (event.key === 'ArrowLeft') this.stepShot(-1);
    else if (event.key === 'ArrowRight') this.stepShot(1);
    else return;
    event.preventDefault();
  }

  protected setScheme(scheme: Scheme): void {
    this.site.setScheme(scheme);
  }

  protected openSearch(): void {
    this.searchOpen.set(true);
    setTimeout(() => document.getElementById('site-search')?.focus(), 0);
  }

  protected closeSearch(): void {
    this.searchOpen.set(false);
    this.query.set('');
    this.hits.set([]);
  }

  protected onQuery(value: string): void {
    this.query.set(value);
    void this.runSearch(value);
  }

  protected async goto(slug: string): Promise<void> {
    this.closeSearch();
    void this.router.navigateByUrl(this.site.href(this.url(), slug));
  }

  private async runSearch(value: string): Promise<void> {
    const nav = this.nav();
    if (!nav) return;
    const version = this.site.versionOf(this.slug(), nav);
    const hits = await this.site.search(this.lang(), version, nav, value);
    // The reader may have typed on while this was in flight.
    if (this.query() === value) this.hits.set(hits);
  }
}
