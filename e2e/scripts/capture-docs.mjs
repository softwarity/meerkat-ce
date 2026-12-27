// Retakes the console screenshots the documentation site publishes.
//
// The documentation's, into img/console/*: each shows the state its page
// explains. The showcase has its own pictures (img/showcase/*), taken from a
// demo instance by docs/scripts/screenshots.mjs, and this never writes them.
//
// The doc images are the product's face, and a stale one is a lie somebody
// acts on: a section list that still names a screen we renamed sends a reader
// hunting for it. They were taken by hand until now, which is why they drifted.
// This does it the way the e2e suite does everything - a binary built from the
// working tree, a disposable database, a browser driven at a fixed size - so a
// retake is one command and produces the same frame every time.
//
//   node e2e/scripts/capture-docs.mjs [file...]
//
// Ports are offset again from the e2e ones, so a running `make dev` AND a
// running suite both stay out of the way.
import { spawn, spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, rmSync, readdirSync, unlinkSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { homedir, hostname } from 'node:os';
import { createServer } from 'node:http';
import { createHash, generateKeyPairSync, sign as signWith } from 'node:crypto';
import { chromium, request } from '@playwright/test';

const repo = fileURLToPath(new URL('../..', import.meta.url));
const tmp = fileURLToPath(new URL('../.capture', import.meta.url));
const out = `${repo}/docs/public/img/console`;
const bin = `${tmp}/meerkat`;
// The data directory sits at a path that says nothing about the machine: the
// database screen prints it in its restore script, and a home directory in a
// published image is somebody's name.
const DATA_DIR = '/tmp/meerkat-docs/data';
const DATA = 'http://localhost:18084';
const ADMIN = 'http://localhost:19094';
const INTERNAL = 'http://localhost:17074';
const PASSWORD = 'Capture-Root-Password-1';

// The frame every published image already has. Changing it would reflow every
// caption that describes what is visible, so it is a constant, not an option.
const VIEW = { width: 1600, height: 1000 };

const log = (...a) => console.log('[capture]', ...a);

// Retaking a few screens is `node e2e/scripts/capture-docs.mjs routes-list
// tls`: the others are left as they are - a retake of everything also
// redraws the screens whose data moves (curves, times) for nothing.
const ONLY = process.argv.slice(2);

// ─── the gateway ────────────────────────────────────────────────────────────

// The binary embeds the console STAGED in internal/admin/ui/dist, not the one
// last built in console/dist: a capture from a stale stage shows yesterday's
// screens under today's captions. So the fresh build is staged first, when
// there is one.
function stageConsole() {
  const built = `${repo}/console/dist/console/browser`;
  if (!existsSync(`${built}/index.html`)) {
    log('no console build in console/dist: the staged one is used as it is');
    return;
  }
  const staged = `${repo}/internal/admin/ui/dist`;
  rmSync(staged, { recursive: true, force: true });
  mkdirSync(staged, { recursive: true });
  spawnSync('cp', ['-R', `${built}/.`, staged], { stdio: 'inherit' });
  spawnSync('touch', [`${staged}/.gitkeep`]);
  log('console staged from console/dist');
}

function startGateway() {
  stageConsole();
  const tags = existsSync(`${repo}/ee`) ? ['-tags', 'ee'] : [];
  log('building', tags.length ? '(enterprise)' : '(community)');
  const build = spawnSync('go', ['build', ...tags, '-o', bin, './cmd/meerkat'], {
    cwd: repo,
    stdio: 'inherit',
  });
  if (build.status !== 0) process.exit(build.status ?? 1);

  rmSync(DATA_DIR, { recursive: true, force: true });
  mkdirSync(DATA_DIR, { recursive: true });
  // The phone test address (MOBILE-08) asks cloudflared for a tunnel; the
  // captures take a stand-in that prints one fixed address and stays up, so
  // the pictures show the same address every time and nothing leaves.
  const cloudflared = `${DATA_DIR}/cloudflared`;
  writeFileSync(cloudflared, '#!/bin/sh\necho "INF |  https://river-demo-tide.trycloudflare.com  |" >&2\nexec sleep 86400\n', { mode: 0o755 });
  const child = spawn(
    bin,
    [
      '-addr', ':18084',
      '-admin-addr', ':19094',
      '-internal-addr', ':17074',
      '-data', DATA_DIR,
      '-tenancy', 'multi',
    ],
    {
      // The gateway's own log would drown the progress of this script; its
      // failures still surface, because nothing below works without it.
      stdio: ['ignore', 'ignore', 'inherit'],
      env: { ...process.env, MEERKAT_ADMIN_PASSWORD: PASSWORD, MEERKAT_CLOUDFLARED: cloudflared },
    },
  );
  return child;
}

async function waitFor(url, tries = 60) {
  for (let i = 0; i < tries; i++) {
    try {
      const r = await fetch(url);
      if (r.ok || r.status === 401) return;
    } catch {
      /* not up yet */
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`${url} never answered`);
}

// ─── the fixture ────────────────────────────────────────────────────────────
//
// What the published captions describe, so a retake matches the words beside
// it: five routes in reading order, a failing upstream, a maintenance route,
// and a catch-all last.

const ROUTES = [
  {
    id: 'billing', name: 'Billing', order: 1, enabled: true, isUi: true,
    upstream: 'http://billing.svc.acme.internal:8080',
    access: { level: 'auth' },
    predicates: [{ type: 'path', args: { patterns: ['/billing/**'] } }],
    filters: [
      { type: 'strip-prefix', args: { parts: 1, announcePrefix: true } },
      { type: 'set-request-header', args: { name: 'X-Acme-Channel', value: 'gateway' } },
      { type: 'set-response-header', args: { name: 'X-Frame-Options', value: 'SAMEORIGIN' } },
      { type: 'set-response-header', args: { name: 'Cache-Control', value: 'no-store' } },
    ],
    limits: [{ per: 'user', requests: 120, window: 'PT1M' }],
    // What the front end knows of its visitor, and the names it tests its
    // roles by: the Page section stamps both, the Role mapping section names
    // the two roles.
    identity: { attributes: [{ field: 'username' }, { field: 'email' }, { field: 'tenant' }] },
    api: { roleMap: { ROLE_USER: 'BILLING', ROLE_ADMIN: 'BILLING_ADMIN' } },
    ui: {
      userButton: { enabled: true },
      roles: { enabled: true },
      userInfo: { enabled: true },
      // The Page section's list: a block written here, and a file the seed
      // uploads below.
      injections: [
        { kind: 'css', code: ':root { --acme-brand: #0b5cad; }\n.app-header { background: var(--acme-brand); }', position: 'head-end' },
      ],
      scheme: {
        driven: true, mechanism: 'class', tag: 'html',
        light: 'acme-light', dark: 'acme-dark',
        storageOverride: true, storage: 'acme:theme',
        storageAuto: 'system', storageDark: 'dark', storageLight: 'light',
      },
    },
  },
  {
    id: 'docs-portal', name: 'Docs portal', order: 2, enabled: true, isUi: true,
    upstream: 'http://docs.svc.acme.internal:80',
    access: {},
    predicates: [{ type: 'path', args: { patterns: ['/docs/**'] } }],
    filters: [{ type: 'strip-prefix', args: { parts: 1, announcePrefix: true } }],
    ui: { userButton: { enabled: true } },
  },
  {
    id: 'orders-api', name: 'Orders API', order: 3, enabled: true,
    upstream: 'http://orders.svc.acme.internal:9000',
    access: { level: 'auth' },
    timeouts: { connect: 'PT1S', response: 'PT20S' },
    breaker: { enabled: true, trip: 5, cool: 'PT1M' },
    predicates: [
      { type: 'path', args: { patterns: ['/api/orders/**', '/api/shipments/**'] } },
      { type: 'method', args: { methods: ['GET', 'POST', 'PUT', 'DELETE'] } },
      { type: 'header', args: { name: 'X-Acme-Api-Version', values: ['2024-11', '2025-06'] } },
    ],
    filters: [
      { type: 'strip-prefix', args: { parts: 1, announcePrefix: true } },
      { type: 'set-request-header', args: { name: 'X-Acme-Channel', value: 'gateway' } },
      { type: 'set-request-header', args: { name: 'X-Acme-Tier', value: 'internal' } },
      { type: 'set-response-header', args: { name: 'Cache-Control', value: 'no-store' } },
    ],
    limits: [
      { per: 'user', requests: 600, window: 'PT1M' },
      { per: 'ip', requests: 60, window: 'PT1S' },
    ],
  },
  {
    id: 'inventory', name: 'Inventory (maintenance)', order: 4, enabled: true, isUi: true,
    access: {},
    predicates: [{ type: 'path', args: { patterns: ['/inventory/**'] } }],
    filters: [{ type: 'maintenance', args: { reason: 'Stock count in progress' } }],
    ui: { userButton: { enabled: true } },
  },
  {
    id: 'catch-all', name: 'Catch-all', order: 5, enabled: true, isUi: true,
    upstream: 'http://www.svc.acme.internal:80',
    access: {},
    predicates: [{ type: 'path', args: { patterns: ['/**'] } }],
    filters: [],
  },
];

// Set by the seed, read by the shots: the organisation and its group rule.
let TENANT = '';
let RULE = '';

// The loom needs a side that differs from what runs: Staging, moved a little
// the way a real one drifts - an upstream, a predicate, a limit, a portal
// entry renamed and a module more, a route of its own. Laid down once.
let composePath = '';
async function seedCompose(page) {
  if (composePath) return;
  const api = page.request;
  const list = await (await api.get(`${ADMIN}/api/configurations`)).json();
  const staging = list.find((c) => c.name === 'Staging');
  const running = { source: 'running' };
  const read = await api.post(`${ADMIN}/api/configurations/compose`, { data: { left: running, right: running } });
  const doc = (await read.json()).left;
  const route = (id) => doc.routes.find((r) => r.id === id);
  const orders = route('orders-api');
  orders.upstream = 'http://orders.staging.acme.internal:9000';
  orders.timeouts.response = 'PT45S';
  orders.predicates[1].args.methods = ['GET', 'POST', 'PATCH'];
  orders.limits[0].requests = 1200;
  const billing = route('billing');
  billing.upstream = 'http://billing.staging.acme.internal:8080';
  // Its CSS block rewritten, for the code button and the side-by-side it opens.
  billing.ui.injections[0].code =
    ':root { --acme-brand: #7a3db8; }\n.app-header { background: var(--acme-brand); }\n.app-header a { color: white; }';
  doc.routes.push({
    id: 'reports', name: 'Reports', order: 6, enabled: true,
    upstream: 'http://reports.staging.acme.internal:8080',
    access: { level: 'auth' },
    predicates: [{ type: 'path', args: { patterns: ['/reports/**'] } }],
  });
  const portal = doc.settings.portal;
  portal.entries[0].label = 'Finance';
  portal.entries[0].children.push({ routeId: 'reports', label: 'Reports', icon: 'description' });
  portal.entries.splice(1, 1);
  const put = await api.put(`${ADMIN}/api/configurations/${staging.id}/document`, {
    data: JSON.stringify(doc), headers: { 'Content-Type': 'application/yaml' },
  });
  if (!put.ok()) throw new Error(`Staging: ${put.status()} ${await put.text()}`);
  composePath = `/system/configuration/compose?right=configuration:${staging.id}`;
}

async function clusterTopology(page) {
  await page.route('**/api/infrastructure', async (route) => {
    const res = await route.fetch();
    const real = await res.json();
    const started = Date.parse('2026-11-04T07:56:01Z');
    // The version the page is published for, not the capture's own dev build.
    const version = '1.23.0';
    real.instances = ['meerkat-6f8b9c-x2k4p', 'meerkat-6f8b9c-m8q2z', 'meerkat-6f8b9c-t7w1c'].map((host, i) => ({
      id: `node${i}`, host, version, ready: true, self: i === 1,
      started: new Date(started + i * 3000).toISOString().replace(/\.\d+Z$/, 'Z'),
    }));
    real.versions = [version];
    real.database = { kind: 'postgres', location: 'db.acme.internal:5432/meerkat', schema: real.database.schema };
    real.synced = true;
    real.plan = 'enterprise';
    delete real.covers;
    delete real.over;
    const at = Math.floor(started / 1000) + 600;
    real.services = real.services.map((v, i) =>
      i === 0
        ? { ...v, state: 'down', why: 'connection refused', at }
        : i === 1
          ? { ...v, state: 'degraded', ready: 1, wanted: 2, why: '1 of 2 ready in Kubernetes', at }
          : { ...v, state: 'up', why: 'answers', at });
    await route.fulfill({ response: res, json: real });
  });
}

// A vault that wants a hand: what a configuration import leaves (names its
// routes expect, empty), a value past its reminder date, and one token shared
// by several git locations. The list is the real one plus these; nothing is
// written, so the plain vault capture beside it stays as it was.
async function vaultAttention(page) {
  await page.route('**/api/vault', async (route) => {
    const res = await route.fetch();
    const real = await res.json();
    const at = Math.floor(Date.parse('2026-10-20T09:00:00Z') / 1000);
    const base = { scope: 'infra', createdAt: at, updatedAt: at };
    const imported = 'expected by an imported configuration';
    real.push(
      { ...base, name: 'github-client-secret', kind: 'secret', hasValue: false, description: imported, usedBy: ['authority: GitHub'] },
      { ...base, name: 'smtp-password', kind: 'secret', hasValue: false, description: imported, usedBy: ['mail relay'] },
      { ...base, name: 'registry-token', kind: 'secret', hasValue: true, description: 'Pull token of the image registry',
        expiresAt: Math.floor(Date.parse('2026-10-31T00:00:00Z') / 1000), expired: true, usedBy: ['schedule: nightly-pull'] },
      { ...base, name: 'git-token', kind: 'secret', hasValue: true, description: 'Access token of the configuration repositories',
        usedBy: ['platform', 'billing', 'storefront', 'identity', 'docs'].map((n) => `git location: ${n}`) },
    );
    await route.fulfill({ response: res, json: real });
  });
}

async function onlyDifferences(page) {
  await page.getByRole('option', { name: 'Only differences' }).click();
  await page.locator('fieldset.block').first().waitFor();
  await page.waitForTimeout(800);
}

// The catalogue the Portal screen shows: a bar with a container of modules and
// two modules of their own (PORTAL-01, PORTAL-03).
const PORTAL = {
  mode: 'portal',
  layout: 'header',
  side: 'left',
  display: 'both',
  showAppName: true,
  entries: [
    {
      label: 'Billing', icon: 'receipt_long', description: 'Invoices and price lists',
      children: [
        { routeId: 'billing', label: 'Invoices', icon: 'description' },
        { routeId: 'inventory', label: 'Price list', icon: 'menu_book' },
      ],
    },
    { routeId: 'inventory', label: 'Inventory', icon: 'inventory_2' },
    { routeId: 'docs-portal', label: 'Docs', icon: 'help' },
  ],
};

// The suite's own way in: a FORM post to /login answering 303, with the
// cookie jar kept by the request context - which the browser then reuses, so
// the screenshots are taken as the same signed-in root.
async function seed() {
  const api = await request.newContext({ baseURL: ADMIN });
  const res = await api.post('/login', {
    form: { username: 'admin', password: PASSWORD },
    maxRedirects: 0,
  });
  if (res.status() !== 303) throw new Error(`login answered ${res.status()}`);
  log('signed in');

  const ok = async (r, what) => {
    if (r.status() >= 300) throw new Error(`${what} -> ${r.status()} ${await r.text()}`);
    return r;
  };
  // An Enterprise build is an evaluation until it holds a license, and the
  // doc shows the product, not the notice. The license is read from this
  // machine, never from the repository: the repository is mirrored in public,
  // and a license file that leaks cannot be revoked. Who holds it and its id
  // are blurred on the one screen that prints them (see `blur` below).
  if (existsSync(`${repo}/ee`)) {
    const dir = `${homedir()}/.config/softwarity/licenses`;
    const license = process.env.MEERKAT_DOC_LICENSE
      || (existsSync(dir) ? readdirSync(dir).filter((f) => f.endsWith('.lic') && f.includes('enterprise')).map((f) => `${dir}/${f}`)[0] : '');
    if (!license) {
      throw new Error('no Enterprise license to give the gateway: set MEERKAT_DOC_LICENSE to a license file, or every capture carries the evaluation notice');
    }
    await ok(await api.put('/api/license', { data: { license: readFileSync(license, 'utf8') } }), 'license');
    log('licensed, from', license);
  }
  // The routes a first start seeds for a demo are not the ones a screenshot
  // should teach: they point at httpbin and they are named after us.
  for (const id of ['demo', 'demo-secure', 'trap']) await api.delete(`/api/routes/${id}`);
  for (const rt of ROUTES) {
    await ok(await api.put(`/api/routes/${rt.id}`, { data: rt }), `route ${rt.id}`);
  }
  log(`${ROUTES.length} routes`);

  const settings = await (await ok(await api.get('/api/settings'), 'settings')).json();
  await ok(await api.put('/api/settings', { data: { ...settings, portal: PORTAL } }), 'portal');
  log('catalogue, in portal mode');

  const br = await api.get('/api/branding');
  if (br.status() < 300) {
    const branding = await br.json();
    await ok(await api.put('/api/branding', { data: { ...branding, appName: 'Acme Corp' } }), 'branding');
    log('branded');
  }

  await seedEverythingElse(api);

  const state = `${tmp}/state.json`;
  await api.storageState({ path: state });
  await api.dispose();
  return state;
}

// What the rest of the screens show. Each step is soft: a screen whose data
// could not be laid down is still captured, and the log says which step
// failed - one missing fixture must not cost the other thirty images.
async function seedEverythingElse(api) {
  const soft = async (what, call) => {
    try {
      const r = await call();
      if (r && typeof r.status === 'function' && r.status() >= 300) {
        log(`! ${what}: ${r.status()} ${(await r.text()).slice(0, 160)}`);
        return null;
      }
      return r;
    } catch (e) {
      log(`! ${what}: ${e.message}`);
      return null;
    }
  };
  const json = async (r) => (r ? r.json() : null);

  // People, an organisation and its members.
  const users = {};
  const oneTime = {};
  for (const u of [
    { username: 'alice', fullname: 'Alice Martin', email: 'alice@acme.example', enabled: true, dev: true },
    { username: 'bob', fullname: 'Bob Okafor', email: 'bob@acme.example', enabled: true },
    { username: 'carla', fullname: 'Carla Rossi', email: 'carla@acme.example', enabled: true, appAdmin: true },
    { username: 'dmitri', fullname: 'Dmitri Volkov', email: 'dmitri@acme.example', enabled: true, infraAdmin: true },
    { username: 'erin', fullname: 'Erin Walsh', email: 'erin@acme.example', enabled: true, tenantCreator: true },
  ]) {
    const body = await json(await soft(`user ${u.username}`, () => api.post('/api/users', { data: u })));
    if (body) users[u.username] = body.user.id;
    if (body) oneTime[u.username] = body.password;
  }
  // Custom fields at every level: the application's for accounts and for
  // tenants, laid down before any route so no route's facts change. The
  // Model screen, a tenant's General and a member's drawer show them filled.
  await soft('account fields', () => api.put('/api/model/user-fields', { data: { fields: [
    { name: 'costCenter', label: 'Cost centre', kind: 'choice', choices: ['A100', 'B200', 'C300'] },
    { name: 'employeeNumber', label: 'Employee number', kind: 'text' },
  ] } }));
  await soft('tenant fields', () => api.put('/api/model/tenant-fields', { data: { fields: [
    { name: 'plan', label: 'Plan', kind: 'choice', choices: ['standard', 'premium'] },
  ] } }));
  const tenant = await json(await soft('tenant', () => api.post('/api/tenants', { data: { name: 'Acme Logistics' } })));
  TENANT = tenant?.id ?? '';
  if (TENANT) {
    const held = await json(await soft('tenant read', () => api.get(`/api/tenants/${TENANT}`)));
    if (held) {
      await soft('tenant own fields', () => api.put(`/api/tenants/${TENANT}`, { data: {
        ...held,
        description: held.description || 'Freight and warehousing, three sites',
        fields: { plan: 'premium' },
        ownFields: [{ name: 'territory', label: 'Territory', kind: 'choice', choices: ['North', 'South', 'West'] }],
        ownValues: { territory: 'North' },
        memberFields: [
          { name: 'warehouse', label: 'Warehouse', kind: 'choice', choices: ['Lyon', 'Lille', 'Nantes'] },
          { name: 'badgeNumber', label: 'Badge number', kind: 'text' },
        ],
      } }));
    }
    // Bob lacks a badge number: his row carries the mark that says so.
    const memberFields = { alice: { warehouse: 'Lyon', badgeNumber: 'B-0142' }, bob: { warehouse: 'Lille' } };
    for (const [name, type] of [['alice', 'ADMIN'], ['bob', 'USER'], ['carla', 'USER']]) {
      const userId = users[name];
      if (!userId) continue;
      await soft(`member ${name}`, () =>
        api.put(`/api/tenants/${TENANT}/members/${userId}`, {
          data: { userId, tenantId: TENANT, type, enabled: true, businessAccess: { inherited: true }, sessionTTL: '',
            fields: memberFields[name] },
        }),
      );
    }
  }

  // Two people signed in on the data plane, so the sessions screen has rows:
  // a first sign-in with the one-time password, then the forced change.
  for (const name of ['alice', 'bob']) {
    if (!oneTime[name]) continue;
    const plane = await request.newContext({ baseURL: DATA });
    await soft(`sign-in ${name}`, () => plane.post('/login', { form: { username: name, password: oneTime[name] }, maxRedirects: 0 })
      .then((r) => (r.status() === 303 ? null : r)));
    await soft(`password ${name}`, () => plane.post('/update-password', {
      form: { password: 'Capture-User-Password-1', confirm: 'Capture-User-Password-1' }, maxRedirects: 0 })
      .then((r) => (r.status() === 303 ? null : r)));
    // Kept: the notifications shots act as these two readers, and show the
    // page one of them reads.
    await plane.storageState({ path: `${tmp}/data-${name}.json` });
    await plane.dispose();
  }

  // The same people on the CONSOLE, for the shots of what each capability
  // opens: Dmitri the infrastructure administrator, Carla the application
  // administrator, Alice the administrator of Acme Logistics, Bob who
  // administers nothing. Alice and Bob already chose their password above;
  // Carla and Dmitri sign in for the first time here.
  for (const name of ['alice', 'bob', 'carla', 'dmitri']) {
    if (!oneTime[name]) continue;
    const console = await request.newContext({ baseURL: ADMIN });
    const first = ['carla', 'dmitri'].includes(name);
    await soft(`console sign-in ${name}`, () => console.post('/login', {
      form: { username: name, password: first ? oneTime[name] : 'Capture-User-Password-1' }, maxRedirects: 0 })
      .then((r) => (r.status() === 303 ? null : r)));
    if (first) {
      await soft(`console password ${name}`, () => console.post('/update-password', {
        form: { password: 'Capture-User-Password-1', confirm: 'Capture-User-Password-1' }, maxRedirects: 0 })
        .then((r) => (r.status() === 303 ? null : r)));
    }
    await console.storageState({ path: `${tmp}/console-${name}.json` });
    await console.dispose();
  }

  // The role catalogue and a group of the organisation.
  for (const role of [
    { name: 'BILLING', description: 'Reads and issues invoices', tags: ['billing'] },
    { name: 'BILLING_ADMIN', description: 'Refunds and credit notes', parent: 'BILLING', tags: ['billing'] },
    { name: 'OPS', description: 'Operates the warehouse', tags: ['inventory'] },
  ]) {
    await soft(`role ${role.name}`, () => api.post('/api/roles', { data: role }));
  }
  let group = null;
  if (TENANT) {
    group = await json(await soft('group', () =>
      api.post(`/api/tenants/${TENANT}/groups`, { data: { name: 'Finance', description: 'The accounting team', roles: ['BILLING'] } })));
    for (const g of [
      { name: 'Warehouse', description: 'Stock and shipping', roles: ['OPS'] },
      { name: 'Support', description: 'Answers customers', roles: ['BILLING'] },
    ]) {
      await soft(`group ${g.name}`, () => api.post(`/api/tenants/${TENANT}/groups`, { data: g }));
    }
  }

  // The vault: a secret and a plain value.
  await soft('vault secret', () => api.put('/api/vault/infra/stripe-key', {
    data: { kind: 'secret', value: 'sk_live_capture_only', description: 'Payment provider key', tags: ['billing'] } }));
  await soft('vault value', () => api.put('/api/vault/infra/support-email', {
    data: { kind: 'value', value: 'support@acme.example', description: 'Where the error pages send people' } }));
  await soft('vault ldap', () => api.put('/api/vault/infra/ldap-bind', {
    data: { kind: 'secret', value: 'capture-only', description: 'Bind password of the corporate directory' } }));

  // External authorities, and a rule from a directory group to the group.
  await soft('ldap authority', () => api.put('/api/auth-providers/corp-ldap', {
    data: { id: 'corp-ldap', kind: 'ldap', name: 'Corporate directory', enabled: true,
      config: { url: 'ldap://ldap.acme.internal:389', baseDn: 'dc=acme,dc=internal',
        bindDn: 'cn=gateway,ou=services,dc=acme,dc=internal', bindPassword: '${ldap-bind}' } } }));
  await soft('github authority', () => api.put('/api/auth-providers/github', {
    data: { id: 'github', kind: 'github', name: 'GitHub', enabled: false,
      config: { clientId: 'Iv1.capture', clientSecret: '${stripe-key}', allowedOrgs: 'acme' } } }));
  if (TENANT && group?.id) {
    const rule = await json(await soft('group rule', () => api.post(`/api/tenants/${TENANT}/group-rules`, {
      data: { providerId: 'corp-ldap', external: 'finance', groupId: group.id } })));
    RULE = rule?.id ?? '';
  }

  // The mail relay, a token for an agent, the agent endpoint and the issue
  // tracker switched on.
  await soft('mail relay', () => api.put('/api/settings/mail-relay', {
    data: { host: 'smtp.acme.example', port: 587, security: 'starttls', auth: 'password',
      username: 'gateway@acme.example', password: '${stripe-key}', passwordSet: false, from: 'noreply@acme.example' } }));
  // The export to a collector, with the audit sent: the OpenTelemetry screen
  // and the route's section read as they do once it is set up.
  await soft('telemetry', () => api.put('/api/settings/telemetry', {
    data: { enabled: true, traces: true, metrics: true, endpoint: 'http://otel-collector.observability:4318',
      sample: 0.1, maxPerSecond: 200, audit: true, auditConsole: true } }));
  await soft('agent', () => api.put('/api/settings/agent', { data: { enabled: true } }));
  await soft('issues', () => api.put('/api/settings/issues', { data: { enabled: true } }));
  for (const t of [
    { name: 'claude-desktop', days: 90, scope: 'readonly', from: '' },
    { name: 'ci-deploy', days: 30, scope: 'full', from: '10.0.0.0/8' },
    // An internal token: the scheduler's, listed under Internal beside the
    // one the orders service mints below.
    { name: 'billing', days: 0, scope: 'schedules', from: '' },
  ]) {
    await soft(`token ${t.name}`, () => api.post('/api/admin-tokens', { data: t }));
  }

  // An OpenAPI spec on the orders API, and per-operation rules on it: one
  // operation closed to everybody but a named user.
  const spec = {
    openapi: '3.0.3', info: { title: 'Orders', version: '2.4.0' },
    // What the service itself requires, the way its framework writes it: a
    // token on everything, and the roles of two operations as scopes
    // (RBAC-12). The shipments list is open.
    components: { securitySchemes: { bearer: { type: 'http', scheme: 'bearer', bearerFormat: 'JWT' } } },
    security: [{ bearer: [] }],
    paths: {
      '/orders': {
        get: { operationId: 'listOrders', summary: 'List orders', responses: { 200: { description: 'ok' } } },
        post: { operationId: 'createOrder', summary: 'Create an order', security: [{ bearer: ['ORDERS_WRITE'] }], responses: { 201: { description: 'created' } } },
      },
      '/orders/{id}': {
        get: { operationId: 'getOrder', summary: 'One order', responses: { 200: { description: 'ok' } } },
        delete: { operationId: 'cancelOrder', summary: 'Cancel an order', responses: { 204: { description: 'cancelled' } } },
      },
      '/shipments': { get: { operationId: 'listShipments', summary: 'List shipments', security: [], responses: { 200: { description: 'ok' } } } },
      '/admin/reindex': { post: { operationId: 'reindex', summary: 'Rebuild the search index', security: [{ bearer: ['ORDERS_ADMIN'] }], responses: { 202: { description: 'accepted' } } } },
    },
  };
  await soft('orders spec', () => api.put('/api/routes/orders-api/spec', {
    data: JSON.stringify(spec), headers: { 'Content-Type': 'application/json' } }));
  await soft('orders rules', () => api.put('/api/routes/orders-api/security', {
    data: { endpoints: [
      { method: 'POST', path: '/admin/reindex', level: 'deny', users: ['dmitri'] },
      { method: 'DELETE', path: '/orders/{id}', level: 'auth', roles: ['BILLING_ADMIN'] },
      { method: 'POST', path: '/orders', inherit: true, limits: [{ per: 'user', requests: 30, window: 'PT1M' }] },
      { method: 'GET', path: '/orders', inherit: true, limits: [{ per: 'user', requests: 300, window: 'PT1M' }] },
      { method: 'GET', path: '/shipments', inherit: true, limits: [{ per: 'ip', requests: 50, window: 'PT1S' }] },
    ] } }));
  // Two operations audited: placing and cancelling an order leave an event,
  // which the route's OpenTelemetry section counts and Endpoint audit shows.
  await soft('orders audit', () => api.put('/api/routes/orders-api/audit', {
    data: { endpoints: [
      { method: 'POST', path: '/orders', description: 'Place an order' },
      { method: 'DELETE', path: '/orders/{id}', description: 'Cancel an order', fields: [{ name: 'order', from: 'path', key: 'id' }] },
    ] } }));
  // The roles the service declares, tied to the catalogue: one imported under
  // the route's prefix and tag, one onto a role that already exists.
  await soft('orders declared roles', () => api.put('/api/routes/orders-api/role-map', {
    data: {
      roleMap: { ORDERS_WRITE: 'orders-api-ORDERS_WRITE', ORDERS_ADMIN: 'OPS' },
      create: [{ name: 'orders-api-ORDERS_WRITE', tags: ['orders-api'] }],
    } }));
  // A request header read from the vault, now that the entry exists.
  const billing = ROUTES.find((rt) => rt.id === 'billing');
  // Written onto the fixture's own route: the route is saved again further
  // down, and a copy made here would be undone by that save.
  billing.filters = [
    ...billing.filters.slice(0, 2),
    { type: 'set-request-header', args: { name: 'X-Acme-Support', value: '${support-email}' } },
    ...billing.filters.slice(2),
  ];
  await soft('billing vault header', () => api.put('/api/routes/billing', { data: billing }));

  // Three calls through the orders API: a cadence, a cron line and one date.
  // Written the way a service writes them: its own token, on the internal
  // plane - the console creates none.
  const minted = await api.post('/api/admin-tokens', { data: { name: 'orders-api', scope: 'schedules' } });
  const svc = await request.newContext({ baseURL: INTERNAL, extraHTTPHeaders: { Authorization: `Bearer ${(await minted.json()).token}` } });
  for (const sc of [
    { name: 'Nightly reindex', description: "Rebuilds the order search index from the day's writes",
      path: '/api/orders/admin/reindex', method: 'POST', roles: ['OPS'], cron: '0 2 * * *', timezone: 'Europe/Paris' },
    { name: 'Sync shipments', description: "Pulls the carriers' shipment updates into the orders",
      path: '/api/shipments', method: 'POST', roles: ['OPS'], every: 'PT15M' },
    { name: 'Close the quarter', description: "Locks the quarter's invoices and starts the accounting export",
      path: '/api/orders', method: 'POST', roles: ['BILLING'], at: '2026-12-31T23:00:00Z' },
  ]) {
    await soft(`schedule ${sc.name}`, () => svc.post('/api/schedules', {
      data: { routeId: 'orders-api', overlap: 'skip', catchUp: 3600, ...sc } }));
  }
  await svc.dispose();
  // Two saved configurations under the current one.
  for (const c of [
    { name: 'Before the SAML switch', description: 'Kept to come back to' },
    { name: 'Staging', description: 'What staging runs' },
  ]) {
    await soft(`configuration ${c.name}`, () => api.post('/api/configurations', { data: c }));
  }

  // Billing's custom code takes a script from a file, deferred at the end of
  // the body: uploaded on the route, then named by a block.
  const billingRoute = ROUTES.find((r) => r.id === 'billing');
  if (await soft('billing script', () => api.put('/api/routes/billing/files/acme-analytics.js', {
    headers: { 'Content-Type': 'text/javascript' },
    data: 'window.acmeAnalytics = { page: location.pathname };\n',
  }))) {
    await soft('billing custom code', () => api.put('/api/routes/billing', { data: {
      ...billingRoute,
      ui: { ...billingRoute.ui, injections: [...billingRoute.ui.injections,
        { kind: 'js', file: 'acme-analytics.js', position: 'body-end', load: 'defer' }] },
    } }));
  }

  // Some traffic, so the metrics have curves: a refusal, a maintenance page,
  // upstreams that do not answer.
  const plane = await request.newContext({ baseURL: DATA });
  for (let i = 0; i < 40; i++) {
    const path = ['/billing/invoices', '/inventory/', '/docs/start', '/api/orders/42', '/'][i % 5];
    await plane.get(path, { maxRedirects: 0, timeout: 4000 }).catch(() => {});
  }
  await plane.dispose();
  log('the rest of the fixture');
}

// ─── the shots ──────────────────────────────────────────────────────────────

// One per screen of the console, and one per drawer worth showing. A path may
// be a function of what the seed created; `act` opens what a click opens.
const click = (name) => async (page) => {
  await page.getByRole('button', { name }).first().click();
  await page.waitForTimeout(900);
};
// A route in the Files mode (ROUTE-22), laid down just before its own shot:
// in the fixture it would be a sixth route on the routes screen, whose
// captions count five.
const FONTS = {
  id: 'fonts', name: 'Fonts', order: 6, enabled: true,
  predicates: [{ type: 'path', args: { patterns: ['/fonts/**'] } }],
  filters: [{ type: 'files', args: { cors: true, maxAge: 86400 } }],
};
async function seedFonts(page) {
  const api = page.request;
  await api.put(`${ADMIN}/api/routes/fonts`, { data: FONTS });
  const css = '@font-face {\n  font-family: "Inter";\n  src: url(files/inter-latin.woff2) format("woff2");\n}\n';
  await api.put(`${ADMIN}/api/routes/fonts/files/inter.css`, { headers: { 'Content-Type': 'text/css' }, data: css });
  for (const f of ['inter-latin.woff2', 'inter-latin-ext.woff2']) {
    const body = readFileSync(`${repo}/internal/fonts/files/${f}`);
    await api.put(`${ADMIN}/api/routes/fonts/files/files/${f}`, { headers: { 'Content-Type': 'font/woff2' }, data: body });
  }
}

// Dev mode, for the product page: the tunnel switched on with the address
// developers type, alice's workstation key deposited, and what everybody is
// told during a substitution. Laid down for these shots and the switch put
// back after the last: with the tunnel open, Application grows a Plug entry
// the other screens' captions do not show.
//
// The capture gateway runs on a workstation, not in a container, so the
// tunnel itself never starts here (ee/devplug available()) and no plug client
// can connect: what these shots show is the configuration, the deposit and
// the pages, never a running tunnel.
const PLUG_ADDRESS = { host: 'dev.acme.example', port: 30222 };
let plugBefore = null;
async function openPlug(page) {
  if (plugBefore) return;
  const cur = await (await page.request.get(`${ADMIN}/api/settings/plug`)).json();
  plugBefore = { enabled: !!cur.enabled, ...(cur.host ? { host: cur.host } : {}), ...(cur.port ? { port: cur.port } : {}) };
  const r = await page.request.put(`${ADMIN}/api/settings/plug`, { data: { enabled: true, ...PLUG_ADDRESS } });
  if (!r.ok()) throw new Error(`plug: ${r.status()} ${await r.text()}`);
}
async function closePlug(page) {
  if (!plugBefore) return;
  await page.request.put(`${ADMIN}/api/settings/plug`, { data: plugBefore });
  plugBefore = null;
}
// alice's workstation key, made here with ssh-keygen and deposited the way
// she would: the form of her profile page, in her own session. The profile
// page then prints its fingerprint exactly as OpenSSH does.
let keyDeposited = false;
async function depositAliceKey(page) {
  await openPlug(page);
  if (keyDeposited) return;
  const dir = `${tmp}/plug-key`;
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir, { recursive: true });
  const gen = spawnSync('ssh-keygen', ['-q', '-t', 'ed25519', '-N', '', '-C', 'alice@laptop', '-f', `${dir}/id`]);
  if (gen.status !== 0) throw new Error(`ssh-keygen: ${gen.stderr}`);
  const plane = await request.newContext({ baseURL: DATA, storageState: `${tmp}/data-alice.json` });
  const r = await plane.post('/profile/dev-key', { form: { key: readFileSync(`${dir}/id.pub`, 'utf8').trim() }, maxRedirects: 0 });
  await plane.dispose();
  if (r.status() !== 303) throw new Error(`key deposit: ${r.status()} ${(await r.text()).slice(0, 160)}`);
  keyDeposited = true;
}
// The page somebody meets after signing in while a service is plugged, as
// the theme preview renders it: the real template, with its sample data. No
// real substitution can be made here (see above), so the preview is the
// honest way to show it.
let pluggedPreview = '';
async function previewPlugged(page) {
  const themes = await (await page.request.get(`${ADMIN}/api/themes`)).json();
  const list = Array.isArray(themes) ? themes : themes.themes ?? [];
  const active = list.find((t) => t.active) ?? list[0];
  pluggedPreview = active ? `/api/themes/${active.id}/preview?template=plugged&scheme=light` : '';
}
// The strip every page draws while a service is plugged. It is drawn by the
// page agent from the payload the gateway sends every page
// (/meerkat/user-button.json, its `served` list); with no tunnel able to run
// here, that list is given the same names as the preview's sample, the way
// the topology and services shots give the runtime's answer. The page, the
// agent and the strip are the real ones.
const SAMPLE_SERVED = [
  { name: 'orders-api', who: 'alice' },
  { name: 'orders-ui', who: 'alice' },
  { name: 'billing-ui', who: 'bruno' },
];
const ORDERS_UI = {
  // Ahead of the catch-all, which takes every path after it.
  id: 'orders-ui', name: 'Orders', order: 0, enabled: true, isUi: true,
  access: { level: 'auth' },
  predicates: [{ type: 'path', args: { patterns: ['/orders/**'] } }],
  filters: [{ type: 'files', args: { index: 'index.html', cors: false, maxAge: 0 } }],
  ui: { userButton: { enabled: true } },
};
const ORDERS_HTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Orders</title>
<style>
  body { font-family: system-ui, sans-serif; margin: 0; color: #1d2433; background: #f6f7f9; }
  main { max-width: 980px; margin: 104px auto 40px; padding: 0 24px; }
  h1 { font-size: 1.5rem; margin: 0 0 20px; }
  table { width: 100%; border-collapse: collapse; background: #fff; border: 1px solid #dde1e7; }
  th, td { text-align: left; padding: 10px 14px; border-bottom: 1px solid #eceff3; font-size: .9rem; }
  th { color: #5b6475; font-weight: 600; }
</style></head>
<body><main>
<h1>Orders</h1>
<table>
<tr><th>Order</th><th>Customer</th><th>Placed</th><th>Total</th><th>Status</th></tr>
<tr><td>SO-10482</td><td>Northwind Traders</td><td>2026-11-30</td><td>1 240.00 EUR</td><td>To ship</td></tr>
<tr><td>SO-10481</td><td>Contoso Retail</td><td>2026-11-30</td><td>385.50 EUR</td><td>Packed</td></tr>
<tr><td>SO-10479</td><td>Fabrikam Outdoor</td><td>2026-11-29</td><td>2 910.00 EUR</td><td>Shipped</td></tr>
<tr><td>SO-10476</td><td>Tailspin Toys</td><td>2026-11-29</td><td>96.20 EUR</td><td>Shipped</td></tr>
<tr><td>SO-10470</td><td>Northwind Traders</td><td>2026-11-28</td><td>4 820.00 EUR</td><td>Delivered</td></tr>
</table>
</main></body></html>
`;
async function seedOrdersUi(page) {
  await page.request.put(`${ADMIN}/api/routes/orders-ui`, { data: ORDERS_UI });
  await page.request.put(`${ADMIN}/api/routes/orders-ui/files/index.html`, {
    headers: { 'Content-Type': 'text/html' }, data: ORDERS_HTML,
  });
}
const servedStrip = async (page) => {
  await page.route('**/meerkat/user-button.json', async (route) => {
    const res = await route.fetch();
    const real = await res.json();
    await route.fulfill({ response: res, json: { ...real, served: SAMPLE_SERVED } });
  });
  // Opened, as somebody who clicked its tab: folded, it is a tab only.
  await page.evaluate(() => sessionStorage.setItem('mk-plugbar-min', '0'));
  await page.reload();
  await page.waitForTimeout(2000);
};
async function dropDevMode(page) {
  await page.unroute('**/meerkat/user-button.json').catch(() => {});
  // The shot's page is alice's, on the data plane: root's own session puts
  // things back.
  const root = await request.newContext({ storageState: `${tmp}/state.json` });
  await root.delete(`${ADMIN}/api/routes/orders-ui`).catch(() => {});
  await closePlug({ request: root });
  await root.dispose();
}

// A members screen kept for those who administer a tenant, whatever roles
// they hold: the level With capabilities. Laid down for its shot and taken
// away after it, for the same reason as the fonts route.
// alice is known at the authorities by two addresses that are not the one her
// mail goes to: what the Security page of her account lists (AUTH-26).
let aliceDrawer = '';
async function seedOtherAddresses(page) {
  const users = (await (await page.request.get(`${ADMIN}/api/users`)).json()) ?? [];
  const alice = users.find((u) => u.username === 'alice');
  if (!alice) return;
  await page.request.put(`${ADMIN}/api/users/${alice.id}/emails`, {
    data: ['alice@home.example', 'alice.martin@github.example'] });
  aliceDrawer = `/application/users/${alice.id}`;
}

async function seedMembersAdmin(page) {
  await page.request.put(`${ADMIN}/api/routes/members-admin`, {
    data: {
      id: 'members-admin', name: 'Members admin', order: 8, enabled: true, isUi: true,
      upstream: 'http://members.svc.acme.internal:8080',
      access: { level: 'capabilities', capabilities: ['tenantAdmin', 'appAdmin'], adminTenants: TENANT ? [TENANT] : [] },
      predicates: [{ type: 'path', args: { patterns: ['/members/**'] } }],
    },
  });
}

async function dropMembersAdmin(page) {
  await page.request.delete(`${ADMIN}/api/routes/members-admin`);
}

// The OpenID provider (SAUTH-05), laid down just before its shots: a public
// name to be the issuer, three clients - one per kind of secret - and a route
// signing its people into one of them. Not in the fixture, for the same reason
// as the fonts route: the routes screen's captions count five.
const WIKI = {
  id: 'wiki', name: 'Team wiki', order: 7, enabled: true, isUi: true,
  upstream: 'http://wiki.svc.acme.internal:3000',
  access: { level: 'auth' },
  predicates: [{ type: 'path', args: { patterns: ['/wiki/**'] } }],
  identity: {
    mechanism: 'oidc', client: 'wiki',
    attributes: [
      { field: 'username', as: 'preferred_username' }, { field: 'fullname', as: 'name' },
      { field: 'email' }, { field: 'roles', as: 'groups' },
    ],
    fixed: [{ name: 'level', value: 'editor' }],
  },
};
async function seedOidc(page) {
  const api = page.request;
  await api.put(`${ADMIN}/api/settings/tls/doors/app`, {
    data: { proxied: true, names: ['shop.example.com', 'apps.example.com'], proxyAddresses: [] },
  });
  for (const c of [
    { id: 'wiki' },
    { id: 'dashboards', secret: 'chart-generated-4f9c2b7e1d' },
    { id: 'mobile-app', confidential: false },
  ]) {
    await api.post(`${ADMIN}/api/oidc/clients`, { data: c });
  }
  await api.put(`${ADMIN}/api/routes/wiki`, { data: WIKI });
}
// The first upstream that has no client yet, chosen in the assistant's list.
const pickFreeUpstream = async (page) => {
  await page.getByRole('button', { name: 'Show the upstreams of the routes' }).click();
  await page.waitForTimeout(500);
  await page.locator('mat-option:not(.mdc-list-item--disabled)').first().click();
  await page.waitForTimeout(400);
};
const openOidcDrawer = async (page) => {
  await page.getByRole('button', { name: 'OIDC / JWT' }).first().click();
  await page.waitForTimeout(1200);
  await page.locator('app-signing-keys-panel section.clients').scrollIntoViewIfNeeded();
  await page.waitForTimeout(500);
};

// The upstream picker (SVC-02) shows only where the runtime lists several
// namespaces, which a capture on a workstation has none of: the answer of a
// Kubernetes gateway allowed two namespaces is laid in front of /api/services,
// and the orders route points at its service by the full name a pick stores.
const ACME_SERVICES = {
  source: 'kubernetes',
  namespace: 'acme',
  namespaces: ['acme', 'billing'],
  services: [
    { name: 'orders', full: 'orders.acme.svc', ports: [{ target: 9000 }, { target: 9090 }], ready: 2, wanted: 2, counted: true },
    { name: 'docs', full: 'docs.acme.svc', ports: [{ target: 80 }], ready: 1, wanted: 1, counted: true },
    { name: 'inventory', full: 'inventory.acme.svc', ports: [{ target: 8080 }], ready: 1, wanted: 1, counted: true },
    { name: 'www', full: 'www.acme.svc', ports: [{ target: 80 }], ready: 1, wanted: 1, counted: true },
  ],
};
// The services the runtime says are not running right now: left out of its
// answer, the way a service scaled to zero or not deployed yet is.
let servicesDown = new Set();
const picking = new WeakSet();
async function seedPicker(page) {
  servicesDown = new Set();
  if (picking.has(page)) return;
  picking.add(page);
  await page.route('**/api/services**', (r) =>
    r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({
      ...ACME_SERVICES, services: ACME_SERVICES.services.filter((s) => !servicesDown.has(s.name)),
    }) }));
  // Read back rather than taken from ROUTES: the seed has since given it a
  // spec, which a route written from the fixture alone would drop.
  const orders = await (await page.request.get(`${ADMIN}/api/routes/orders-api`)).json();
  await page.request.put(`${ADMIN}/api/routes/orders-api`, { data: { ...orders, upstream: 'http://orders.acme.svc:9000' } });
}
// The same route while its service is down: the namespace lists everything
// but orders, and the editor keeps the route's upstream with its warning.
async function seedPickerOrdersDown(page) {
  await seedPicker(page);
  servicesDown = new Set(['orders']);
}

// The companion app's menus (Enterprise): a short one on phones, one entry on
// a page inside its application, and a richer one on tablets. Laid down for
// their shots and put back after them: with the app offered, the notification
// builder says its messages go to the phones too, which its captions do not.
const MOBILE = {
  phone: {
    enabled: true,
    entries: [
      { routeId: 'billing', label: 'Invoices', icon: 'receipt_long' },
      { routeId: 'billing', path: 'dashboard', label: 'Billing dashboard', icon: 'dashboard' },
      { routeId: 'inventory', label: 'Stock', icon: 'inventory_2' },
      { routeId: 'docs-portal', label: 'Docs', icon: 'menu_book' },
    ],
  },
  tablet: {
    enabled: true,
    entries: [
      { routeId: 'billing', path: 'dashboard', label: 'Billing dashboard', icon: 'dashboard' },
      { routeId: 'billing', label: 'Invoices', icon: 'receipt_long' },
      { routeId: 'billing', path: 'payments', label: 'Payments', icon: 'payments' },
      { routeId: 'inventory', label: 'Stock', icon: 'inventory_2' },
      { routeId: 'inventory', path: 'shipping', label: 'Shipping', icon: 'local_shipping' },
      { routeId: 'docs-portal', label: 'Docs', icon: 'menu_book' },
      { routeId: 'docs-portal', path: 'support', label: 'Support', icon: 'support_agent' },
    ],
  },
};
let mobileBefore = null;
async function seedMobile(page) {
  const api = page.request;
  const before = await api.get(`${ADMIN}/api/mobile/portal`);
  if (before.ok()) mobileBefore = await before.json();
  const put = await api.put(`${ADMIN}/api/mobile/portal`, { data: MOBILE });
  if (!put.ok()) throw new Error(`mobile menus: ${put.status()} ${await put.text()}`);
}
// The phone test address opened for an hour, through the stand-in above,
// by root; closed by root too, after the profile's shot taken as alice.
let testAddressBy = null;
async function openTestAddress(page) {
  await seedMobile(page);
  testAddressBy = page;
  const r = await page.request.post(`${ADMIN}/api/mobile/test-address`, { data: { minutes: 60 } });
  if (!r.ok()) throw new Error(`test address: ${r.status()} ${await r.text()}`);
}
async function closeTestAddress() {
  if (!testAddressBy) return;
  await testAddressBy.request.delete(`${ADMIN}/api/mobile/test-address`);
  await dropMobile(testAddressBy);
  testAddressBy = null;
}
// The profile's page in test mode: the QR drawn once the person proved it is
// them (already proved by an earlier shot, it is drawn at once).
async function showTestQr(page) {
  const prove = page.locator('a.mb-prove');
  if (await prove.isVisible()) {
    await prove.click();
    await page.getByText('My password', { exact: true }).click();
    await page.locator('input[name=password]').fill('Capture-User-Password-1');
    await page.locator('input[name=password]').press('Enter');
  }
  await page.locator('#mb-qr[src^="data:"]').waitFor();
  await page.waitForTimeout(600);
}
async function dropMobile(page) {
  if (mobileBefore) await page.request.put(`${ADMIN}/api/mobile/portal`, { data: mobileBefore });
  mobileBefore = null;
}

// The notifications (NOTIF-05, Enterprise), laid down once before their
// shots, which come last: a second tenant, published messages and reader
// marks would otherwise change the tenants, audit and access-tokens screens
// the other captions describe. Turned on by root; a second tenant, Acme
// Retail, holding alice too, so her page has a tenant filter and a message
// sent to both tenants on one row; two services publishing with their own
// token, as a service does; one sent from the console; one withdrawn; bob
// closing an alarm asked of one reader and acknowledging his part of an
// instruction asked of all, so alice still owes hers.
let RETAIL = '';
let notified = null;
const NOTE = {
  alarm: 'Cold room 3 is too warm',
  floor: 'Forklifts now use aisle 4',
  invoice: 'Invoice INV-2026-0142 is overdue',
};
function seedNotifications(page) {
  notified ??= layNotifications(page.request).catch((e) => log('! notifications:', e.message.split('\n')[0]));
  return notified;
}
async function layNotifications(api) {
  const soft = async (what, call) => {
    try {
      const r = await call();
      if (r.status() >= 300) {
        log(`! ${what}: ${r.status()} ${(await r.text()).slice(0, 200)}`);
        return null;
      }
      return r;
    } catch (e) {
      log(`! ${what}: ${e.message}`);
      return null;
    }
  };
  const json = async (r) => (r ? r.json() : null);
  await soft('notifications on', () => api.put(`${ADMIN}/api/notifications/settings`, { data: { enabled: true } }));

  const people = Object.fromEntries(((await json(await soft('users', () => api.get(`${ADMIN}/api/users`)))) ?? [])
    .map((u) => [u.username, u.id]));
  RETAIL = (await json(await soft('tenant Acme Retail', () =>
    api.post(`${ADMIN}/api/tenants`, { data: { name: 'Acme Retail' } }))))?.id ?? '';
  for (const [name, type] of [['alice', 'USER'], ['erin', 'ADMIN']]) {
    if (!RETAIL || !people[name]) continue;
    await soft(`retail member ${name}`, () => api.put(`${ADMIN}/api/tenants/${RETAIL}/members/${people[name]}`, {
      data: { userId: people[name], tenantId: RETAIL, type, enabled: true, businessAccess: { inherited: true }, sessionTTL: '' },
    }));
  }

  // Two services, each with its token on the internal plane.
  const services = {};
  for (const name of ['invoicing', 'warehouse']) {
    const minted = await json(await soft(`token ${name}`, () =>
      api.post(`${ADMIN}/api/admin-tokens`, { data: { name, scope: 'notifications' } })));
    if (minted) {
      services[name] = await request.newContext({ baseURL: INTERNAL,
        extraHTTPHeaders: { Authorization: `Bearer ${minted.token}` } });
    }
  }
  const sent = {};
  // Every message carries its id, the service's own.
  const publish = async (from, key, message) => {
    if (!services[from]) return;
    const data = { id: `doc-${key}`, ...message };
    const r = await soft(`notification ${key}`, () => services[from].post('/api/notifications', { data }));
    if (r) sent[key] = (await r.json()).id;
    // One second apart: the lists sort by the second they were sent in.
    await new Promise((res) => setTimeout(res, 1100));
  };
  const logistics = 'Acme Logistics';
  await publish('warehouse', 'returns', {
    tenant: 'Acme Retail', title: 'Returns are now accepted for 60 days',
    body: 'From November, customers may bring an item back within 60 days with its receipt.',
  });
  await publish('warehouse', 'floor', {
    tenant: logistics, level: 'info', title: NOTE.floor,
    body: 'From Monday the forklift lane moves to aisle 4. Read the new floor plan before your next shift.',
    detail: { service: 'docs', path: '/floor-plan' }, ack: 'all', meta: { site: 'rotterdam' },
  });
  // Withdrawn below, so the reader's page shows its placeholder among the
  // others rather than past the bottom of the frame.
  await publish('invoicing', 'draft', {
    tenant: logistics, title: 'October price list draft', body: 'A first draft, to be replaced by the final list.',
    meta: { pricelist: '2026-10' },
  });
  await publish('warehouse', 'alarm', {
    tenant: logistics, level: 'error', title: NOTE.alarm,
    body: 'Sensor CR3 reads 9.4 C since 06:12. Check the door seal and the compressor.',
    ack: 'single', onAck: { service: 'orders', path: '/orders/alerts/acked' }, id: 'cr3-temperature',
  });
  // A drill, sent as the real thing would be: its readers see EXERCISE first.
  await publish('warehouse', 'drill', {
    tenant: logistics, level: 'error', exercise: true, title: 'Evacuate hall B by exit 3',
    body: 'The gas detector of hall B has gone off. Leave by exit 3 and gather at assembly point C.',
  });
  await publish('invoicing', 'saturday', {
    tenant: '*', title: 'Billing is read-only on Saturday night',
    body: 'Invoices can be read but not changed on 2026-11-07 from 22:00 to 24:00 UTC.', meta: { change: 'CHG-2291' },
  });
  await publish('invoicing', 'invoice', {
    tenant: logistics, level: 'warning', title: NOTE.invoice,
    body: 'Northwind Traders has not paid the 4820.00 EUR due on 2026-10-20.',
    detail: { service: 'billing', path: '/invoices/INV-2026-0142' },
    actions: [{ label: 'Send a reminder', service: 'billing', path: '/invoices/INV-2026-0142/remind',
      method: 'POST', body: { channel: 'email' } }],
    id: 'overdue-INV-2026-0142', meta: { invoice: 'INV-2026-0142' },
  });
  // From the console, as the tenant page's drawer sends it.
  if (TENANT) {
    await soft('notification from the console', () => api.post(`${ADMIN}/api/tenants/${TENANT}/notifications`, {
      data: { id: 'stock-count-2026-10-24', level: 'success', title: 'Stock count closed',
        body: 'The stock count of 2026-10-24 is closed. 3 differences are left to review.' },
    }));
  }
  if (sent.draft && services.invoicing) {
    await soft('withdraw the draft', () => services.invoicing.delete(`/api/notifications/${sent.draft}`));
  }
  for (const s of Object.values(services)) await s.dispose();

  // The readers: bob closes the alarm for everybody and gives his part of the
  // floor plan; alice has read the alarm and the stock count.
  const reader = async (name) => existsSync(`${tmp}/data-${name}.json`)
    ? request.newContext({ baseURL: DATA, storageState: `${tmp}/data-${name}.json` }) : null;
  const bob = await reader('bob');
  if (bob) {
    // The reader's page names a notification by its own id, read from the
    // list: the sender's id is the sender's.
    const list = await json(await soft('bob reads his list', () => bob.get('/meerkat/notifications.json')));
    for (const it of list?.items ?? []) {
      if (it.title === NOTE.alarm || it.title === NOTE.floor) {
        await soft(`bob acknowledges ${it.title}`, () => bob.post(`/meerkat/notifications/${it.id}/ack`));
      }
    }
    await bob.dispose();
  }
  const alice = await reader('alice');
  if (alice) {
    const list = await json(await soft('alice reads her list', () => alice.get('/meerkat/notifications.json')));
    for (const it of list?.items ?? []) {
      if (it.title === NOTE.alarm || it.title === 'Stock count closed') {
        await soft(`alice reads ${it.title}`, () => alice.post(`/meerkat/notifications/${it.id}/read`));
      }
    }
    await alice.dispose();
  }
  log('notifications laid down');
}

// A data-plane page, as one of the seeded readers: what a user of the
// applications sees, in the light scheme most of them use. In the zone of
// the warehouse rather than the machine's, so the times in the image say
// nothing of where it was taken. And as a reader who has not answered the
// desktop question yet: a headless browser answers it "denied" for them, and
// the page would show the line for a blocked browser instead of its button.
// `as: 'visitor'` is somebody who has not signed in: no session at all.
const readers = {};
// A console page in somebody else's session than root's: the shots of what a
// narrower capability opens.
const consoles = {};
async function consolePage(browser, who) {
  if (!consoles[who]) {
    const ctx = await browser.newContext({
      viewport: VIEW, colorScheme: 'dark', deviceScaleFactor: 1, storageState: `${tmp}/console-${who}.json`,
    });
    consoles[who] = await ctx.newPage();
  }
  return consoles[who];
}

async function readerPage(browser, who) {
  if (!readers[who]) {
    const ctx = await browser.newContext({
      viewport: VIEW, colorScheme: 'light', deviceScaleFactor: 1, timezoneId: 'Europe/Amsterdam',
      ...(who === 'visitor' ? {} : { storageState: `${tmp}/data-${who}.json` }),
    });
    await ctx.addInitScript(() => {
      if (window.Notification) Object.defineProperty(Notification, 'permission', { get: () => 'default' });
    });
    readers[who] = await ctx.newPage();
  }
  return readers[who];
}

// The New notification drawer filled in the way the captions describe: the
// overdue invoice, its detail on Billing, and a reminder sent with POST and a
// JSON body.
async function composeInvoice(page) {
  await page.getByRole('button', { name: /New notification/ }).first().click();
  await page.waitForTimeout(1200);
  const drawer = page.locator('app-tenant-notification-compose');
  await drawer.locator('mat-button-toggle', { hasText: 'Warning' }).locator('button').click();
  await drawer.getByLabel('Title').fill(NOTE.invoice);
  await drawer.getByLabel('Text').fill('Northwind Traders has not paid the 4820.00 EUR due on 2026-10-20.');
  const detail = drawer.locator('section', { has: page.getByRole('heading', { name: 'Detail' }) });
  await detail.locator('mat-button-toggle', { hasText: 'Route' }).locator('button').click();
  await detail.locator('mat-select').first().click();
  await page.getByRole('option', { name: /Billing/ }).first().click();
  await detail.getByLabel('Path').fill('invoices/INV-2026-0142');
  // The answer is chosen in one list now: an acknowledgement, one action or two.
  const actions = drawer.locator('section', { has: page.getByRole('heading', { name: 'Acknowledgement or actions' }) });
  await actions.locator('mat-button-toggle', { hasText: 'One action' }).locator('button').click();
  await actions.getByLabel('Label').first().fill('Send a reminder');
  // The method first, beside the route: POST, which opens the body editor.
  await actions.locator('mat-form-field.method mat-select').first().click();
  await page.getByRole('option', { name: 'POST', exact: true }).click();
  await actions.locator('mat-form-field', { has: page.locator('mat-label', { hasText: /^Route$/ }) })
    .locator('mat-select').first().click();
  await page.getByRole('option', { name: /Billing/ }).first().click();
  await actions.getByLabel('Path').first().fill('invoices/INV-2026-0142/remind');
  await page.waitForTimeout(400);
  // The body is a code editor: the text goes in whole, so its own bracket
  // closing adds nothing.
  await actions.locator('app-json-editor .cm-content').first().click();
  await page.keyboard.insertText('{\n  "channel": "email"\n}');
  // Back up to the Detail heading: the link it opens, then the action and
  // its body, in one frame.
  await detail.evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await page.waitForTimeout(600);
}

// The Application door named the way seedOidc names it: the addresses an
// authority is handed are then the public ones, not the capture's localhost
// with the warning a laptop setup earns.
async function publicDoor(page) {
  await page.request.put(`${ADMIN}/api/settings/tls/doors/app`, {
    data: { proxied: true, names: ['shop.example.com', 'apps.example.com'], proxyAddresses: [] },
  });
}

// A new authority started the way the auth pages tell it: the kind picked,
// then its fields, the values to copy at the top.
async function newAuthority(page, kind) {
  await page.locator('mat-button-toggle', { hasText: kind }).locator('button').click();
  await page.waitForTimeout(500);
}
const fillField = async (page, label, value) => {
  const field = page.locator('app-form-field, mat-form-field', { has: page.locator('mat-label', { hasText: new RegExp(`^\\s*${label}\\s*$`) }) }).first();
  await field.locator('textarea, input').first().fill(value);
};

// The GitHub authority of the seed, its secret in an entry of its own and a
// client id shaped like GitHub's.
async function seedGithubSecret(page) {
  await publicDoor(page);
  await page.request.put(`${ADMIN}/api/vault/infra/github-oauth-secret`, {
    data: { kind: 'secret', value: 'capture-only', description: 'Client secret of the GitHub OAuth app' } });
  await page.request.put(`${ADMIN}/api/auth-providers/github`, {
    data: { id: 'github', kind: 'github', name: 'GitHub', enabled: true,
      config: { clientId: 'Ov23liQ8acme4docs2Xk', clientSecret: '${github-oauth-secret}', allowedOrgs: 'acme' } } });
}

// And put back as the seed left it, after its shot: the vault's shots count
// their entries, and the list of authorities shows this one switched off.
async function dropGithubSecret(page) {
  await page.request.put(`${ADMIN}/api/auth-providers/github`, {
    data: { id: 'github', kind: 'github', name: 'GitHub', enabled: false,
      config: { clientId: 'Iv1.capture', clientSecret: '${stripe-key}', allowedOrgs: 'acme' } } });
  await page.request.delete(`${ADMIN}/api/vault/infra/github-oauth-secret`);
}

const SHOTS = [
  // ── Infra ──
  { file: 'routes-list', path: '/infra/routes' },
  // The Routing test after Play, for /billing/invoices asked as a member of
  // Acme Logistics holding no role: a route for the billing administrators,
  // laid above Billing for this shot, matches but its rule turns the caller
  // away; Billing takes it; the routes below are refused by their paths, and
  // the catch-all, which would match, is never reached.
  {
    file: 'routing-test', path: '/infra/routes', settle: 1600,
    prepare: async (page) => {
      await page.request.put(`${ADMIN}/api/routes/billing-admin`, {
        data: {
          id: 'billing-admin', name: 'Billing (administrators)', order: 0, enabled: true, isUi: true,
          upstream: 'http://billing-admin.svc.acme.internal:8080',
          access: { level: 'auth', roles: ['BILLING_ADMIN'] },
          predicates: [{ type: 'path', args: { patterns: ['/billing/**'] } }],
        },
      });
    },
    act: async (page) => {
      await page.getByRole('button', { name: 'Routing test' }).first().click();
      const dialog = page.locator('mat-dialog-container');
      await dialog.waitFor();
      await dialog.getByLabel('Path').fill('/billing/invoices');
      await dialog.locator('mat-select').nth(1).click();
      await page.getByRole('option', { name: 'Acme Logistics' }).click();
      await page.waitForTimeout(400);
      await dialog.getByRole('button', { name: 'Play' }).click();
      await dialog.locator('.steps .step').first().waitFor();
      await page.mouse.move(5, 5);
      await page.waitForTimeout(900);
    },
    cleanup: (page) => page.request.delete(`${ADMIN}/api/routes/billing-admin`),
  },
  { file: 'route-editor-target', path: '/infra/routes/orders-api/target', prepare: seedPicker, settle: 1600 },
  // The same route while its service is not running: kept, muted in the
  // picker, with the warning under the field.
  {
    file: 'route-editor-target-missing', path: '/infra/routes/orders-api/target', prepare: seedPickerOrdersDown, settle: 1600,
  },
  { file: 'route-editor-security', path: '/infra/routes/orders-api/security' },
  {
    file: 'route-editor-capabilities', path: '/infra/routes/members-admin/security',
    prepare: seedMembersAdmin, cleanup: dropMembersAdmin, settle: 1600,
  },
  // Rate limits: one of each answer to "and over the limit?".
  {
    file: 'route-editor-limits', path: '/infra/routes/orders-api/limits', settle: 1600,
    act: async (page) => {
      // The fixture's own limits make way: the three answers, each chosen on
      // its line, are what the picture is about.
      const limits = page.locator('app-rate-limits');
      while (await limits.getByRole('button', { name: 'Remove' }).count()) {
        await limits.getByRole('button', { name: 'Remove' }).first().evaluate((el) => el.click());
      }
      const add = page.getByRole('button', { name: 'Add a limit', exact: true });
      for (const [i, what] of [[1, 'Throttle'], [2, 'Log only']]) {
        if (i === 1) await add.click();
        await add.click();
        await page.getByLabel('Over the limit').nth(i).click();
        await page.getByRole('option', { name: what }).click();
      }
      await add.evaluate((el) => el.scrollIntoView({ block: 'end' }));
      await page.mouse.move(5, 5);
      await page.waitForTimeout(700);
    },
  },
  { file: 'route-editor-predicates', path: '/infra/routes/orders-api/predicates' },
  { file: 'route-editor-filters', path: '/infra/routes/billing/modin' },
  { file: 'route-editor-color-scheme', path: '/infra/routes/billing/scheme' },
  { file: 'route-editor-custom', path: '/infra/routes/billing/custom' },
  // A front end with no spec names its roles itself: two catalogue roles
  // ticked, each under the name the application tests.
  { file: 'route-editor-rolemap', path: '/infra/routes/billing/rolemap', settle: 1600 },
  { file: 'route-editor-files', path: '/infra/routes/fonts/target', prepare: seedFonts, settle: 1600 },
  // Traces chosen here, metrics and audit said where they are decided, and
  // the value the route's audited calls carry, resolved on its service.
  { file: 'route-editor-telemetry', path: '/infra/routes/orders-api/tracing', settle: 1600 },
  { file: 'endpoint-security', path: '/infra/endpoint-security?route=orders-api', settle: 2000 },
  {
    file: 'endpoint-rule', path: '/infra/endpoint-security?route=orders-api', settle: 2000,
    act: async (page) => {
      await page.getByText('/admin/reindex').first().click();
      await page.waitForTimeout(1000);
    },
  },
  {
    // The mapping drawer, opened from the header: what the service declares,
    // and the catalogue role each one is tied to.
    file: 'endpoint-declared-roles', path: '/infra/endpoint-security?route=orders-api', settle: 2000,
    act: async (page) => {
      await page.getByRole('button', { name: /Import roles \d+\/\d+/ }).first().click();
      await page.waitForTimeout(1000);
    },
  },
  { file: 'endpoint-limits', path: '/infra/endpoint-limits?route=orders-api', settle: 2000 },
  { file: 'endpoint-audit', path: '/infra/endpoint-audit?route=orders-api', settle: 2000 },
  { file: 'auth-providers', path: '/infra/auth-providers' },
  { file: 'auth-provider-editor', path: '/infra/auth-providers/corp-ldap', settle: 1600 },
  {
    // The bottom of the same drawer: what the authority says about people.
    file: 'auth-provider-test', path: '/infra/auth-providers/corp-ldap', settle: 1600,
    act: async (page) => {
      await page.getByText('Seen at sign-in').first().scrollIntoViewIfNeeded();
      await page.waitForTimeout(500);
    },
  },
  { file: 'mail-relay', path: '/infra/mail-relay' },
  { file: 'tls', path: '/infra/tls' },
  { file: 'tls-authorities', path: '/infra/tls', act: click('ACME') },
  { file: 'tls-local', path: '/infra/tls', act: click('On a local machine') },
  // The Application tab, with two public names served by a proxy in front
  // (SSL-14).
  {
    file: 'tls-proxied',
    path: '/infra/tls',
    act: async (page) => {
      await page.getByRole('tab', { name: /Application/ }).click();
      const app = page.getByRole('tabpanel', { name: /Application/ });
      await app.locator('app-door-names').waitFor();
      await app.locator('mat-button-toggle', { hasText: 'A proxy in front' }).locator('button').click();
      await app.getByRole('button', { name: 'Apply' }).click();
      await page.locator('mat-dialog-container').getByRole('button', { name: 'Apply' }).click();
      await page.waitForTimeout(400);
      const input = app.locator('app-door-names mat-chip-grid input').first();
      for (const name of ['shop.example.com', 'apps.example.com']) {
        await input.fill(name);
        await input.press('Enter');
        await page.waitForTimeout(700);
      }
      await input.blur();
      await page.waitForTimeout(600);
    },
  },
  // After tls-proxied, which declares the same public names through the
  // screen: the provider needs one for its issuer.
  // The OIDC / JWT drawer down to its clients, one of each kind of secret.
  { file: 'oidc-clients', path: '/infra/routes', prepare: seedOidc, settle: 1600, act: openOidcDrawer },
  {
    // A new client: the application it is, chosen among the upstreams the
    // routes forward to, and its secret drawn in the form to copy.
    file: 'oidc-client', path: '/infra/routes', settle: 1600,
    act: async (page) => {
      await openOidcDrawer(page);
      await page.getByRole('button', { name: 'New client' }).first().click();
      await page.waitForTimeout(800);
      await pickFreeUpstream(page);
    },
  },
  {
    // Then the routes of that application, those that forward nothing yet
    // ticked to sign their users in through the client.
    file: 'oidc-client-routes', path: '/infra/routes', settle: 1600,
    act: async (page) => {
      await openOidcDrawer(page);
      await page.getByRole('button', { name: 'New client' }).first().click();
      await page.waitForTimeout(800);
      await pickFreeUpstream(page);
      await page.getByRole('button', { name: 'Next' }).click();
      await page.waitForTimeout(600);
    },
  },
  {
    // A sign-in tried for one person through the wiki's client.
    file: 'oidc-try', path: '/infra/routes', settle: 1600,
    act: async (page) => {
      await openOidcDrawer(page);
      // The row's actions show on hover.
      const row = page.locator('app-signing-keys-panel mat-row', { hasText: 'Team wiki' });
      await row.hover();
      // rowActions lifts them out of the row: found on the page.
      await page.getByRole('button', { name: 'Try a sign-in' }).first().click();
      await page.waitForTimeout(900);
      const dialog = page.locator('mat-dialog-container');
      await dialog.locator('mat-select').first().click();
      await page.getByRole('option', { name: /^alice/ }).click();
      await dialog.getByRole('button', { name: 'Try' }).click();
      await page.waitForTimeout(1200);
    },
  },
  // A route signing its people into a client, with the claims it sends.
  { file: 'route-editor-oidc', path: '/infra/routes/wiki/authforward', settle: 1600 },
  // Grafana by headers, as Connecting an application sets it up: three facts
  // under Grafana's header names, and the roles reduced by an expression to
  // the one value Grafana reads. Laid down for its shot, taken away after.
  {
    file: 'route-editor-identity', path: '/infra/routes/grafana/identity', settle: 1600,
    prepare: async (page) => {
      await page.request.put(`${ADMIN}/api/routes/grafana`, { data: {
        id: 'grafana', name: 'Grafana', order: 9, enabled: true, isUi: true,
        upstream: 'http://grafana.monitoring.svc:3000',
        access: { level: 'auth' },
        predicates: [{ type: 'path', args: { patterns: ['/grafana/**'] } }],
        identity: {
          mechanism: 'headers',
          attributes: [
            { field: 'username', as: 'X-WEBAUTH-USER' },
            { field: 'fullname', as: 'X-WEBAUTH-NAME' },
            { field: 'email', as: 'X-WEBAUTH-EMAIL' },
            { field: 'roles', as: 'X-WEBAUTH-ROLE',
              expr: '{{if .Roles | .Keep "ROLE_ADMIN" "grafana-admin"}}Admin{{else if .Roles | .Keep "grafana-editor"}}Editor{{else}}Viewer{{end}}' },
          ],
        },
      } });
    },
    cleanup: (page) => page.request.delete(`${ADMIN}/api/routes/grafana`),
  },
  // Orders API handing the person over as a Signed JWT: the section, and its
  // Preview open on a real token signed by the gateway's key, its claims
  // decoded.
  {
    file: 'route-editor-signed-jwt', path: '/infra/routes/orders-api/authforward', settle: 1600,
    prepare: async (page) => {
      // The public names of the OIDC shots above, which the token's issuer
      // follows: the same picture whether this shot runs alone or with them.
      await publicDoor(page);
      const orders = await (await page.request.get(`${ADMIN}/api/routes/orders-api`)).json();
      await page.request.put(`${ADMIN}/api/routes/orders-api`, { data: { ...orders, identity: {
        mechanism: 'signed-jwt', algorithm: 'ES256', ttl: 'PT2M',
        attributes: [{ field: 'username' }, { field: 'fullname' }, { field: 'email' }, { field: 'roles' }, { field: 'tenant' }],
      } } });
    },
    act: async (page) => {
      await page.getByRole('button', { name: 'Preview' }).first().click();
      const dialog = page.locator('mat-dialog-container');
      await dialog.locator('pre').first().waitFor();
      await dialog.locator('mat-expansion-panel-header', { hasText: 'Decoded claims' }).click();
      await page.mouse.move(5, 5);
      await page.waitForTimeout(900);
    },
    cleanup: async (page) => {
      const orders = await (await page.request.get(`${ADMIN}/api/routes/orders-api`)).json();
      delete orders.identity;
      await page.request.put(`${ADMIN}/api/routes/orders-api`, { data: orders });
    },
  },
  // The authorities' values to copy, on the public names the OIDC shots
  // above gave the Application door.
  // A new OpenID Connect authority, filled in: the Redirect URI to give the
  // provider first, then what the provider gives back. The secret is already
  // in the vault, as the field asks.
  {
    file: 'auth-provider-oidc', path: '/infra/auth-providers/new', settle: 1600,
    prepare: async (page) => {
      await publicDoor(page);
      await page.request.put(`${ADMIN}/api/vault/infra/acme-sso-client-secret`, {
        data: { kind: 'secret', value: 'capture-only', description: 'Client secret of the Acme SSO client' } });
    },
    act: async (page) => {
      await newAuthority(page, 'OpenID Connect');
      await fillField(page, 'Name', 'Acme SSO');
      await fillField(page, 'Issuer', 'https://sso.acme.example/realms/main');
      await fillField(page, 'Client ID', 'meerkat-gateway');
      await fillField(page, 'Client secret', '${acme-sso-client-secret}');
      await fillField(page, 'Allowed e-mail domains', 'acme.example');
      await page.mouse.move(5, 5);
      await page.waitForTimeout(800);
    },
    // The entry goes with the shot: the vault's own shots count theirs.
    cleanup: (page) => page.request.delete(`${ADMIN}/api/vault/infra/acme-sso-client-secret`),
  },
  // A new SAML authority (Enterprise): the three values the identity
  // provider's administrator needs, then its metadata address.
  {
    file: 'auth-provider-saml', path: '/infra/auth-providers/new', settle: 1600, prepare: publicDoor,
    act: async (page) => {
      await newAuthority(page, 'SAML');
      await fillField(page, 'Name', 'Corporate SAML');
      await fillField(page, 'Identity provider metadata URL', 'https://login.acme.example/saml/metadata');
      await fillField(page, 'Allowed e-mail domains', 'acme.example');
      // Back up to the values to copy, which the last field scrolled away.
      await page.locator('mat-button-toggle-group.kinds').evaluate((el) => {
        for (let n = el.parentElement; n; n = n.parentElement) n.scrollTop = 0;
      });
      await page.mouse.move(5, 5);
      await page.waitForTimeout(800);
    },
  },
  // The seed's GitHub authority: the two addresses GitHub asks for, the way
  // to its form, and the organisations let in.
  {
    file: 'auth-provider-github', path: '/infra/auth-providers/github', settle: 1600,
    prepare: seedGithubSecret, cleanup: dropGithubSecret,
  },
  { file: 'access-tokens', path: '/infra/access-tokens' },
  { file: 'mcp', path: '/infra/mcp' },
  { file: 'model', path: '/infra/model' },
  { file: 'opentelemetry', path: '/infra/opentelemetry' },
  { file: 'opentelemetry-collector', path: '/infra/opentelemetry', act: click('No collector yet?') },
  // The Audit tab: its two switches and the selector a log backend keeps it on.
  {
    file: 'opentelemetry-audit', path: '/infra/opentelemetry',
    act: async (page) => {
      await page.getByRole('tab', { name: 'Audit' }).click();
      await page.waitForTimeout(900);
    },
  },
  { file: 'plug', path: '/infra/plug' },
  { file: 'plug-machine', path: '/infra/plug', act: click("On a developer's machine") },
  // Dev mode, for the product page (see openPlug): what a developer runs,
  // with the address developers type. The drawer alone: the screen behind it
  // says the tunnel cannot run on the capture's workstation.
  {
    file: 'dev-plug-machine', path: '/infra/plug', prepare: openPlug, element: 'mat-drawer', until: 'mat-drawer ol.steps',
    act: click("On a developer's machine"),
  },
  // alice's key page, one workstation key deposited.
  { file: 'dev-key', as: 'alice', path: '/profile/dev/key', prepare: depositAliceKey, settle: 1600 },
  // The page met after signing in while services are plugged.
  { file: 'dev-plugged', path: () => pluggedPreview, prepare: previewPlugged, settle: 1600 },
  // The strip on an application page, opened. The last of the four: it puts
  // the tunnel switch back.
  {
    file: 'dev-strip', as: 'alice', path: '/orders/', settle: 1600,
    prepare: async (page) => { await openPlug(page); await seedOrdersUi(page); },
    act: servedStrip, cleanup: dropDevMode,
  },
  // ── Application ──
  { file: 'general', path: '/application/general' },
  { file: 'roles', path: '/application/roles' },
  { file: 'users', path: '/application/users' },
  // An account's form: the addresses it is also known by, under its own.
  { file: 'user-other-addresses', path: () => aliceDrawer, prepare: seedOtherAddresses, settle: 1600 },
  // The same addresses in alice's own profile, awaiting her confirmation.
  { file: 'profile-other-addresses', as: 'alice', path: '/profile', settle: 1600 },
  { file: 'built-in-pages-theme', path: '/application/built-in-pages/theme', settle: 2000 },
  { file: 'built-in-pages-layout', path: '/application/built-in-pages/layout', settle: 2000 },
  { file: 'built-in-pages-branding', path: '/application/built-in-pages/branding', settle: 2000 },
  { file: 'built-in-pages-locale', path: '/application/built-in-pages/locale' },
  // The portal preview is a real iframe doing a handshake before it draws
  // anything: caught too early it publishes an empty bar.
  { file: 'portal', path: '/application/portal', settle: 3500 },
  // The same catalogue in Links mode: its two levels in the list, and beside
  // it the account button's Applications menu, another framed handshake.
  {
    file: 'portal-links', path: '/application/portal', settle: 2000,
    act: async (page) => {
      await page.locator('mat-button-toggle[value="links"] button').click();
      await page.waitForTimeout(2500);
    },
  },
  // A module's drawer: the route and its label on one line, and under them
  // whether the bar makes room for the page.
  {
    file: 'portal-module', path: '/application/portal', settle: 3500,
    act: async (page) => {
      await page.getByRole('button', { name: 'Add a module' }).first().click();
      const drawer = page.locator('app-module-editor');
      // The floating label lies over an empty select: the click goes through it.
      await drawer.locator('mat-select').first().click({ force: true });
      await page.getByRole('option', { name: /Docs portal/ }).first().click();
      await drawer.getByLabel('Label', { exact: true }).fill('Documentation');
      await page.waitForTimeout(800);
    },
  },
  // The companion app's menu on phones: its entries, one on a page inside
  // Billing, the Notifications row always in it, and the app drawn in light.
  {
    file: 'mobile-phone', path: '/application/mobile', prepare: seedMobile, cleanup: dropMobile, settle: 2000,
  },
  // The tablet's own menu, its preview in dark.
  {
    file: 'mobile-tablet', path: '/application/mobile', prepare: seedMobile, cleanup: dropMobile, settle: 2000,
    act: async (page) => {
      await page.locator('mat-button-toggle[value="tablet"] button').click();
      await page.locator('mat-button-toggle[value="dark"] button').click();
      // Off the toggle, or its tooltip is in the picture.
      await page.locator('h2.title').hover();
      await page.waitForTimeout(900);
    },
  },
  { file: 'security', path: '/application/security' },
  // ── Tenants ──
  { file: 'tenants', path: '/tenants' },
  // The tenant menu, open: the others with their description, and the button
  // that creates one beside the name.
  {
    file: 'tenant-switch', path: () => TENANT && `/tenants/${TENANT}/members`, settle: 1200,
    act: async (page) => {
      await page.getByRole('button', { name: 'Change tenant' }).click();
      await page.locator('.tenant-switch-menu').waitFor();
      await page.mouse.move(700, 500);
      await page.waitForTimeout(700);
    },
  },
  { file: 'groups', path: () => TENANT && `/tenants/${TENANT}/groups` },
  { file: 'members', path: () => TENANT && `/tenants/${TENANT}/members` },
  // General, scrolled to the fields the tenant defines for itself and for its
  // members, each with the name a service reads it under.
  {
    file: 'tenant-fields', path: () => TENANT && `/tenants/${TENANT}/general`, settle: 1200,
    act: async (page) => {
      await page.getByText("Tenant's own fields").first().evaluate((el) => el.scrollIntoView({ block: 'start' }));
      await page.waitForTimeout(600);
    },
  },
  // A member's drawer: the account, then the values of the member fields.
  {
    file: 'member-fields', path: () => TENANT && `/tenants/${TENANT}/members`, settle: 1200,
    act: async (page) => {
      await page.getByText('Alice Martin').first().click();
      await page.locator('mat-drawer').getByText('Warehouse').first().waitFor();
      await page.mouse.move(5, 5);
      await page.waitForTimeout(900);
    },
  },
  { file: 'group-rules', path: () => TENANT && RULE && `/tenants/${TENANT}/rules/${RULE}`, settle: 1600 },
  // ── Vault ──
  { file: 'vault', path: '/vault' },
  { file: 'vault-attention', path: '/vault', prepare: vaultAttention, settle: 1200, cleanup: (page) => page.unroute('**/api/vault') },
  // ── Data plane ──
  { file: 'traffic', path: '/data-plane/metrics', settle: 2500 },
  {
    // The same screen, scrolled to the ranking of routes.
    file: 'metrics', path: '/data-plane/metrics', settle: 2500,
    act: async (page) => {
      await page.getByText('Slowest').first().scrollIntoViewIfNeeded();
      await page.waitForTimeout(500);
    },
  },
  { file: 'sessions', path: '/data-plane/sessions' },
  { file: 'scheduler', path: '/data-plane/scheduler' },
  {
    // A run in flight, its progress reported by the service, over the run
    // that failed just before it.
    file: 'scheduler-run', path: '/data-plane/scheduler', prepare: seedRunInFlight, cleanup: dropRunInFlight, settle: 1600,
    act: async (page) => {
      await page.getByText('Close the quarter').first().click();
      await page.locator('mat-drawer mat-progress-bar').first().waitFor();
      await page.mouse.move(5, 5);
      await page.waitForTimeout(1200);
    },
  },
  {
    // The Access drawer: the Meerkat token mode, its Mint a token, and the
    // one service let in. A fresh installation starts in None; this is the
    // state an upgraded one keeps. Cluster token is offered on Kubernetes
    // only, which a workstation is not: the answer says Kubernetes, so the
    // drawer shows the three modes the page describes.
    file: 'scheduler-access', path: '/data-plane/scheduler',
    prepare: async (page) => {
      await page.request.put(`${ADMIN}/api/settings/internal-access`, { data: { mode: 'token', callers: ['orders-api'] } });
      await page.route('**/api/settings/internal-access', async (r) => {
        if (r.request().method() !== 'GET') return r.continue();
        const res = await r.fetch();
        const view = await res.json();
        r.fulfill({ response: res, json: { ...view, modes: ['none', 'token', 'cluster'], platform: 'kubernetes' } });
      });
    },
    act: async (page) => {
      await page.getByRole('button', { name: 'Access', exact: true }).first().click();
      await page.waitForTimeout(1200);
    },
  },
  { file: 'issues', path: '/data-plane/issues' },
  // ── Meerkat ──
  { file: 'audit', path: '/system/audit' },
  {
    file: 'logs', path: '/system/logs', settle: 1800,
    act: async (page) => {
      await page.getByText('upstream error').first().click();
      await page.waitForTimeout(600);
    },
  },
  // The loom, what runs against a configuration that differs from it, on its
  // differences: the screen, the portal drawn, and where a result goes.
  { file: 'configuration', path: () => composePath, prepare: seedCompose, settle: 1800, act: onlyDifferences },
  {
    file: 'configuration-portal', path: () => composePath, prepare: seedCompose, settle: 1800,
    act: async (page) => {
      await onlyDifferences(page);
      const block = page.locator('fieldset.block', { has: page.locator('legend', { hasText: /^portal$/ }) });
      await block.evaluate((el) => el.scrollIntoView({ block: 'center' }));
      await page.waitForTimeout(1200);
    },
  },
  // A code block rewritten on the other side: its code, line by line.
  {
    file: 'configuration-code', path: () => composePath, prepare: seedCompose, settle: 1800,
    act: async (page) => {
      await onlyDifferences(page);
      await page.locator('button.codebtn').first().click();
      await page.locator('app-code-diff-dialog .cm-mergeView').first().waitFor();
      await page.waitForTimeout(800);
    },
  },
  {
    file: 'configuration-save', path: () => composePath, prepare: seedCompose, settle: 1800,
    act: async (page) => {
      await onlyDifferences(page);
      await page.getByRole('button', { name: 'Save' }).click();
      await page.waitForTimeout(500);
    },
  },
  {
    file: 'configuration-file', path: () => composePath, prepare: seedCompose, settle: 1800,
    act: async (page) => {
      await page.getByRole('button', { name: 'Save' }).click();
      await page.getByRole('menuitem', { name: 'On the filesystem' }).click();
      await page.locator('app-save-file-dialog').waitFor();
      // A plain file: what it leaves behind is the point of the picture.
      await page.getByRole('radio', { name: 'As a file' }).check();
      await page.locator('app-save-file-dialog li', { hasText: 'API specs' }).waitFor();
      await page.waitForTimeout(500);
    },
  },
  // The tape: a restore point per change, the seed's day of them.
  {
    // The pointer on dmitri's point: its actions show at the line's end.
    file: 'configuration-history', path: '/system/configuration/history', prepare: seedHistory, settle: 1600,
    act: async (page) => {
      await page.locator('mat-row', { hasText: 'dmitri' }).first().hover();
      await page.waitForTimeout(600);
    },
  },
  { file: 'database', path: '/system/configuration/database' },
  {
    // The move to PostgreSQL, as the procedure reads before the copy: the
    // target filled in, the SQL that creates it, the steps still to do.
    file: 'database-migrate', path: '/system/configuration/database',
    act: async (page) => {
      await page.locator('mat-button-toggle', { hasText: 'PostgreSQL' }).locator('button').click();
      await page.locator('mat-button-toggle', { hasText: 'A server' }).locator('button').click();
      await page.getByLabel('Host').fill('pg-primary.db.svc');
      await page.getByText('How to migrate').scrollIntoViewIfNeeded();
      await page.mouse.wheel(0, 320);
      await page.waitForTimeout(600);
    },
  },
  { file: 'api-reference', path: '/system/api', settle: 2500 },
  { file: 'release-notes', path: '/system/release-notes' },
  // What serves the installation. The capture runs ONE gateway whose services
  // are names that resolve nowhere, so the screen it would draw is a lone node
  // and a wall of red: the answer is completed here into the cluster the page
  // explains - three instances on PostgreSQL, the routes' own services, most
  // answering. The routes, their addresses and the schema stay the gateway's.
  // ── What each capability opens: the console in a narrower session ──
  { file: 'capability-infra-admin', path: '/infra/routes', console: 'dmitri', settle: 1800 },
  { file: 'capability-app-admin', path: '/application/users', console: 'carla', settle: 1800 },
  { file: 'capability-tenant-admin', path: () => TENANT && `/tenants/${TENANT}/members`, console: 'alice', settle: 1800 },
  { file: 'capability-none', path: '/', console: 'bob', settle: 1800, blur: ['dl.license dd:nth-of-type(1)', 'dl.license dd:nth-of-type(2)'] },
  { file: 'topology', path: '/infra/topology', prepare: clusterTopology, cleanup: (page) => page.unroute('**/api/infrastructure') },
  // The license the capture ran with is ours: who holds it and its id are
  // blurred, the rest (edition, coverage, dates, features) is what to read.
  { file: 'license', path: '/system/license', blur: ['dl.license dd:nth-of-type(1)', 'dl.license dd:nth-of-type(2)'] },
  // ── Notifications (Enterprise) - last, see seedNotifications ──
  { file: 'notifications', path: '/data-plane/notifications', prepare: seedNotifications, settle: 1600 },
  {
    // Root's drawer: the gateway's switch, a checkbox per tenant, the cap.
    file: 'notifications-settings', path: '/data-plane/notifications', prepare: seedNotifications, settle: 1600,
    act: click('Settings'),
  },
  {
    // The Access drawer: who may call the publishing API on the internal
    // plane, the same three modes as the scheduler's.
    file: 'notifications-access', path: '/data-plane/notifications', prepare: seedNotifications, settle: 1600,
    act: async (page) => {
      await page.getByRole('button', { name: 'Access', exact: true }).first().click();
      await page.waitForTimeout(1200);
    },
  },
  {
    // What the API button opens: the publishing API in the developer docs,
    // beside the routes' contracts, read and tried by a developer.
    file: 'notifications-api', as: 'alice', path: '/meerkat/apidocs/#internal/notifications', settle: 3000,
  },
  {
    // The pointer on the overdue invoice: its row actions, Replace and
    // Withdraw, show at the line's end.
    file: 'tenant-notifications', path: () => TENANT && `/tenants/${TENANT}/notifications`,
    prepare: seedNotifications, settle: 1600,
    act: async (page) => {
      await page.locator('mat-row', { hasText: NOTE.invoice }).first().hover();
      await page.waitForTimeout(600);
    },
  },
  {
    // Replace on the same row: the New notification drawer filled from it,
    // under a new id, its metadata kept, More unfolded to show both.
    file: 'notification-replace', path: () => TENANT && `/tenants/${TENANT}/notifications`,
    prepare: seedNotifications, settle: 1600,
    act: async (page) => {
      await page.locator('mat-row', { hasText: NOTE.invoice }).first().hover();
      await page.getByRole('button', { name: 'Replace', exact: true }).first().click();
      await page.waitForTimeout(1200);
      const drawer = page.locator('app-tenant-notification-compose');
      const more = drawer.locator('mat-expansion-panel.more');
      if ((await more.getAttribute('class'))?.includes('mat-expanded') !== true) {
        await more.locator('mat-expansion-panel-header').click();
        await page.waitForTimeout(600);
      }
      await more.evaluate((el) => el.scrollIntoView({ block: 'end' }));
      await page.waitForTimeout(600);
    },
  },
  {
    // The instruction asked of every reader: bob gave his, alice and carla
    // still owe theirs.
    file: 'tenant-notification-detail', path: () => TENANT && `/tenants/${TENANT}/notifications`,
    prepare: seedNotifications, settle: 1600,
    act: async (page) => {
      await page.getByText(NOTE.floor).first().click();
      await page.waitForTimeout(1200);
    },
  },
  {
    file: 'notification-compose', path: () => TENANT && `/tenants/${TENANT}/notifications`,
    prepare: seedNotifications, settle: 1600, act: composeInvoice,
  },
  {
    // The same message, as a service would send it.
    file: 'notification-compose-json', path: () => TENANT && `/tenants/${TENANT}/notifications`,
    prepare: seedNotifications, settle: 1600,
    act: async (page) => {
      await composeInvoice(page);
      await page.getByRole('tab', { name: 'JSON' }).or(page.getByRole('link', { name: 'JSON' })).first().click();
      await page.waitForTimeout(1000);
    },
  },
  // The Notifications page card, and the bar's bell with its sample count.
  { file: 'portal-notifications', path: '/application/portal', prepare: seedNotifications, settle: 3500 },
  {
    // alice's own page, on the data plane: the rows as the drawer draws them,
    // with Delete and Close at the end of the title, and under each its
    // action, Open and Acknowledge; the floor plan she still owes.
    file: 'notifications-page', as: 'alice', path: '/meerkat/notifications', prepare: seedNotifications, settle: 1600,
  },
  {
    // The bell of the bar opened over an application: the drawer under the
    // header, against the right edge.
    file: 'notifications-drawer', as: 'alice', path: '/billing/', prepare: seedNotifications, settle: 2000,
    act: async (page) => {
      await page.locator('meerkat-portal-nav .bell').click();
      await page.locator('meerkat-notify-drawer .nr').first().waitFor({ timeout: 5000 }).catch(() => {});
      await page.waitForTimeout(700);
    },
  },
  // The refusal page: bob, a member with no role, opening an application
  // that asks for one.
  {
    file: 'refused', as: 'bob', path: '/payroll/', settle: 1600,
    prepare: async (page) => { await seedNotifications(page); await seedRefusals(page); },
  },
  // The tenant chooser: alice, in Acme Logistics, opening an application of
  // Acme Retail, where she is a member too.
  {
    file: 'select-tenant', as: 'alice', path: '/tills/', settle: 1600,
    prepare: async (page) => { await seedNotifications(page); await seedRefusals(page); },
    cleanup: dropRefusals,
  },
  // An application page with the account button's menu open, its
  // Applications submenu unfolded.
  {
    file: 'user-button-menu', as: 'alice', path: '/orders/', settle: 2000,
    prepare: async (page) => { await seedNotifications(page); await seedOrdersApp(page); },
    act: async (page) => {
      await userMenu(page);
      await page.locator('meerkat-user-button .has-sub[data-sub="apps"] > button').hover();
      await page.waitForTimeout(700);
    },
    cleanup: dropOrdersApp,
  },
  // Report an issue: a description, the screen captured and cropped to the
  // part that is wrong.
  {
    file: 'issue-report', on: issueBrowser, path: '/orders/', settle: 2000,
    prepare: async (page) => { await seedNotifications(page); await seedOrdersApp(page); },
    act: async (page) => {
      await userMenu(page);
      await page.locator('meerkat-user-button #issue').click();
      const panel = page.locator('.ip');
      await panel.waitFor();
      await panel.locator('.ip-desc').fill('The total of SO-10481 is wrong: the invoice says 395.50 EUR.');
      await panel.locator('.ip-screen').click();
      await panel.locator('.ip-crop').waitFor();
      await panel.locator('.ip-crop').click();
      const ov = await panel.locator('.ip-ov').boundingBox();
      // The table, cut out of the whole tab.
      await page.mouse.move(ov.x + ov.width * 0.19, ov.y + ov.height * 0.15);
      await page.mouse.down();
      await page.mouse.move(ov.x + ov.width * 0.66, ov.y + ov.height * 0.31, { steps: 8 });
      await page.mouse.up();
      await panel.locator('.ip-apply').click();
      await page.mouse.move(5, 5);
      await page.waitForTimeout(800);
    },
    cleanup: async (page) => {
      await dropOrdersApp(page);
      await fullBrowser?.close();
      fullBrowser = null;
    },
  },
  // The UI test mode: Developer, UI test mode, a user and two roles, Apply -
  // the page seen as that user, in its amber frame.
  {
    file: 'ui-test-mode', as: 'alice', path: '/orders/', settle: 2000,
    prepare: async (page) => { await seedNotifications(page); await seedOrdersApp(page); },
    act: async (page) => {
      await userMenu(page);
      await page.locator('meerkat-user-button .has-sub > button', { hasText: 'Developer' }).hover();
      await page.waitForTimeout(400);
      await page.locator('meerkat-user-button #devtools').click();
      await page.locator('.db-user').waitFor();
      await page.locator('.db-user').fill('bob');
      await page.locator('.db-roles-btn').click();
      // The list starts on the developer's own roles: the test's are these two.
      for (const box of await page.locator('.db-pop input:checked').all()) await box.uncheck();
      for (const role of ['BILLING', 'OPS']) {
        await page.locator('.db-pop label', { has: page.locator('span', { hasText: new RegExp(`^${role}$`) }) }).locator('input').check();
      }
      await page.locator('.db-apply').click();
      await page.waitForLoadState('networkidle');
      await page.waitForTimeout(2000);
      // The page reloaded as bob: the roles list opened again, to show them.
      await page.locator('.db-roles-btn').click();
      await page.mouse.move(5, 500);
      await page.waitForTimeout(500);
    },
    cleanup: dropOrdersApp,
  },
  // The developers' Swagger: an operation opened in Try it out, the calls
  // made as a role picked in the bar.
  {
    file: 'dev-apidocs', as: 'alice', path: '/meerkat/apidocs/', settle: 2500,
    act: async (page) => {
      const step = async (what, fn) => {
        try {
          await fn();
        } catch (e) {
          throw new Error(`${what}: ${e.message.split('\n')[0]}`);
        }
      };
      // The identity first: picking it draws the page again, which would
      // fold an operation opened before.
      await step('By roles', () => page.locator('#roles-btn').click({ timeout: 8000, force: true }));
      await step('the role', () => page.locator('#pop-roles label').filter({ hasText: /^BILLING_ADMIN$/ }).click({ timeout: 8000 }));
      await page.waitForTimeout(800);
      // The page opens its operations in Try it out already: Execute is there.
      await step('the operation', () => page.locator('.opblock-delete .opblock-summary-path').first().click({ timeout: 8000 }));
      await page.locator('.opblock-delete .execute').first().waitFor({ timeout: 8000 });
      await page.waitForTimeout(400);
      // The roles list opened again over it, to show what Try it out sends.
      await step('By roles again', () => page.locator('#roles-btn').click({ timeout: 8000, force: true }));
      await page.mouse.move(5, 900);
      await page.waitForTimeout(800);
    },
  },
  // The companion app, paired from the profile: the QR after Confirm it is
  // you, scanned, and the boxes for the code the phone now shows.
  {
    file: 'mobile-pair', on: phoneBrowser, path: '/profile/mobile', prepare: seedMobile, settle: 1200,
    act: scanFromPhone,
  },
  // The next sign-in, stopped on the phone: the two digits to find on it.
  {
    file: 'phone-approval', on: phoneBrowser, prepare: seedMobile, act: approveFromPhone, cleanup: dropPhone,
  },
  // Approving sign-ins on a phone, in every edition: the profile's Security
  // entry, the QR drawn once the person confirmed it is them, paired through
  // the push relay (no address of the gateway in it).
  {
    file: 'phone-profile', on: phoneBrowser, path: '/profile/phone', prepare: allowPhoneApproval, settle: 1200,
    act: showPhoneQr,
  },
  // Test mode open (MOBILE-08): the Mobile screen with the temporary address,
  // the time it closes and who opened it, the console's banner above.
  {
    file: 'mobile-test-mode', path: '/application/mobile', prepare: openTestAddress, settle: 2000,
    act: async (page) => {
      await page.getByText('Test mode', { exact: true }).first().scrollIntoViewIfNeeded();
      await page.waitForTimeout(600);
    },
  },
  // The profile's page while it is open: the QR carries the test address,
  // and the page says until when.
  {
    file: 'mobile-pair-test', on: phoneBrowser, path: '/profile/mobile', settle: 1200,
    act: showTestQr, cleanup: closeTestAddress,
  },
  // The page a browser gets where no route serves - last, since the
  // catch-all has to go for any path to be unserved, and the portal for the
  // second shape. Behind the portal, as alice: her bar, and the way on is its
  // menu.
  {
    file: 'not-found-portal', as: 'alice', path: '/reports/2025-q3', prepare: dropCatchAll, settle: 1600,
  },
  // Without the portal, as a visitor who has not signed in: the sign-in
  // pages' frame, the applications open to anybody, and Sign in.
  {
    file: 'not-found', as: 'visitor', path: '/reports/2025-q3', settle: 1600,
    prepare: async (page) => {
      await dropCatchAll(page);
      const settings = await (await page.request.get(`${ADMIN}/api/settings`)).json();
      await page.request.put(`${ADMIN}/api/settings`, { data: { ...settings, portal: { ...settings.portal, mode: 'none' } } });
    },
  },
];

// ─── the applications' side, as their users meet it ─────────────────────────
//
// The Orders page of the dev shots (seedOrdersUi), served by the gateway
// itself, made a full application page: the colour switch, three languages,
// and the account button floating over it - the portal in Links mode, so the
// button carries the Applications menu the bar would otherwise hold. Laid
// down for its shots, taken away after each.
let portalModeBefore = '';
async function seedOrdersApp(page) {
  await seedOrdersUi(page);
  await page.request.put(`${ADMIN}/api/routes/orders-ui`, {
    data: {
      ...ORDERS_UI,
      ui: {
        userButton: { enabled: true },
        scheme: { driven: true, mechanism: 'class', tag: 'html', light: 'orders-light', dark: 'orders-dark' },
      },
      locales: { speaks: ['en', 'fr', 'de'] },
    },
  });
  const settings = await (await page.request.get(`${ADMIN}/api/settings`)).json();
  if (settings.portal.mode !== 'links') {
    portalModeBefore = settings.portal.mode;
    await page.request.put(`${ADMIN}/api/settings`, { data: { ...settings, portal: { ...settings.portal, mode: 'links' } } });
  }
}
async function dropOrdersApp(page) {
  const root = await request.newContext({ storageState: `${tmp}/state.json` });
  await root.delete(`${ADMIN}/api/routes/orders-ui`).catch(() => {});
  if (portalModeBefore) {
    const settings = await (await root.get(`${ADMIN}/api/settings`)).json();
    await root.put(`${ADMIN}/api/settings`, { data: { ...settings, portal: { ...settings.portal, mode: portalModeBefore } } });
    portalModeBefore = '';
  }
  await root.dispose();
  void page;
}
// The issue panel's screenshot is the browser's own screen capture, which
// the headless shell the other shots run in does not have: this one runs in
// the full Chromium, headless, where the tab is accepted at once instead of
// the person picking it in the browser's dialog.
let fullBrowser = null;
async function issueBrowser() {
  fullBrowser ??= await chromium.launch({ channel: 'chromium', args: ['--auto-accept-this-tab-capture'] });
  const ctx = await fullBrowser.newContext({
    viewport: VIEW, colorScheme: 'light', deviceScaleFactor: 1, timezoneId: 'Europe/Amsterdam', locale: 'en-US',
    storageState: `${tmp}/data-alice.json`,
  });
  return ctx.newPage();
}
const userMenu = async (page) => {
  await page.locator('meerkat-user-button #toggle').click();
  await page.locator('meerkat-user-button #menu').waitFor();
  await page.waitForTimeout(500);
};

// A UI route that asks for a role bob does not hold, and one that belongs to
// the other tenant: the refusal page, and the tenant chooser, met the way a
// person meets them - by opening the address.
async function seedRefusals(page) {
  await page.request.put(`${ADMIN}/api/routes/payroll`, {
    data: {
      id: 'payroll', name: 'Payroll', order: 0, enabled: true, isUi: true,
      upstream: 'http://payroll.svc.acme.internal:8080',
      access: { level: 'auth', roles: ['BILLING_ADMIN'] },
      predicates: [{ type: 'path', args: { patterns: ['/payroll/**'] } }],
      ui: { userButton: { enabled: true } },
    },
  });
  if (RETAIL) {
    await page.request.put(`${ADMIN}/api/routes/tills`, {
      data: {
        id: 'tills', name: 'Store tills', order: 0, enabled: true, isUi: true,
        upstream: 'http://tills.svc.acme.internal:8080',
        access: { level: 'tenants', tenants: [RETAIL] },
        predicates: [{ type: 'path', args: { patterns: ['/tills/**'] } }],
        ui: { userButton: { enabled: true } },
      },
    });
  }
}
async function dropRefusals() {
  const root = await request.newContext({ storageState: `${tmp}/state.json` });
  for (const id of ['payroll', 'tills']) await root.delete(`${ADMIN}/api/routes/${id}`).catch(() => {});
  await root.dispose();
}

// The companion app's pairing and the sign-in it then approves (Enterprise).
// A phone is what is missing on a workstation, so it is played here the way
// the app speaks (PROTOCOL.md): a P-256 device key, the QR's token posted to
// pair, requests signed by that key, an approval key of its own. Everything
// the browser shows is the gateway's real answer to those calls.
//
// The page warns a visitor on plain http that a phone will not pair; a real
// installation is reached over HTTPS, so the browser here comes through the
// way a TLS proxy sends it, X-Forwarded-Proto: https from a local address.
const phone = { key: null, approval: null, id: '', code: '', ctx: null, page: null };
const deviceKey = () => {
  const { publicKey, privateKey } = generateKeyPairSync('ec', { namedCurve: 'P-256' });
  return { pub: publicKey.export({ type: 'spki', format: 'der' }).toString('base64'), priv: privateKey };
};
async function phoneCall(method, path, data) {
  const body = data === undefined ? '' : JSON.stringify(data);
  const unix = String(Math.floor(Date.now() / 1000));
  const sum = createHash('sha256').update(body).digest('hex');
  const sig = signWith('sha256', Buffer.from(`${method}\n${path}\n${unix}\n${sum}`), phone.key.priv).toString('base64');
  const api = await request.newContext({ baseURL: DATA });
  const r = await api.fetch(path, {
    method, data: body || undefined,
    headers: { 'X-Meerkat-Pairing': phone.id, 'X-Meerkat-Time': unix, 'X-Meerkat-Signature': sig,
      ...(body ? { 'Content-Type': 'application/json' } : {}) },
  });
  const out = { status: r.status(), text: await r.text() };
  await api.dispose();
  return out;
}
// alice, signed in through the sign-in page in a browser of her own.
async function signInOverHttps(page) {
  await page.goto(`${DATA}/login`);
  await page.locator('input[name=username]').fill('alice');
  await page.locator('input[name=password]').fill('Capture-User-Password-1');
  await page.locator('input[name=password]').press('Enter');
  await page.waitForLoadState('networkidle');
  if (page.url().includes('/select-tenant')) {
    await page.getByText('Acme Logistics').first().click();
    await page.waitForLoadState('networkidle');
  }
}
async function phoneBrowser(browser) {
  if (!phone.page) {
    phone.ctx = await browser.newContext({
      viewport: VIEW, colorScheme: 'light', deviceScaleFactor: 1, timezoneId: 'Europe/Amsterdam',
      extraHTTPHeaders: { 'X-Forwarded-Proto': 'https' },
    });
    phone.page = await phone.ctx.newPage();
    await signInOverHttps(phone.page);
  }
  return phone.page;
}
// The QR shown after the person proved it is them, then scanned: the page
// asks for the six digits the phone now displays.
async function scanFromPhone(page) {
  const tokens = page.waitForResponse((r) => r.url().endsWith('/meerkat/mobile/v1/pairing-tokens')).catch(() => null);
  await page.locator('a.mb-prove').click();
  // Confirm it is you: the proof chosen is the password.
  await page.getByText('My password', { exact: true }).click();
  await page.locator('input[name=password]').fill('Capture-User-Password-1');
  await page.locator('input[name=password]').press('Enter');
  const answer = await tokens;
  if (!answer) throw new Error(`no pairing code was drawn on ${page.url()}`);
  const token = new URL((await answer.json()).url).searchParams.get('t');
  await page.locator('#mb-qr[src^="data:"]').waitFor();
  phone.key = deviceKey();
  const api = await request.newContext({ baseURL: DATA });
  const r = await api.post('/meerkat/mobile/v1/pair', { data: {
    token, platform: 'android', format: 'phone', name: 'Pixel 8', model: 'Pixel 8', publicKey: phone.key.pub, app: '1.0.0',
  } });
  if (r.status() !== 201) throw new Error(`pair: ${r.status()} ${await r.text()}`);
  ({ id: phone.id, code: phone.code } = await r.json());
  await api.dispose();
  await page.locator('#mb-codebox:not([hidden])').waitFor();
  await page.waitForTimeout(600);
}
// The approval switched on by root: the profile then offers its entry.
async function allowPhoneApproval() {
  const root = await request.newContext({ storageState: `${tmp}/state.json` });
  const settings = await (await root.get(`${ADMIN}/api/settings`)).json();
  const on = await root.put(`${ADMIN}/api/settings`, { data: { ...settings, mfaPhoneApproval: true } });
  if (!on.ok()) throw new Error(`phone approval: ${on.status()} ${await on.text()}`);
  await root.dispose();
}
// The profile's page for the phones that approve: Confirm it is you, then the
// QR, which the page asks the gateway for.
async function showPhoneQr(page) {
  const prove = page.locator('a.ph-prove');
  if (await prove.isVisible()) {
    await prove.click();
    await page.getByText('My password', { exact: true }).click();
    await page.locator('input[name=password]').fill('Capture-User-Password-1');
    await page.locator('input[name=password]').press('Enter');
  }
  await page.locator('#ph-qr[src^="data:"]').waitFor({ timeout: 15000 });
  await page.waitForTimeout(600);
}
// The code typed, the phone given its approval key, the approval switched
// on; then a fresh sign-in, which stops on the phone.
async function approveFromPhone(page) {
  if (!phone.id) throw new Error('no phone paired: run mobile-pair first');
  const confirmed = page.waitForResponse((r) => r.url().includes('/confirm')).catch(() => null);
  // Typed as a person does: each digit moves to the next box, the sixth sends.
  await page.locator('#mb-digits input').first().click();
  await page.keyboard.type(phone.code, { delay: 60 });
  const answer = await confirmed;
  if (answer?.status() !== 204) throw new Error(`the code was not taken: ${answer?.status()}`);
  const root = await request.newContext({ storageState: `${tmp}/state.json` });
  const settings = await (await root.get(`${ADMIN}/api/settings`)).json();
  const on = await root.put(`${ADMIN}/api/settings`, { data: { ...settings, mfaPhoneApproval: true } });
  if (!on.ok()) throw new Error(`phone approval: ${on.status()} ${await on.text()}`);
  await root.dispose();
  phone.approval = deviceKey();
  const proof = signWith('sha256', Buffer.from(`meerkat-approval-key/v1\n${phone.id}\n${phone.approval.pub}`),
    phone.approval.priv).toString('base64');
  const k = await phoneCall('PUT', '/meerkat/mobile/v1/pairings/self/approval-key', { publicKey: phone.approval.pub, signature: proof });
  if (k.status !== 204) throw new Error(`approval key: ${k.status} ${k.text}`);
  await phone.ctx.clearCookies();
  await page.goto(`${DATA}/login`);
  await page.locator('input[name=username]').fill('alice');
  await page.locator('input[name=password]').fill('Capture-User-Password-1');
  await page.locator('input[name=password]').press('Enter');
  await page.waitForURL(/phone-approval/);
  await page.waitForTimeout(1500);
}
async function dropPhone(page) {
  const root = await request.newContext({ storageState: `${tmp}/state.json` });
  const settings = await (await root.get(`${ADMIN}/api/settings`)).json();
  await root.put(`${ADMIN}/api/settings`, { data: { ...settings, mfaPhoneApproval: false } });
  await dropMobile({ request: root });
  await root.dispose();
}

// A long task as the scheduler runs it (SCHED): a stand-in for the orders
// service, in this process, answering the way the API page tells a service
// to - a refusal the first time, then 202 and a progress report on the
// internal plane. The drawer shows the run in flight over the failed one.
//
// A schedule's call is a request on the application port, through the
// route's rules: the fixture's orders route also wants an API version
// header the schedules do not send, so for this shot it matches on path and
// method alone, and points at the stand-in. Both are put back after.
let jobService = null;
let ordersBefore = null;
let quarterId = '';
async function seedRunInFlight(page) {
  const api = page.request;
  let calls = 0;
  let run = '';
  jobService = createServer((req, res) => {
    req.resume();
    req.on('end', () => {
      calls += 1;
      if (calls === 1) {
        res.writeHead(409, { 'Content-Type': 'text/plain' });
        res.end('the ledger is still importing the last day of the quarter');
        return;
      }
      run = String(req.headers['meerkat-job-run'] ?? '');
      res.writeHead(202);
      res.end();
    });
  });
  await new Promise((r) => jobService.listen(0, '127.0.0.1', r));
  ordersBefore = await (await api.get(`${ADMIN}/api/routes/orders-api`)).json();
  await api.put(`${ADMIN}/api/routes/orders-api`, { data: {
    ...ordersBefore,
    upstream: `http://127.0.0.1:${jobService.address().port}`,
    predicates: ordersBefore.predicates.filter((p) => p.type !== 'header'),
  } });
  const list = await (await api.get(`${ADMIN}/api/schedules`)).json();
  quarterId = (Array.isArray(list) ? list : list.schedules ?? []).find((s) => s.name === 'Close the quarter')?.id ?? '';
  if (!quarterId) throw new Error('no Close the quarter schedule');
  const runNow = () => api.post(`${ADMIN}/api/schedules/${quarterId}/run`);
  const until = async (test) => {
    for (let i = 0; i < 40 && !test(); i++) await new Promise((r) => setTimeout(r, 250));
  };
  await runNow();
  await until(() => calls >= 1);
  // The failed run closed before the next one starts.
  await new Promise((r) => setTimeout(r, 1500));
  await runNow();
  await until(() => !!run);
  if (!run) throw new Error(`the stand-in was called ${calls} time(s), never with a run to report on`);
  const internal = await request.newContext({ baseURL: INTERNAL });
  const rep = await internal.patch(`/api/schedules/${quarterId}/run`, {
    data: { run, progress: 36, detail: '1 204 / 3 310 invoices locked' } });
  if (rep.status() !== 204) log(`! progress report: ${rep.status()} ${await rep.text()}`);
  await internal.dispose();
}
async function dropRunInFlight(page) {
  const api = page.request;
  if (quarterId) await api.delete(`${ADMIN}/api/schedules/${quarterId}/run`).catch(() => {});
  if (ordersBefore) {
    const now = await (await api.get(`${ADMIN}/api/routes/orders-api`)).json();
    await api.put(`${ADMIN}/api/routes/orders-api`, { data: { ...now, upstream: ordersBefore.upstream, predicates: ordersBefore.predicates } });
    ordersBefore = null;
  }
  if (jobService) await new Promise((r) => jobService.close(r));
  jobService = null;
}

// A day of the configuration's tape: besides the seed's, a change from each
// of the people who administer something, each a restore point of its own.
let historyDone = false;
async function seedHistory() {
  if (historyDone) return;
  historyDone = true;
  const as = async (who, call) => {
    const ctx = await request.newContext({ baseURL: ADMIN, storageState: `${tmp}/console-${who}.json` });
    try {
      const r = await call(ctx);
      if (r.status() >= 300) log(`! history ${who}: ${r.status()} ${(await r.text()).slice(0, 160)}`);
    } finally {
      await ctx.dispose();
    }
  };
  await as('dmitri', async (api) => {
    const orders = await (await api.get('/api/routes/orders-api')).json();
    return api.put('/api/routes/orders-api', { data: { ...orders, timeouts: { ...orders.timeouts, response: 'PT30S' } } });
  });
  await as('carla', (api) => api.post('/api/roles', { data: { name: 'SUPPORT', description: 'Answers customers', tags: ['support'] } }));
  if (TENANT) {
    await as('alice', (api) => api.post(`/api/tenants/${TENANT}/groups`, {
      data: { name: 'Auditors', description: 'Reads the books at closing', roles: ['BILLING'] } }));
  }
}

// The catch-all disabled: a disabled route is not loaded, so the paths it
// took are served by nobody.
async function dropCatchAll(page) {
  const route = await (await page.request.get(`${ADMIN}/api/routes/catch-all`)).json();
  if (route.enabled) await page.request.put(`${ADMIN}/api/routes/catch-all`, { data: { ...route, enabled: false } });
}

async function shoot(storageState) {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({
    viewport: VIEW, colorScheme: 'dark', deviceScaleFactor: 1, storageState,
  });
  const page = await ctx.newPage();
  log('console open');

  mkdirSync(`${tmp}/png`, { recursive: true });
  for (const s of SHOTS) {
    if (ONLY.length && !ONLY.includes(s.file)) continue;
    if (s.prepare) {
      try {
        await s.prepare(page);
      } catch (e) {
        log('! could not lay down what', s.file, 'shows:', e.message.split('\n')[0]);
      }
    }
    const path = s.on && !s.path ? true : typeof s.path === 'function' ? s.path() : s.path;
    if (!path) {
      log('! skipped', s.file, '- the seed did not create what it shows');
      continue;
    }
    // A shot `as` a reader is a page of the applications' side, on the data
    // plane, in that reader's session; the others are the console's.
    let shotPage = page;
    try {
      shotPage = s.on ? await s.on(browser)
        : s.as ? await readerPage(browser, s.as) : s.console ? await consolePage(browser, s.console) : page;
    } catch (e) {
      log('! skipped', s.file, '- its browser could not be opened:', e.message.split('\n')[0]);
      continue;
    }
    if (s.on) {
      if (path !== true) await shotPage.goto(DATA + path);
    } else if (s.as) {
      await shotPage.goto(DATA + path);
    } else if (s.console) {
      await shotPage.goto(ADMIN + path);
    } else {
      await page.goto(ADMIN + '#' + path).catch(() => {});
      await page.goto(ADMIN + path);
    }
    // The console animates drawers in; a frame taken mid-slide is a blurred
    // panel nobody can read.
    await shotPage.waitForTimeout(s.settle ?? 1200);
    if (s.act) {
      try {
        await s.act(shotPage);
      } catch (e) {
        log('! could not open what', s.file, 'shows:', process.env.CAPTURE_DEBUG ? e.message : e.message.split('\n')[0]);
      }
    }
    // Nothing of the machine the capture ran on: its name (the logs screen
    // says which node answered) and the path of the disposable data
    // directory (the database screen prints it) are a stranger's details in
    // a public image. Replaced in the page, in the text people would read.
    // So is the internal plane's port, moved here out of the way of a dev
    // gateway: the pages say 7070, the address a service really calls.
    await shotPage.evaluate(([host, data]) => {
      const clean = (v) => v.split(data).join('/data').split(host).join('gateway-1').split(':17074').join(':7070');
      // Shadow roots too: a code snippet draws its text inside one.
      const roots = [document.body];
      while (roots.length) {
        const root = roots.pop();
        const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
        for (let n = walk.nextNode(); n; n = walk.nextNode()) {
          if (n.nodeType === Node.TEXT_NODE) {
            if (n.nodeValue !== clean(n.nodeValue)) n.nodeValue = clean(n.nodeValue);
          } else {
            if (n.shadowRoot) roots.push(n.shadowRoot);
            if ((n.tagName === 'TEXTAREA' || n.tagName === 'INPUT') && n.value) n.value = clean(n.value);
          }
        }
      }
    }, [hostname(), DATA_DIR]).catch(() => {});
    // And nothing is left FOCUSED: a stray focus ring in a published image
    // reads as a state the reader is meant to notice, and it is not one.
    await shotPage.evaluate(() => document.activeElement?.blur?.());
    if (s.blur) {
      await shotPage.addStyleTag({ content: `${s.blur.join(', ')} { filter: blur(6px); }` });
    }
    await shotPage.waitForTimeout(150);
    const png = `${tmp}/png/${s.file}.png`;
    // `element` frames one part of the page: a drawer on its own, without
    // the screen it opened over - down to the end of `until` when it is
    // given, not over the empty height below.
    const frame = s.element ? await shotPage.locator(s.element).first().boundingBox() : null;
    if (frame) {
      const end = s.until ? await shotPage.locator(s.until).last().boundingBox() : null;
      const height = end ? Math.min(frame.height, end.y + end.height + 24 - frame.y) : frame.height;
      await shotPage.screenshot({ path: png, clip: { x: frame.x, y: frame.y, width: frame.width, height } });
    } else {
      await shotPage.screenshot({ path: png });
    }
    if (s.cleanup) await s.cleanup(shotPage);
    const conv = spawnSync('cwebp', ['-quiet', '-q', '82', png, '-o', `${out}/${s.file}.webp`]);
    if (conv.status !== 0) throw new Error(`cwebp failed for ${s.file}`);
    log('captured', s.file);
  }
  await browser.close();
}

// ─── run ────────────────────────────────────────────────────────────────────

// A run that dies half way used to leave its gateway holding the ports, and
// the next run's wait-for-health was answered by that ZOMBIE - so a rebuilt
// binary never ran and the capture showed a console from an hour ago. Cost an
// evening once; never again.
function killStale(port) {
  const out = spawnSync('lsof', ['-nP', '-tiTCP:' + port, '-sTCP:LISTEN'], { encoding: 'utf8' });
  for (const pid of (out.stdout || '').split('\n').filter(Boolean)) {
    // Only ours: the dev gateway air runs must never be touched.
    const cmd = spawnSync('ps', ['-o', 'command=', '-p', pid], { encoding: 'utf8' }).stdout || '';
    if (!cmd.includes('/e2e/.capture/meerkat')) continue;
    log('a previous run still held :' + port + ', stopping pid ' + pid);
    try {
      process.kill(Number(pid));
    } catch {
      /* already gone */
    }
  }
}

// A promise nobody waited for any more (a shot that gave up half way) must
// not take the process down past its `finally`: that is how a gateway is
// left running with nobody to stop it.
process.on('unhandledRejection', (e) => log('! unhandled:', String(e?.message ?? e).split('\n')[0]));

killStale(18084);
killStale(19094);
const gw = startGateway();
try {
  await waitFor(ADMIN + '/healthz');
  const state = await seed();
  await shoot(state);
  log('done ->', out);
} finally {
  gw.kill();
}
