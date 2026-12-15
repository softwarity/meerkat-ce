import { expect, test, type Page } from '@playwright/test';
import { ADMIN_URL, HTTPBIN_URL } from '../playwright.config';
import { ENTERPRISE, seeded } from '../lib/fixtures';
import { expectNoErrors } from '../lib/console';
import { consolePage, expectOK, field, nextWrite, rootAPI, rowAction, uniq } from '../lib/actions';

// The fields an installation defines, on its accounts and on its tenants:
// defined and retired on the Model screen, filled on the accounts and the
// tenants, forwarded by the routes, carried by a configuration.
//
// In a project of its own, after the rest (playwright.config.ts): a field
// added to the model is ticked on EVERY route that forwards the identity and a
// field retired leaves them all, so each write here rewrites the routes of the
// specs running beside it - one of them read its route, the field left, and
// its save named a field the gateway no longer knew.

test.describe.configure({ mode: 'serial' });

type API = Awaited<ReturnType<typeof rootAPI>>;

async function pauseAndStart(page: Page, id: string, what: string): Promise<void> {
  await page.goto(ADMIN_URL + '/infra/routes');
  const row = page.locator('mat-row', { hasText: id });
  await expect(row).toBeVisible();
  const write = new RegExp(`/api/routes/${id}$`);
  let saved = nextWrite(page, 'PUT', write);
  await rowAction(page, row, 'Disable route');
  expect((await (await expectOK(saved, `pausing ${what}`)).json()).enabled).toBe(false);
  saved = nextWrite(page, 'PUT', write);
  await rowAction(page, row, 'Enable route');
  expect((await (await expectOK(saved, `starting ${what} again`)).json()).enabled).toBe(true);
}

// The fields of the model, read and written whole: a test adds its own and
// takes it back, leaving the others as they were.
type FieldDef = { name: string; kind: string; label?: string };
async function defineField(root: API, list: 'user-fields' | 'tenant-fields', def: FieldDef): Promise<void> {
  const now = ((await (await root.get(`/api/model/${list}`)).json()) as { fields: FieldDef[] | null }).fields ?? [];
  const res = await root.put(`/api/model/${list}`, { data: { fields: [...now.filter((f) => f.name !== def.name), def] } });
  expect(res.ok(), await res.text()).toBeTruthy();
}
async function retireField(root: API, list: 'user-fields' | 'tenant-fields', name: string): Promise<void> {
  const now = ((await (await root.get(`/api/model/${list}`)).json()) as { fields: FieldDef[] | null }).fields ?? [];
  const res = await root.put(`/api/model/${list}`, { data: { fields: now.filter((f) => f.name !== name) } });
  expect(res.ok(), await res.text()).toBeTruthy();
}

test('model-fields: a field retired on the Model screen leaves the routes that forwarded it', async ({ browser }) => {
  const root = await rootAPI();
  const name = `e2eField${uniq()}`;
  const id = `e2e-stale-${uniq()}`;
  const { context, page, errors } = await consolePage(browser);

  await page.goto(ADMIN_URL + '/infra/model');
  const accountFields = page.locator('app-field-defs').first();
  await accountFields.getByRole('button', { name: 'Add a field' }).click();
  await accountFields.locator('app-field-def').last().locator('input[placeholder="employeeNumber"]').fill(name);
  let modelSaved = nextWrite(page, 'PUT', /\/api\/model\/user-fields$/);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expectOK(modelSaved, 'defining the field');

  const made = await root.put(`/api/routes/${id}`, {
    data: {
      id, name: id, order: 10, enabled: true, upstream: HTTPBIN_URL,
      predicates: [{ type: 'path', args: { patterns: [`/${id}/**`] } }],
      filters: [],
      identity: { mechanism: 'headers', attributes: [{ field: 'username' }, { field: name }] },
    },
  });
  expect(made.ok(), await made.text()).toBeTruthy();

  await page.reload();
  const def = page.locator('app-field-defs').first().locator('app-field-def', { hasText: name });
  await expect(def).toBeVisible();
  await def.getByRole('button', { name: 'Remove', exact: true }).click();
  modelSaved = nextWrite(page, 'PUT', /\/api\/model\/user-fields$/);
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  const answer = (await (await expectOK(modelSaved, 'retiring the field')).json()) as { routes: string[] };
  expect(answer.routes, 'the routes brought along').toContain(id);
  const route = await (await root.get(`/api/routes/${id}`)).json();
  expect(JSON.stringify(route.identity)).not.toContain(name);

  await pauseAndStart(page, id, 'the route that forwarded it');
  expectNoErrors(errors, 'retiring a field');
  await context.close();
  await root.delete(`/api/routes/${id}`);
  await root.dispose();
});

