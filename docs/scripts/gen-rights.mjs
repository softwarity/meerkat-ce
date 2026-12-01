// The rights matrix is not written, it is READ: internal/admin/rights.json is
// what a Go test extracts from the guards the control plane's endpoints are
// registered behind, and this turns it into the two Markdown pages. Change a
// guard without regenerating that file and the test fails, so this page cannot
// say something the code does not.
//
// The output is generated, so it is gitignored; `npm run content` remakes it.
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const SRC = join(here, '..', '..', 'internal', 'admin', 'rights.json');
const CONTENT = join(here, '..', 'content');

// The columns, in the order a reader climbs them. Root last: it has everything,
// and a column that is always ticked says so by being last and full.
const COLUMNS = ['any', 'dev', 'tenant-admin', 'tenant-creator', 'app-admin', 'infra-admin', 'root'];

// What each guard admits. This is the ONE place the reading lives: the Go test
// records which guard stands in front of which endpoint, and refuses a guard
// that is not listed here.
const GUARDS = {
  rootOnly: { admits: ['root'] },
  infraAdmin: { admits: ['infra-admin', 'root'] },
  gw: { admits: ['infra-admin', 'root'] },
  appAdmin: { admits: ['app-admin', 'root'] },
  domainAdmin: { admits: ['infra-admin', 'app-admin', 'root'] },
  tenantScoped: {
    admits: ['tenant-admin', 'root'],
    note: { en: 'for the tenant in the path', fr: 'pour le tenant du chemin' },
  },
  schedules: {
    admits: ['app-admin', 'root'],
    note: { en: 'or a token scoped to schedules', fr: 'ou un jeton limité au périmètre schedules' },
  },
  serviceTokens: {
    admits: [],
    note: {
      en: "a token scoped to schedules only, while its service moves to the internal plane (port 7070), which is this endpoint's home",
      fr: "un jeton limité au périmètre schedules seulement, le temps que son service passe au plan interne (port 7070), qui est la place de cet endpoint",
    },
  },
  runReport: {
    admits: [],
    note: {
      en: 'the service a run was handed to, on that run\'s identifier (Meerkat-Job-Run), whatever the internal access mode',
      fr: "le service à qui un tour a été confié, sur l'identifiant de ce tour (Meerkat-Job-Run), quel que soit le mode d'accès du plan interne",
    },
  },
  tenantCreator: { admits: ['tenant-creator', 'root'] },
  devOrInfra: { admits: ['dev', 'infra-admin', 'root'] },
  authed: {
    admits: ['any', 'dev', 'tenant-admin', 'tenant-creator', 'app-admin', 'infra-admin', 'root'],
    note: { en: 'the handler scopes what it answers', fr: 'le handler restreint lui-même ce qu\'il répond' },
  },
  agentDoor: {
    admits: ['any', 'dev', 'tenant-admin', 'tenant-creator', 'app-admin', 'infra-admin', 'root'],
    note: {
      en: 'when the agent is switched on; each tool checks again',
      fr: "quand l'endpoint des agents est activé ; chaque outil vérifie à nouveau",
    },
  },
};

