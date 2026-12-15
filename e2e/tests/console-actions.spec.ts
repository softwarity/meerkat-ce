import { expect, request, test, type APIRequestContext, type Page, type Response } from '@playwright/test';
import { ADMIN_URL, HTTPBIN_URL } from '../playwright.config';
import { authFile, ENTERPRISE, seeded } from '../lib/fixtures';
import { expectNoErrors, watchErrors } from '../lib/console';

// The clicks of a table that write: a switch, a badge, a checkbox. Each reads
// an object from a list, changes one thing and sends the object back, and that
// is where three regressions came from in a row - a field the list had gained
// and the save refused, a route nothing could pause any more. None of them was
// visible to a test that calls the API itself: what breaks is what the CONSOLE
// builds. So every action here is a click in the browser, and the proof is the
// answer to the request the click sent.

const uniq = () => Math.random().toString(36).slice(2, 8);

// The write the next click sends: its answer, awaited after the click.
function nextWrite(page: Page, method: string, path: RegExp): Promise<Response> {
  return page.waitForResponse((r) => r.request().method() === method && path.test(new URL(r.url()).pathname));
}

async function expectOK(answer: Promise<Response>, what: string): Promise<Response> {
  const res = await answer;
  expect(res.status(), `${what}: ${await res.text()}`).toBeLessThan(300);
  return res;
}

// A row's actions are a toolbar floating over the hovered row, outside it, and
// a live redraw closes it under the cursor: hover and click go together.
async function rowAction(page: Page, row: ReturnType<Page['locator']>, name: string): Promise<void> {
  await expect(async () => {
    await row.hover();
    await page.getByRole('button', { name, exact: true }).click({ timeout: 2000 });
  }).toPass({ timeout: 20_000 });
}

// The class Material gives the cells of a column named by an id.
const column = (id: string) => `.mat-column-${id.replace(/[^a-z0-9_-]/gi, '-')}`;

async function rootAPI(): Promise<APIRequestContext> {
  return request.newContext({ baseURL: ADMIN_URL, storageState: authFile('root') });
}

async function consolePage(browser: Parameters<Parameters<typeof test>[2]>[0]['browser']) {
  const context = await browser.newContext({ storageState: authFile('root') });
  const page = await context.newPage();
  return { context, page, errors: watchErrors(page) };
}

test('console-actions: a route is paused and started again from the routes table', async ({ browser }) => {
  const root = await rootAPI();
  const id = `e2e-pause-${uniq()}`;
  const made = await root.put(`/api/routes/${id}`, {
    data: {
      id, name: id, order: 10, enabled: true, upstream: HTTPBIN_URL,
      predicates: [{ type: 'path', args: { patterns: [`/${id}/**`] } }],
      filters: [],
      // What a real route carries: the switch sends all of it back.
      identity: { mechanism: 'headers', attributes: [{ field: 'username' }, { field: 'roles' }] },
    },
  });
  expect(made.ok(), await made.text()).toBeTruthy();

  const { context, page, errors } = await consolePage(browser);
  await page.goto(ADMIN_URL + '/infra/routes');
  const row = page.locator('mat-row', { hasText: id });
  await expect(row).toBeVisible();

  let saved = nextWrite(page, 'PUT', new RegExp(`/api/routes/${id}$`));
  await rowAction(page, row, 'Disable route');
  expect((await (await expectOK(saved, 'pausing the route')).json()).enabled).toBe(false);

  saved = nextWrite(page, 'PUT', new RegExp(`/api/routes/${id}$`));
  await rowAction(page, row, 'Enable route');
  expect((await (await expectOK(saved, 'starting the route again')).json()).enabled).toBe(true);

  expectNoErrors(errors, 'the routes table');
  await context.close();
  await root.delete(`/api/routes/${id}`);
  await root.dispose();
});

