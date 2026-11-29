import { Component, inject } from '@angular/core';
import { MatBadgeModule } from '@angular/material/badge';
import { MatIconModule } from '@angular/material/icon';
import { ActivatedRoute, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { EeLockComponent } from '../shared/ee-lock.component';
import { InfrastructureService } from '../shared/infrastructure.service';
import { UpdatesService } from '../shared/updates.service';

// One section entry in a plane's left nav. The path is RELATIVE to the plane,
// so /infra/routes and /application/users need no repetition here.
interface SectionLink {
  path: string;
  label: string;
  icon: string;
  roles?: string;
  // singleOnly: the entry belongs to an installation with ONE, unnamed
  // organisation. In multi mode the same screens are reached per organisation,
  // from Tenants - see _modes.scss.
  singleOnly?: boolean;
  // bottom: pushed to the foot of the nav, a space above it.
  bottom?: boolean;
  // plugOnly: shown while the developer tunnel is open (Enterprise image, the
  // `plug-open` class stamped by the gateway) - see _modes.scss.
  plugOnly?: boolean;
  // ee: an Enterprise feature. On the community image the entry stays in the
  // menu, locked, its badge saying what it would bring - the console's rule
  // for what the image does not carry (see _modes.scss). It led to a screen
  // whose every request was refused.
  ee?: { feature: string; why: string };
  // updates: carries how many releases are ahead of this gateway.
  updates?: boolean;
  // infra: carries what on the Infrastructure screen wants a look.
  infra?: boolean;
}

const PLANES: Record<string, { title: string; links: SectionLink[] }> = {
  infra: {
    title: $localize`:@@Infra:Infra`,
    links: [
      // What serves the installation, before what it serves.
      { path: 'topology', label: $localize`:@@Topology:Topology`, icon: 'lan', infra: true },
      { path: 'routes', label: $localize`:@@Routes:Routes`, icon: 'alt_route' },
      // One inventory, two questions somebody arrives with. A single entry
      // named after the objects made neither findable: whoever came to write a
      // rate limit had no word to look for.
      {
        path: 'endpoint-security',
        label: $localize`:@@Endpoint_security:Endpoint security`,
        icon: 'security',
      },
      {
        path: 'endpoint-limits',
        label: $localize`:@@Endpoint_rate_limits:Endpoint rate limits`,
        icon: 'speed',
      },
      {
        path: 'endpoint-audit',
        label: $localize`:@@Endpoint_audit:Endpoint audit`,
        icon: 'fact_check',
      },
      {
        path: 'auth-providers',
        label: $localize`:@@Authentication:Authentication`,
        icon: 'passkey',
      },
      { path: 'mail-relay', label: $localize`:@@Mail_relay:Mail relay`, icon: 'outgoing_mail' },
      // The path stays tls: bookmarks and the docs' links point at it.
      { path: 'tls', label: $localize`:@@Domains_and_TLS:Domains & TLS`, icon: 'lock' },
      // Everybody who administers a domain mints their OWN tokens, and a token
      // is never more than its owner - so this is on both planes, not root's.
      { path: 'access-tokens', label: $localize`:@@Access_tokens:Access tokens`, icon: 'key' },
      // On its own: connecting an assistant is not the same act as minting a
      // key, and the flow that does it produces no key at all.
      { path: 'mcp', label: $localize`:@@MCP:MCP`, icon: 'smart_toy' },
      // The shape of the objects this installation keeps, apart from the
      // things that USE them: an account's fields are decided once, not
      // administered daily.
      { path: 'model', label: $localize`:@@Model:Model`, icon: 'schema' },
      // Where the traces go. Last, because an installation wires it once and
      // then decides route by route which ones it wants to follow.
      { path: 'opentelemetry', label: $localize`:@@OpenTelemetry:OpenTelemetry`, icon: 'timeline' },
      // The developer tunnel: a port into the cluster, opened for the people
      // who plug their machine in.
      { path: 'plug', label: $localize`:@@Plug:Plug`, icon: 'power' },
    ],
  },
  application: {
    title: $localize`:@@Application:Application`,
    links: [
      { path: 'general', label: $localize`:@@Section_general:General`, icon: 'tune' },
      { path: 'roles', label: $localize`:@@Roles:Roles`, icon: 'badge' },
      // Groups, Members and the group rules hang off an ORGANISATION. In single
      // mode there is one and nobody names it, so they live here; in multi they
      // go away and are reached per organisation, from Tenants. Users stays in
      // both: an account is global, it is the MEMBERSHIP that belongs to an
      // organisation.
      { path: 'groups', label: $localize`:@@Groups:Groups`, icon: 'groups', singleOnly: true },
      { path: 'users', label: $localize`:@@Users:Users`, icon: 'group' },
      // Who is signed in where, right now (CONSOLE-08).
      { path: 'members', label: $localize`:@@Members:Members`, icon: 'badge_check', singleOnly: true },
      { path: 'group-rules', label: $localize`:@@Group_rules:Group rules`, icon: 'rule', singleOnly: true },
      // The pages this gateway serves: one entry, three tabs on its left panel
      // (theme, layout, branding) and ONE preview beside them. Three entries
      // for three jobs that all describe the same page sent three ways to look
      // at the same screen.
      {
        path: 'built-in-pages',
        label: $localize`:@@Built_in_pages:Built-in pages`,
        icon: 'wallpaper',
      },
      // The navigation portal (PORTAL-01): the header-or-rail bar the proxied
      // applications wear, in place of their per-route user buttons.
      { path: 'portal', label: $localize`:@@Portal:Portal`, icon: 'apps' },
      // The companion app (MOBILE-03): its menus on phones and tablets.
      {
        path: 'mobile',
        label: $localize`:@@Mobile:Mobile`,
        icon: 'smartphone',
        ee: {
          feature: 'mobile',
          why: $localize`:@@Mobile_ee_why:Your applications on phones and tablets, in the Meerkat Companion app, with native notifications.`,
        },
      },
      { path: 'security', label: $localize`:@@Security:Security`, icon: 'shield' },
      // Who uses the developer tunnel: only while it is open.
      { path: 'plug', label: $localize`:@@Plug:Plug`, icon: 'power', plugOnly: true },
      // The same screen as on the infra plane: an app admin's agent needs a key
      // too, and it would otherwise have to borrow somebody else's.
      { path: 'access-tokens', label: $localize`:@@Access_tokens:Access tokens`, icon: 'key' },
    ],
  },
  // What the applications are doing. Each section carries the roles of its
  // guard, so the nav lists what the reader may open and nothing more.
  'data-plane': {
    title: $localize`:@@Data_plane:Data plane`,
    links: [
      { path: 'audit', label: $localize`:@@Audit:Audit`, icon: 'history_edu', roles: 'root app-admin tenant-admin' },
      { path: 'sessions', label: $localize`:@@Sessions:Sessions`, icon: 'devices', roles: 'root app-admin tenant-admin' },
      { path: 'scheduler', label: $localize`:@@Scheduler:Scheduler`, icon: 'schedule', roles: 'root app-admin' },
      {
        path: 'notifications',
        label: $localize`:@@Notifications:Notifications`,
        icon: 'notifications',
        roles: 'root app-admin',
        ee: {
          feature: 'notifications',
          why: $localize`:@@Notifications_ee_why:Tell the users of your applications something, in the application they have open.`,
        },
      },
      { path: 'metrics', label: $localize`:@@Metrics:Metrics`, icon: 'monitoring', roles: 'root infra-admin' },
      {
        path: 'issues',
        label: $localize`:@@Issues:Issues`,
        icon: 'bug_report',
        roles: 'root infra-admin app-admin tenant-admin',
      },
    ],
  },
  // The gateway itself: what was done to it, what it says, who holds it, and
  // what it is.
  system: {
    title: 'Meerkat',
    links: [
      {
        path: 'audit',
        label: $localize`:@@Audit:Audit`,
        icon: 'history_edu',
        roles: 'root infra-admin app-admin tenant-admin',
      },
      { path: 'logs', label: $localize`:@@Logs:Logs`, icon: 'receipt_long', roles: 'root infra-admin' },
      { path: 'sessions', label: $localize`:@@Sessions:Sessions`, icon: 'devices', roles: 'root' },
      // The whole installation: as a document (management, history) and as a
      // database (snapshot, migration). Root's.
      {
        path: 'configuration',
        label: $localize`:@@Configuration:Configuration`,
        icon: 'import_export',
        roles: 'root',
      },
      // About the product rather than its activity, apart at the foot: the
      // reference for whoever scripts the control plane, what this version
      // brought, and the edition - the last two for anyone holding the console.
      {
        path: 'api',
        label: $localize`:@@API_reference:API reference`,
        icon: 'api',
        roles: 'root infra-admin app-admin',
        bottom: true,
      },
      { path: 'release-notes', label: $localize`:@@Release_notes:Release notes`, icon: 'new_releases', updates: true },
      { path: 'license', label: $localize`:@@License:License`, icon: 'workspace_premium' },
    ],
  },
};

// The console shell: a plane's sections live in a LEFT NAV inside the page, the
// same shape a tenant already had, rather than in a drawer sliding out of the
// rail. Sections are CHILD routes (/infra/routes, /application/users), so the
// URL says which plane one is in and this shell stays mounted while moving
// between sections. Which plane it serves comes from the route's `plane` data -
// the router already knows, so there is no URL to parse.
//
// The vault sits outside: it belongs to no plane.
// So does a tenant, which brings its own nav.
@Component({
  selector: 'app-section-shell',
  imports: [MatBadgeModule, MatIconModule, RouterLink, RouterLinkActive, RouterOutlet, EeLockComponent],
  styleUrl: './section-shell.component.scss',
  templateUrl: './section-shell.component.html',
})
export class SectionShellComponent {
  private readonly plane = (inject(ActivatedRoute).snapshot.data['plane'] as string) ?? '';

  protected readonly sections: SectionLink[] = PLANES[this.plane]?.links ?? [];
  protected readonly title = PLANES[this.plane]?.title ?? '';
  protected readonly updates = inject(UpdatesService);
  protected readonly infra = inject(InfrastructureService);

  // The badge an entry carries, 0 for none.
  protected badge(s: SectionLink): number {
    return s.updates ? this.updates.count() : s.infra ? this.infra.warnings() : 0;
  }
}