const HEAD = {
  en: {
    title: 'Rights matrix',
    summary: 'Who may call what on the control plane, read from the guards in the code rather than written by hand.',
    intro: [
      'This page is **generated from the code**. Every endpoint of the control plane is registered behind one guard,',
      'and a Go test walks those registrations and writes what it finds to `internal/admin/rights.json`. Change a guard',
      'without regenerating that file and the build fails - so what is written here is what the gateway does.',
      '',
      'The capabilities stack: **root has all of them**. An infra admin holds the routing plane, an app admin the',
      "application's identity, a tenant admin the tenants they administer. A control-plane token acts with its",
      "owner's capabilities, read again on every request, and its perimeter only ever takes away.",
    ].join('\n'),
    legend: [
      '## Reading the columns',
      '',
      '| Column | Who it is |',
      '| --- | --- |',
      '| Any account | any signed-in account, with no capability at all |',
      '| Dev | an account with the developer capability (`dev`) |',
      '| Tenant admin | an administrator of a tenant, for the tenants they administer |',
      '| Tenant creator | an account allowed to create tenants, which owns the ones it creates |',
      '| App admin | the application administrator: accounts, roles, settings, built-in pages |',
      '| Infra admin | the infrastructure administrator: routes, certificates, authorities, mail relay |',
      '| Root | every capability |',
      '',
      'An **x** means the guard lets that column in. Where the note says *the handler scopes what it answers*,',
      'every account gets through the door, and the endpoint answers each one only what is theirs to see:',
      'their own account, their own tokens, the tenants they belong to. What each administrator does in the console is on',
      '[Infrastructure administrator](/docs/access/infra-admin), [Application administrator](/docs/access/app-admin)',
      'and [Tenant administrator](/docs/access/tenant-admin).',
      '',
      '::: gallery compact',
      '![The console of an account with no capability](img/console/capability-none.webp) Any account: its own profile and the License screen, nothing to administer.',
      '![The infrastructure administrator\'s console](img/console/capability-infra-admin.webp) Infra admin: the routing plane.',
      '![The application administrator\'s console](img/console/capability-app-admin.webp) App admin: the people, their roles and the settings.',
      '![A tenant administrator\'s console](img/console/capability-tenant-admin.webp) Tenant admin: one tenant, and no other.',
      ':::',
    ].join('\n'),
    cols: { any: 'Any account', dev: 'Dev', 'tenant-admin': 'Tenant admin', 'tenant-creator': 'Tenant creator', 'app-admin': 'App admin', 'infra-admin': 'Infra admin', root: 'Root' },
    endpoint: 'Endpoint',
    note: 'Note',
    count: (n) => `${n} endpoints.`,
  },
  fr: {
    title: 'Matrice des droits',
    summary: "Qui peut appeler quoi sur le plan de contrôle : un tableau lu dans les gardes du code, et non écrit à la main.",
    intro: [
      'Cette page est **générée à partir du code**. Chaque endpoint du plan de contrôle est enregistré derrière une garde ;',
      "un test Go parcourt ces enregistrements et écrit ce qu'il trouve dans `internal/admin/rights.json`. Si une garde",
      'change sans que ce fichier soit régénéré, le build échoue : ce qui est écrit ici est donc ce que fait la gateway.',
      '',
      "Les capacités s'empilent : **root les a toutes**. Un admin infra tient le plan de routage, un admin applicatif",
      "l'identité de l'application, un admin de tenant les tenants qu'il administre. Un jeton du plan de",
      'contrôle agit avec les capacités de son propriétaire, relues à chaque requête, et son périmètre ne peut que les',
      'restreindre.',
    ].join('\n'),
    legend: [
      '## Lire les colonnes',
      '',
      '| Colonne | Qui |',
      '| --- | --- |',
      '| Tout compte | tout compte connecté, sans aucune capacité |',
      '| Dev | un compte qui a la capacité développeur (`dev`) |',
      '| Admin de tenant | un administrateur de tenant, pour les tenants qu\'il administre |',
      '| Créateur de tenants | un compte autorisé à créer des tenants, propriétaire de ceux qu\'il crée |',
      '| Admin applicatif | l\'administrateur de l\'application : comptes, rôles, réglages, pages intégrées |',
      '| Admin infra | l\'administrateur de l\'infrastructure : routes, certificats, autorités, relais mail |',
      '| Root | toutes les capacités |',
      '',
      'Un **x** veut dire que la garde laisse entrer cette colonne. Là où la note dit *le handler restreint lui-même ce qu\'il répond*,',
      'tout compte franchit la porte, et l\'endpoint ne répond à chacun que ce qui lui revient :',
      'son propre compte, ses propres jetons, les tenants dont il est membre. Ce que fait chaque administrateur dans la console est sur',
      '[Administrateur infra](/docs/access/infra-admin), [Administrateur applicatif](/docs/access/app-admin)',
      'et [Administrateur de tenant](/docs/access/tenant-admin).',
      '',
      '::: gallery compact',
      '![La console d\'un compte sans capacité](img/console/capability-none.webp) Tout compte : son profil et l\'écran License, rien à administrer.',
      '![La console de l\'administrateur infra](img/console/capability-infra-admin.webp) Admin infra : le plan de routage.',
      '![La console de l\'administrateur applicatif](img/console/capability-app-admin.webp) Admin applicatif : les personnes, leurs rôles et les réglages.',
      '![La console d\'un administrateur de tenant](img/console/capability-tenant-admin.webp) Admin de tenant : un tenant, et aucun autre.',
      ':::',
    ].join('\n'),
    cols: { any: 'Tout compte', dev: 'Dev', 'tenant-admin': 'Admin de tenant', 'tenant-creator': 'Créateur de tenants', 'app-admin': 'Admin applicatif', 'infra-admin': 'Admin infra', root: 'Root' },
    endpoint: 'Endpoint',
    note: 'Note',
    count: (n) => `${n} endpoints.`,
  },
};

// The section an endpoint belongs to: its first path segment, and for the
// settings the second too - "settings" alone would put TLS beside tenancy.
function section(path) {
  if (path === '/mcp') return 'mcp';
  const parts = path.replace(/^\/api\//, '').split('/');
  if (parts[0] === 'settings' && parts[1]) return `settings/${parts[1]}`;
  return parts[0];
}

const rights = JSON.parse(await readFile(SRC, 'utf8'));

for (const lang of ['en', 'fr']) {
  const w = HEAD[lang];
  const out = [
    '---',
    `title: ${w.title}`,
    `section: ${lang === 'fr' ? 'Qualité' : 'Quality'}`,
    'order: 31',
    `summary: ${w.summary}`,
    '---',
    '',
    `# ${w.title}`,
    '',
    w.intro,
    '',
    w.legend,
    '',
    w.count(rights.length),
    '',
  ];
  const sections = [...new Set(rights.map((r) => section(r.path)))].sort();
  for (const s of sections) {
    out.push(`## \`${s}\``, '');
    out.push(`| ${w.endpoint} | ${COLUMNS.map((c) => w.cols[c]).join(' | ')} | ${w.note} |`);
    out.push(`| --- | ${COLUMNS.map(() => ':---:').join(' | ')} | --- |`);
    for (const r of rights.filter((x) => section(x.path) === s)) {
      const g = GUARDS[r.guard];
      if (!g) throw new Error(`gen-rights: guard ${r.guard} has no reading - add it to GUARDS`);
      const cells = COLUMNS.map((c) => (g.admits.includes(c) ? 'x' : ''));
      const method = r.method === '*' ? '' : `${r.method} `;
      out.push(`| \`${method}${r.path}\` | ${cells.join(' | ')} | ${g.note?.[lang] ?? ''} |`);
    }
    out.push('');
  }
  const dir = join(CONTENT, lang, 'project');
  await mkdir(dir, { recursive: true });
  await writeFile(join(dir, 'rights.md'), out.join('\n'));
}

console.log(`[gen-rights] content/{en,fr}/project/rights.md <- internal/admin/rights.json (${rights.length} endpoints)`);