test('console-actions: the members table ticks a group, flips the admin badge, moves a column and removes a member', async ({ browser }) => {
  const root = await rootAPI();
  const tenantId = seeded().tenantId;
  const username = `e2e-member-${uniq()}`;
  const created = await root.post('/api/users', { data: { username, enabled: true } });
  expect(created.status(), await created.text()).toBe(201);
  const userId = ((await created.json()) as { user: { id: string } }).user.id;
  const group = await root.post(`/api/tenants/${tenantId}/groups`, { data: { name: `e2e-grp-${uniq()}`, roles: [] } });
  expect(group.ok(), await group.text()).toBeTruthy();
  const groupId = ((await group.json()) as { id: string }).id;
  const groupsOf = async (): Promise<Record<string, string[]>> =>
    (await (await root.get(`/api/tenants/${tenantId}/member-groups`)).json()) as Record<string, string[]>;

  const { context, page, errors } = await consolePage(browser);
  await page.goto(ADMIN_URL + (ENTERPRISE ? `/tenants/${tenantId}/members` : '/application/members'));
  const row = page.locator('mat-row', { hasText: username });
  await expect(row).toBeVisible();
  const member = new RegExp(`/api/tenants/${tenantId}/members/${userId}$`);

  // Ticking a group on somebody who is not a member makes them one first.
  let joined = nextWrite(page, 'PUT', member);
  let grouped = nextWrite(page, 'PUT', new RegExp(`/members/${userId}/groups$`));
  await row.locator(`${column(groupId)} mat-checkbox input`).check();
  await expectOK(joined, 'joining the tenant by ticking a group');
  await expectOK(grouped, 'ticking a group');
  expect((await groupsOf())[userId]).toEqual([groupId]);

  // The admin badge sends the membership back, and only the membership.
  const admin = row.getByRole('button', { name: 'admin', exact: true });
  let typed = nextWrite(page, 'PUT', member);
  await admin.click();
  expect((await (await expectOK(typed, 'making the member an administrator')).json()).type).toBe('ADMIN');
  await expect(admin).toHaveClass(/\bon\b/);
  typed = nextWrite(page, 'PUT', member);
  await admin.click();
  expect((await (await expectOK(typed, 'taking the administration back')).json()).type).toBe('USER');

  // The whole column, in ONE write whatever the number of members.
  const writes: string[] = [];
  page.on('request', (r) => {
    if (r.method() !== 'GET' && r.url().includes(`/api/tenants/${tenantId}/`)) writes.push(`${r.method()} ${new URL(r.url()).pathname}`);
  });
  const all = page.locator(`mat-header-cell${column(groupId + '-all')} mat-checkbox input`);
  const columnWrite = new RegExp(`/api/tenants/${tenantId}/groups/${groupId}/members$`);
  let moved = nextWrite(page, 'PUT', columnWrite);
  await all.check();
  await expectOK(moved, 'adding every member to the group');
  moved = nextWrite(page, 'PUT', columnWrite);
  await all.uncheck();
  await expectOK(moved, 'removing every member from the group');
  expect(writes, 'a column is one write each way').toHaveLength(2);
  expect((await groupsOf())[userId] ?? []).toEqual([]);

  // Removed from the tenant holding a group: the group goes with the
  // membership, and joining again starts from nothing.
  grouped = nextWrite(page, 'PUT', new RegExp(`/members/${userId}/groups$`));
  await row.locator(`${column(groupId)} mat-checkbox input`).check();
  await expectOK(grouped, 'ticking the group again');
  const left = nextWrite(page, 'DELETE', member);
  await row.getByRole('button', { name: 'member', exact: true }).click();
  await expectOK(left, 'removing the member');
  await expect(row.locator(`${column(groupId)} mat-checkbox input`)).not.toBeChecked();
  expect((await groupsOf())[userId] ?? []).toEqual([]);

  expectNoErrors(errors, 'the members table');
  await context.close();
  await root.delete(`/api/tenants/${tenantId}/groups/${groupId}`);
  await root.delete(`/api/users/${userId}`);
  await root.dispose();
});

test('console-actions: the users table flips a capability and disables then enables an account', async ({ browser }) => {
  const root = await rootAPI();
  const username = `e2e-user-${uniq()}`;
  const created = await root.post('/api/users', { data: { username, enabled: true } });
  expect(created.status(), await created.text()).toBe(201);
  const userId = ((await created.json()) as { user: { id: string } }).user.id;

  const { context, page, errors } = await consolePage(browser);
  await page.goto(ADMIN_URL + '/application/users');
  const row = page.locator('mat-row', { hasText: username });
  await expect(row).toBeVisible();
  const account = new RegExp(`/api/users/${userId}$`);

  const badge = row.getByRole('button', { name: 'app admin', exact: true });
  let saved = nextWrite(page, 'PUT', account);
  await badge.click();
  expect((await (await expectOK(saved, 'granting a capability')).json()).appAdmin).toBe(true);
  saved = nextWrite(page, 'PUT', account);
  await badge.click();
  expect((await (await expectOK(saved, 'taking the capability back')).json()).appAdmin).toBe(false);

  // Disabling locks somebody out, so it asks first.
  saved = nextWrite(page, 'PUT', account);
  await rowAction(page, row, 'Disable user');
  await page.locator('mat-dialog-container').getByRole('button', { name: 'Disable', exact: true }).click();
  expect((await (await expectOK(saved, 'disabling the account')).json()).enabled).toBe(false);
  saved = nextWrite(page, 'PUT', account);
  await rowAction(page, row, 'Enable user');
  expect((await (await expectOK(saved, 'enabling the account')).json()).enabled).toBe(true);

  expectNoErrors(errors, 'the users table');
  await context.close();
  await root.delete(`/api/users/${userId}`);
  await root.dispose();
});

test('console-actions: the groups table grants a role to a group and takes it back', async ({ browser }) => {
  const root = await rootAPI();
  const tenantId = seeded().tenantId;
  const role = `E2E_ROLE_${uniq().toUpperCase()}`;
  const made = await root.post('/api/roles', { data: { name: role, description: `e2e ${role}` } });
  expect(made.ok(), await made.text()).toBeTruthy();
  const group = await root.post(`/api/tenants/${tenantId}/groups`, { data: { name: `e2e-grp-${uniq()}`, roles: [] } });
  expect(group.ok(), await group.text()).toBeTruthy();
  const groupId = ((await group.json()) as { id: string }).id;

  const { context, page, errors } = await consolePage(browser);
  await page.goto(ADMIN_URL + (ENTERPRISE ? `/tenants/${tenantId}/groups` : '/application/groups'));
  const row = page.locator('mat-row', { hasText: role });
  await expect(row).toBeVisible();
  const box = row.locator(`${column(groupId)} mat-checkbox input`);
  const write = new RegExp(`/api/tenants/${tenantId}/groups/${groupId}$`);

  let saved = nextWrite(page, 'PUT', write);
  await box.check();
  expect((await (await expectOK(saved, 'granting the role')).json()).roles).toEqual([role]);
  saved = nextWrite(page, 'PUT', write);
  await box.uncheck();
  expect((await (await expectOK(saved, 'taking the role back')).json()).roles ?? []).toEqual([]);

  expectNoErrors(errors, 'the groups table');
  await context.close();
  await root.delete(`/api/tenants/${tenantId}/groups/${groupId}`);
  await root.delete(`/api/roles/${role}`);
  await root.dispose();
});