test('model-fields: an account holding a value for a retired field is still edited from its drawer', async ({ browser }) => {
  const root = await rootAPI();
  const name = `e2eField${uniq()}`;
  const username = `e2e-stale-${uniq()}`;
  await defineField(root, 'user-fields', { name, kind: 'text', label: `Label ${name}` });
  const created = await root.post('/api/users', { data: { username, enabled: true } });
  expect(created.status(), await created.text()).toBe(201);
  const userId = ((await created.json()) as { user: { id: string } }).user.id;
  const account = new RegExp(`/api/users/${userId}$`);

  const { context, page, errors } = await consolePage(browser);
  await page.goto(`${ADMIN_URL}/application/users/${userId}`);
  const drawer = page.locator('app-user-editor');
  await field(drawer, `Label ${name}`).fill('A-42');
  let saved = nextWrite(page, 'PUT', account);
  await drawer.getByRole('button', { name: 'Save', exact: true }).click();
  expect((await (await expectOK(saved, 'filling the field')).json()).fields?.[name]).toBe('A-42');

  await retireField(root, 'user-fields', name);
  await page.reload();
  await expect(drawer.locator('mat-form-field', { hasText: `Label ${name}` })).toHaveCount(0);
  await field(drawer, 'Full name').fill('Stale Value');
  saved = nextWrite(page, 'PUT', account);
  await drawer.getByRole('button', { name: 'Save', exact: true }).click();
  expect((await (await expectOK(saved, 'renaming an account that holds a retired field')).json()).fullname).toBe('Stale Value');

  expectNoErrors(errors, 'an account outliving a field');
  await context.close();
  await root.delete(`/api/users/${userId}`);
  await root.dispose();
});

test('model-fields: a tenant holding a value for a retired field is still saved from its General screen', async ({ browser }) => {
  test.skip(!ENTERPRISE, 'tenant fields are an Enterprise capability');
  const root = await rootAPI();
  const name = `e2eTenantField${uniq()}`;
  const tenantId = seeded().tenantId;
  const tenant = new RegExp(`/api/tenants/${tenantId}$`);
  await defineField(root, 'tenant-fields', { name, kind: 'text', label: `Label ${name}` });

  const { context, page, errors } = await consolePage(browser);
  await page.goto(`${ADMIN_URL}/tenants/${tenantId}/general`);
  const screen = page.locator('app-tenant-general');
  await field(screen, `Label ${name}`).fill('north');
  let saved = nextWrite(page, 'PUT', tenant);
  await screen.getByRole('button', { name: 'Save', exact: true }).click();
  await expectOK(saved, 'filling the tenant field');

  await retireField(root, 'tenant-fields', name);
  await page.reload();
  const description = field(screen, 'Description');
  const before = await description.inputValue();
  await description.fill(`${before} (edited ${name})`);
  saved = nextWrite(page, 'PUT', tenant);
  await screen.getByRole('button', { name: 'Save', exact: true }).click();
  await expectOK(saved, 'describing a tenant that holds a retired field');
  // And back, for the specs that read the seeded tenant.
  await description.fill(before);
  saved = nextWrite(page, 'PUT', tenant);
  await screen.getByRole('button', { name: 'Save', exact: true }).click();
  await expectOK(saved, 'putting the description back');

  expectNoErrors(errors, 'a tenant outliving a field');
  await context.close();
  await root.dispose();
});

// And this is how the routes of an installation came to name fields it no
// longer defined: every configuration that leaves the console for a git
// location is a COMPOSITION of what runs and the location's files, and the
// composition dropped the settings that are a list - the field definitions -
// without a word. The unit tests hold the shapes; this holds the real thing:
// what THIS gateway runs, seeded and written to by every spec before this
// one, composed with nothing picked, is what it runs.
test('model-fields: what runs, composed with nothing picked, loses nothing - the field model included', async () => {
  const root = await rootAPI();
  const lists: Array<'user-fields' | 'tenant-fields'> = ENTERPRISE ? ['user-fields', 'tenant-fields'] : ['user-fields'];
  const mine: Record<string, string> = {};
  for (const list of lists) {
    mine[list] = `e2eCompose${uniq()}`;
    await defineField(root, list, { name: mine[list], kind: 'text' });
  }

  const body = { left: { source: 'running' }, right: { source: 'running' } };
  const preview = await root.post('/api/configurations/compose', { data: body });
  expect(preview.ok(), await preview.text()).toBeTruthy();
  const { left, result } = (await preview.json()) as { left: Record<string, unknown>; result: Record<string, unknown> };
  // Section by section, so a failure names what went missing.
  for (const section of Object.keys(left)) {
    if (section === 'settings') continue;
    expect(result[section], `the ${section} of the composition`).toEqual(left[section]);
  }
  const before = left['settings'] as Record<string, unknown>;
  const after = (result['settings'] ?? {}) as Record<string, unknown>;
  for (const key of Object.keys(before)) {
    expect(after[key], `the setting ${key} of the composition`).toEqual(before[key]);
  }
  expect(Object.keys(result).sort(), 'the sections of the composition').toEqual(Object.keys(left).sort());

  // And the file a push writes carries the definitions by name.
  const file = await root.post('/api/configurations/compose/export', { data: body });
  expect(file.ok(), await file.text()).toBeTruthy();
  const yaml = await file.text();
  for (const list of lists) expect(yaml, `the exported file, for ${list}`).toContain(mine[list]);

  for (const list of lists) await retireField(root, list, mine[list]);
  await root.dispose();
});
