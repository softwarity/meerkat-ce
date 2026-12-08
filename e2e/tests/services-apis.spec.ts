import { expect, request, test, type APIRequestContext } from '@playwright/test';
import { DATA_URL, INTERNAL_URL } from '../playwright.config';
import { ENTERPRISE, authDataFile } from '../lib/fixtures';
import { mailsTo, relayToSink, rootApi } from '../lib/flows';

// The gateway's own APIs for the services behind it (scheduled calls, users
// and tenants, and in the Enterprise edition notifications and mail), as a
// developer meets them: listed in the developer docs beside the routes, and
// tried from that page.
//
// A browser does not reach the internal plane. The page hands a Try it out to
// it under the developer's name, for the operations it documents and nothing
// else, and the APIs themselves stay off the data plane.
test.describe.configure({ mode: 'serial' });

const DOCS = DATA_URL + '/meerkat/apidocs/';
const TRY = { 'X-Meerkat-Try': '1' };

const as = (profile: string): Promise<APIRequestContext> =>
  request.newContext({ baseURL: DOCS, storageState: authDataFile(profile) });

test('dev-docs-internal-listed: the developer docs list the gateway APIs beside the routes', async () => {
  const dev = await as('root');
  const catalog = (await (await dev.get('catalog.json')).json()) as { internal: { id: string }[]; apps: unknown[] };
  const ids = catalog.internal.map((a) => a.id);
  expect(ids).toEqual(expect.arrayContaining(['scheduler', 'identity']));
  expect(ids.includes('mail'), 'mail is offered by the Enterprise image only').toBe(ENTERPRISE);
  expect(ids.includes('notifications')).toBe(ENTERPRISE);
  expect(Array.isArray(catalog.apps)).toBeTruthy();

  // One API is its own document: its operations, the page as first address,
  // and no credential to fill in.
  const res = await dev.get('internal/scheduler');
  expect(res.status()).toBe(200);
  const spec = await res.text();
  const doc = JSON.parse(spec) as { paths: Record<string, unknown>; servers: { url: string }[] };
  expect(Object.keys(doc.paths)).toContain('/api/schedules');
  expect(Object.keys(doc.paths)).not.toContain('/api/users');
  expect(doc.servers[0].url).toBe('/meerkat/apidocs/internal/scheduler/call');
  expect(spec).not.toContain('"security');
  expect((await dev.get('internal/nothing')).status()).toBe(404);
  await dev.dispose();
});

test('dev-docs-internal-try: a developer tries an API from the page, and only what the page documents', async () => {
  const dev = await as('root');
  // The page's header is asked: a session cookie alone runs nothing.
  expect((await dev.get('internal/scheduler/call/api/schedules')).status()).toBe(403);
  const list = await dev.get('internal/scheduler/call/api/schedules', { headers: TRY });
  expect(list.status(), await list.text()).toBe(200);
  expect(Array.isArray(await list.json())).toBeTruthy();
  // The plane's other endpoints are not reached through the page.
  expect((await dev.get('internal/scheduler/call/.well-known/jwks.json', { headers: TRY })).status()).toBe(404);
  expect((await dev.get('internal/scheduler/call/api/users', { headers: TRY })).status()).toBe(404);
  await dev.dispose();

  // Without the developer capability, nothing: neither the document nor a call.
  const user = await as('user');
  expect((await user.get('internal/scheduler')).status()).toBe(403);
  expect((await user.get('internal/scheduler/call/api/schedules', { headers: TRY })).status()).toBe(403);
  await user.dispose();

});

test('dev-docs-internal-identity: users and tenants answer once switched on, under the developer\'s name', async () => {
  const root = await rootApi();
  const dev = await as('root');
  const setting = '/api/settings/identity-api';
  const before = await (await root.get(setting)).json();
  const put = (enabled: boolean) =>
    root.put(setting, { data: { enabled, access: { mode: 'token', callers: [] } } });
  try {
    expect((await put(false)).ok()).toBeTruthy();
    const off = await dev.get('internal/identity/call/api/users', { headers: TRY });
    expect(off.status()).toBe(403);
    expect(await off.text()).toContain('switched off');

    expect((await put(true)).ok()).toBeTruthy();
    // Token mode, and no token: the developer is the caller.
    const users = await dev.get('internal/identity/call/api/users', { headers: TRY });
    expect(users.status(), await users.text()).toBe(200);
    const names = ((await users.json()) as { username: string }[]).map((u) => u.username);
    expect(names.length).toBeGreaterThan(0);
    const tenants = await dev.get('internal/identity/call/api/tenants', { headers: TRY });
    expect(tenants.status(), await tenants.text()).toBe(200);
    // A service on the port is still asked for its token.
    const service = await request.newContext({ baseURL: INTERNAL_URL });
    expect((await service.get('/api/users')).status()).toBe(401);
    await service.dispose();
  } finally {
    await root.put(setting, { data: { enabled: before.enabled, access: { mode: before.access.mode, callers: before.access.callers ?? [] } } });
    await dev.dispose();
    await root.dispose();
  }
});

test('dev-docs-internal-mail: a mail leaves with its files as multipart, and JSON carries none', async () => {
  test.skip(!ENTERPRISE, 'application mail is part of the Enterprise edition');
  const root = await rootApi();
  const dev = await as('root');
  const setting = '/api/settings/mail-relay/application';
  const before = await (await root.get(setting)).json();
  const rcpt = `files-${Date.now().toString(36)}@e2e.test`;
  const message = { to: [rcpt], subject: 'Your invoice', text: 'The invoice is attached.' };
  const mail = 'internal/mail/call/api/mail';
  try {
    await relayToSink(root);
    const on = await root.put(setting, {
      data: { enabled: true, access: { mode: 'token', callers: [] }, maxBytes: 0, accountsOnly: false },
    });
    expect(on.ok(), await on.text()).toBeTruthy();

    // A message alone is JSON.
    const alone = await dev.post(mail, { headers: TRY, data: message });
    expect(alone.status(), await alone.text()).toBe(200);
    expect(((await alone.json()) as { attachments: number }).attachments).toBe(0);

    // A message and its files is multipart: the message as JSON, a part per file.
    const withFile = await dev.post(mail, {
      headers: TRY,
      multipart: {
        message: { name: 'message.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(message)) },
        attachments: { name: 'invoice.txt', mimeType: 'text/plain', buffer: Buffer.from('invoice 2026-11') },
      },
    });
    expect(withFile.status(), await withFile.text()).toBe(200);
    expect(((await withFile.json()) as { attachments: number }).attachments).toBe(1);
    await expect.poll(() => mailsTo(rcpt).length, { timeout: 15_000 }).toBe(2);
    expect(mailsTo(rcpt)[1]).toContain('invoice.txt');

    // A file is not a field of the JSON, and the refusal says how one is sent.
    const inJson = await dev.post(mail, {
      headers: TRY,
      data: { ...message, attachments: [{ name: 'a.txt', content: 'eA==' }] },
    });
    expect(inJson.status()).toBe(400);
    expect(await inJson.text()).toContain('multipart/form-data');
    // Any other content type is refused, with the two that are read.
    const form = await dev.post(mail, { headers: TRY, form: { to: rcpt } });
    expect(form.status()).toBe(415);
    expect(mailsTo(rcpt).length).toBe(2);
  } finally {
    await root.put(setting, {
      data: {
        enabled: before.enabled,
        access: { mode: before.access.mode, callers: before.access.callers ?? [] },
        maxBytes: before.maxBytes,
        accountsOnly: before.accountsOnly,
      },
    });
    await dev.dispose();
    await root.dispose();
  }
});
