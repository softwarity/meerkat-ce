import { expect, test } from '@playwright/test';
import { ADMIN_URL, HTTPBIN_URL } from '../playwright.config';
import { authFile, ENTERPRISE, seeded } from '../lib/fixtures';
import { expectNoErrors } from '../lib/console';
import { column, confirm, consolePage, expectOK, field, nextWrite, rootAPI, rowAction, uniq } from '../lib/actions';

// The clicks of a table that write: a switch, a badge, a checkbox. Each reads
// an object from a list, changes one thing and sends the object back, and that
// is where three regressions came from in a row - a field the list had gained
// and the save refused, a route nothing could pause any more. None of them was
// visible to a test that calls the API itself: what breaks is what the CONSOLE
// builds. So every action here is a click in the browser, and the proof is the
// answer to the request the click sent.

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

test('console-actions: an account is created from the New user drawer, then edited and deleted from its own', async ({ browser }) => {
  const root = await rootAPI();
  const username = `e2e-new-${uniq()}`;
  const { context, page, errors } = await consolePage(browser);

  await page.goto(ADMIN_URL + '/application/users');
  await page.getByRole('button', { name: 'New user', exact: true }).click();
  const create = page.locator('app-user-create');
  await field(create, 'Username').fill(username);
  await field(create, 'Full name').fill('Created By A Click');
  // Said, not left to the default: with a mail relay configured the drawer
  // proposes an invitation, which wants an address.
  await create.getByRole('radio', { name: 'Show a temporary password' }).click();
  const made = nextWrite(page, 'POST', /\/api\/users$/);
  await create.getByRole('button', { name: 'Create', exact: true }).click();
  const answer = (await (await expectOK(made, 'creating the account')).json()) as { user: { id: string; fullname: string } };
  expect(answer.user.fullname).toBe('Created By A Click');
  const userId = answer.user.id;
  const account = new RegExp(`/api/users/${userId}(/.*)?$`);

  // The drawer of the account: its Security view, then the danger zone.
  await page.goto(`${ADMIN_URL}/application/users/${userId}`);
  const drawer = page.locator('app-user-editor');
  await field(drawer, 'Email').fill(`${username}@example.org`);
  const saved = nextWrite(page, 'PUT', account);
  await drawer.getByRole('button', { name: 'Save', exact: true }).click();
  expect((await (await expectOK(saved, 'giving the account an address')).json()).email).toBe(`${username}@example.org`);

  // Born with a password shown once, it already has to choose its own.
  await drawer.getByRole('button', { name: /^Security/ }).click();
  await expect(drawer.getByRole('button', { name: 'Force a change at next sign-in' })).toBeDisabled();
  await drawer.getByRole('button', { name: 'Back', exact: true }).click();
  const gone = nextWrite(page, 'DELETE', account);
  await drawer.getByRole('button', { name: 'Delete', exact: true }).click();
  await confirm(page, 'Delete');
  await expectOK(gone, 'deleting the account');
  expect(await (await root.get('/api/users')).text(), 'the accounts left').not.toContain(userId);

  expectNoErrors(errors, 'the account drawers');
  await context.close();
  await root.dispose();
});

test('console-actions: a group is created from the groups table, renamed and deleted from its drawer, and its members lose it', async ({ browser }) => {
  const root = await rootAPI();
  const tenantId = seeded().tenantId;
  const name = `e2e-grp-${uniq()}`;
  // A member of its own: a seeded account given one more group would be asked
  // to choose among three by the spec signing it in meanwhile.
  const person = await root.post('/api/users', { data: { username: `e2e-holder-${uniq()}`, enabled: true } });
  expect(person.status(), await person.text()).toBe(201);
  const memberId = ((await person.json()) as { user: { id: string } }).user.id;
  const joined = await root.put(`/api/tenants/${tenantId}/members/${memberId}`, { data: { type: 'USER', enabled: true } });
  expect(joined.ok(), await joined.text()).toBeTruthy();
  // The table is roles by groups: with no role it has nothing to draw.
  const role = `E2E_ROLE_${uniq().toUpperCase()}`;
  const declared = await root.post('/api/roles', { data: { name: role, description: `e2e ${role}` } });
  expect(declared.ok(), await declared.text()).toBeTruthy();
  const { context, page, errors } = await consolePage(browser);

  await page.goto(ADMIN_URL + (ENTERPRISE ? `/tenants/${tenantId}/groups` : '/application/groups'));
  await page.getByRole('button', { name: 'New group', exact: true }).click();
  const dialog = page.locator('mat-dialog-container');
  await field(dialog, 'Group name').fill(name);
  const made = nextWrite(page, 'POST', new RegExp(`/api/tenants/${tenantId}/groups$`));
  await dialog.locator('mat-dialog-actions button').last().click();
  const groupId = ((await (await expectOK(made, 'creating the group')).json()) as { id: string }).id;
  const group = new RegExp(`/api/tenants/${tenantId}/groups/${groupId}$`);

  // Its name, at the head of its column, opens its drawer.
  await page.getByRole('button', { name, exact: true }).click();
  const drawer = page.locator('app-group-editor');
  const save = drawer.getByRole('button', { name: 'Save', exact: true });
  await expect(field(drawer, 'Group name')).toHaveValue(name);
  await field(drawer, 'Group name').fill(`${name}-renamed`);
  await field(drawer, 'Description').fill('typed while somebody else writes');

  // Somebody else writes to the tenant's groups meanwhile - here a member is
  // given this one. The drawer hears of it and reads its group again, and
  // what is being typed stays: it used to go back to the stored text.
  const reread = page.waitForResponse((r) => r.request().method() === 'GET' && new URL(r.url()).pathname === `/api/tenants/${tenantId}/groups`);
  const held = await root.put(`/api/tenants/${tenantId}/groups/${groupId}/members`, { data: { add: [memberId], remove: [] } });
  expect(held.ok(), await held.text()).toBeTruthy();
  await reread;
  await page.waitForTimeout(300); // the answer, drawn
  await expect(field(drawer, 'Group name'), 'the name being typed').toHaveValue(`${name}-renamed`);
  await expect(field(drawer, 'Description'), 'the description being typed').toHaveValue('typed while somebody else writes');
  const saved = nextWrite(page, 'PUT', group);
  await save.click();
  expect((await (await expectOK(saved, 'renaming the group')).json()).name).toBe(`${name}-renamed`);

  const gone = nextWrite(page, 'DELETE', group);
  await drawer.getByRole('button', { name: 'Delete', exact: true }).click();
  await confirm(page, 'Delete');
  await expectOK(gone, 'deleting the group');
  const groups = (await (await root.get(`/api/tenants/${tenantId}/member-groups`)).json()) as Record<string, string[]>;
  expect(groups[memberId] ?? [], 'what the member still holds').not.toContain(groupId);

  expectNoErrors(errors, 'the groups table');
  await context.close();
  await root.delete(`/api/roles/${role}`);
  await root.delete(`/api/users/${memberId}`);
  await root.dispose();
});

test('console-actions: a member field is filled from the member drawer, and what is typed survives somebody else writing', async ({ browser }) => {
  test.skip(!ENTERPRISE, 'the fields a tenant defines for its members are an Enterprise capability');
  const root = await rootAPI();
  // A tenant of its own: the test defines its member fields, and the seeded
  // tenant's General screen is written by other specs meanwhile.
  const made = await root.post('/api/tenants', { data: { name: `e2e-members-${uniq()}`, enabled: true } });
  expect(made.ok(), await made.text()).toBeTruthy();
  const tenant = (await made.json()) as { id: string } & Record<string, unknown>;
  const defined = await root.put(`/api/tenants/${tenant.id}`, { data: { ...tenant, memberFields: [{ name: 'badge', kind: 'text', label: 'Badge number' }] } });
  expect(defined.ok(), await defined.text()).toBeTruthy();
  // Accounts of its own too: a seeded one in a second tenant would be asked
  // to choose where to work by the specs signing it in meanwhile.
  const people: Array<{ id: string; username: string }> = [];
  for (const n of ['a', 'b']) {
    const created = await root.post('/api/users', { data: { username: `e2e-member-${n}-${uniq()}`, enabled: true } });
    expect(created.status(), await created.text()).toBe(201);
    people.push(((await created.json()) as { user: { id: string; username: string } }).user);
  }
  const [alice, other] = people;
  for (const u of people) {
    const joined = await root.put(`/api/tenants/${tenant.id}/members/${u.id}`, { data: { type: 'USER', enabled: true } });
    expect(joined.ok(), await joined.text()).toBeTruthy();
  }

  const { context, page, errors } = await consolePage(browser);
  await page.goto(`${ADMIN_URL}/tenants/${tenant.id}/members`);
  await page.locator('mat-row', { hasText: alice.username }).locator('mat-cell').first().click();
  const drawer = page.locator('app-member-editor');
  await field(drawer, 'Badge number').fill('B-200');

  // Another member becomes an administrator meanwhile: the drawer reads its
  // member again, and the value being typed stays.
  const reread = page.waitForResponse((r) => r.request().method() === 'GET' && new URL(r.url()).pathname.startsWith(`/api/tenants/${tenant.id}/members`));
  const moved = await root.put(`/api/tenants/${tenant.id}/members/${other.id}`, { data: { type: 'ADMIN', enabled: true } });
  expect(moved.ok(), await moved.text()).toBeTruthy();
  await reread;
  await page.waitForTimeout(300); // the answer, drawn
  await expect(field(drawer, 'Badge number'), 'the value being typed').toHaveValue('B-200');

  const saved = page.waitForResponse((r) => r.request().method() !== 'GET' && new URL(r.url()).pathname.includes(`/members/${alice.id}`));
  await drawer.locator('.member-fields').getByRole('button', { name: 'Save', exact: true }).click();
  await expectOK(saved, 'saving the member field');
  const members = await (await root.get(`/api/tenants/${tenant.id}/members`)).text();
  expect(members, 'the stored value').toContain('B-200');

  expectNoErrors(errors, 'the member drawer');
  await context.close();
  await root.delete(`/api/tenants/${tenant.id}`);
  for (const u of people) await root.delete(`/api/users/${u.id}`);
  await root.dispose();
});

test('console-actions: an authority that is switched off is renamed and deleted from its drawer', async ({ browser }) => {
  const root = await rootAPI();
  const id = `e2e-idp-${uniq()}`;
  // Off from start to end: switched on, it would be a button on the sign-in
  // page the other specs are reading.
  const made = await root.put(`/api/auth-providers/${id}`, {
    data: {
      id, kind: 'oidc', name: id, enabled: false, autoCreate: 'no',
      config: { issuer: 'https://idp.example.org', clientId: 'gateway', clientSecret: 'not-a-real-secret' },
    },
  });
  expect(made.ok(), await made.text()).toBeTruthy();
  const authority = new RegExp(`/api/auth-providers/${id}$`);

  const { context, page, errors } = await consolePage(browser);
  await page.goto(`${ADMIN_URL}/infra/auth-providers/${id}`);
  const drawer = page.locator('app-auth-provider-editor');
  await expect(drawer.locator('h2')).toHaveText(id);
  await field(drawer, 'Name').fill(`${id} renamed`);
  // Somebody writes to ANOTHER authority meanwhile: the list behind the
  // drawer is read again, and the name being typed stays.
  const reread = page.waitForResponse((r) => r.request().method() === 'GET' && new URL(r.url()).pathname === '/api/auth-providers');
  const other = await root.put(`/api/auth-providers/${id}-other`, {
    data: { id: `${id}-other`, kind: 'oidc', name: `${id} other`, enabled: false, autoCreate: 'no', config: { issuer: 'https://idp.example.org', clientId: 'gateway', clientSecret: 'not-a-real-secret' } },
  });
  expect(other.ok(), await other.text()).toBeTruthy();
  await reread;
  await page.waitForTimeout(300); // the answer, drawn
  await expect(field(drawer, 'Name'), 'the name being typed').toHaveValue(`${id} renamed`);
  const saved = nextWrite(page, 'PUT', authority);
  await drawer.getByRole('button', { name: 'Save', exact: true }).click();
  const after = await (await expectOK(saved, 'renaming the authority')).json();
  expect(after.name).toBe(`${id} renamed`);
  expect(after.enabled, 'the drawer sends back what it did not change').toBe(false);
  expect(after.config.issuer).toBe('https://idp.example.org');

  await page.goto(`${ADMIN_URL}/infra/auth-providers/${id}`);
  const gone = nextWrite(page, 'DELETE', authority);
  await drawer.getByRole('button', { name: 'Delete', exact: true }).click();
  await confirm(page, 'Delete');
  await expectOK(gone, 'deleting the authority');

  expectNoErrors(errors, 'the authority drawer');
  await context.close();
  await root.delete(`/api/auth-providers/${id}-other`);
  await root.dispose();
});

test('console-actions: the working hours of a tenant save themselves, and leave what is being typed above alone', async ({ browser }) => {
  test.skip(!ENTERPRISE, 'working hours are an Enterprise capability');
  const root = await rootAPI();
  const made = await root.post('/api/tenants', { data: { name: `e2e-hours-${uniq()}`, enabled: true } });
  expect(made.ok(), await made.text()).toBeTruthy();
  const tenant = (await made.json()) as { id: string; name: string } & Record<string, unknown>;
  const opened = await root.put(`/api/tenants/${tenant.id}`, {
    data: { ...tenant, businessAccess: { inherited: false, timezone: 'UTC', days: [{ day: 1, from: '09:00', to: '18:00' }] } },
  });
  expect(opened.ok(), await opened.text()).toBeTruthy();
  const path = new RegExp(`/api/tenants/${tenant.id}$`);

  const { context, page, errors } = await consolePage(browser);
  await page.goto(`${ADMIN_URL}/tenants/${tenant.id}/general`);
  const screen = page.locator('app-tenant-general');
  const description = field(screen, 'Description');
  await description.fill('typed, not saved');

  // Monday's range moved one step from the keyboard, a quarter of an hour:
  // saved when the key is let go of - there is no button for it.
  const start = screen.locator('range-slider [role="slider"]').first();
  await start.scrollIntoViewIfNeeded();
  await start.focus();
  const saved = nextWrite(page, 'PUT', path);
  await page.keyboard.press('ArrowRight');
  const after = await (await expectOK(saved, 'the hours saving themselves')).json();
  expect(after.businessAccess.days, 'the hours stored').toEqual([{ day: 1, from: '09:15', to: '18:15' }]);
  expect(after.description ?? '', 'the description, which nobody saved').toBe('');
  // And what is being typed in the form is still there, still to be saved.
  await expect(description).toHaveValue('typed, not saved');
  await expect(screen.getByRole('button', { name: 'Save', exact: true })).toBeEnabled();

  expectNoErrors(errors, 'the hours of a tenant');
  await context.close();
  await root.delete(`/api/tenants/${tenant.id}`);
  await root.dispose();
});

test('console-actions: another address is added to an account with the + beside Email, and removed', async ({ browser }) => {
  const root = await rootAPI();
  const username = `e2e-mail-${uniq()}`;
  const created = await root.post('/api/users', { data: { username, email: `${username}@work.example`, enabled: true } });
  expect(created.status(), await created.text()).toBe(201);
  const userId = ((await created.json()) as { user: { id: string } }).user.id;
  const emails = new RegExp(`/api/users/${userId}/emails$`);
  const other = `${username}@home.example`;

  const { context, page, errors } = await consolePage(browser);
  await page.goto(`${ADMIN_URL}/application/users/${userId}`);
  const drawer = page.locator('app-user-editor');
  await drawer.getByRole('button', { name: 'Add another address', exact: true }).click();
  const line = drawer.locator('app-other-emails textarea').last();
  await expect(line).toBeFocused();
  await line.fill(other.toUpperCase());
  let saved = nextWrite(page, 'PUT', emails);
  await line.press('Enter');
  // Typed by an administrator: stored, and confirmed by nobody yet.
  expect(await (await expectOK(saved, 'adding the address')).json()).toEqual([{ email: other, confirmed: false }]);
  const row = drawer.locator('app-other-emails mat-form-field', { hasText: 'Not confirmed by the person yet' });
  await expect(row.locator('textarea')).toHaveValue(other);

  saved = nextWrite(page, 'PUT', emails);
  await row.getByRole('button', { name: 'Remove this address', exact: true }).click();
  expect(await (await expectOK(saved, 'removing the address')).json()).toEqual([]);
  await expect(drawer.locator('app-other-emails mat-form-field')).toHaveCount(0);

  expectNoErrors(errors, 'the addresses of an account');
  await context.close();
  await root.delete(`/api/users/${userId}`);
  await root.dispose();
});


test('console-actions: the rail\'s icon turns the console light, dark or to the system\'s scheme, and the choice is kept', async ({ browser }) => {
  const { context, page, errors } = await consolePage(browser);
  await page.goto(ADMIN_URL + '/infra/routes');
  const scheme = () => page.evaluate(() => document.documentElement.style.colorScheme);
  const resolved = () => page.evaluate(() => getComputedStyle(document.documentElement).colorScheme);
  const entry = page.locator('app-scheme-switch rail-nav-item');
  await expect(entry).toBeVisible();
  // Nothing chosen: the stylesheet's own value, and no inline one over it.
  expect(await resolved()).toBe('dark');
  await expect(entry.locator('mat-icon')).toHaveText('dark_mode');

  await entry.click();
  await expect(entry.locator('mat-icon')).toHaveText('brightness_auto');
  expect(await scheme()).toBe('light dark');
  await entry.click();
  await expect(entry.locator('mat-icon')).toHaveText('light_mode');
  expect(await scheme()).toBe('light');

  // Kept: the page comes back light, set before the application starts.
  await page.reload();
  await expect(page.locator('app-scheme-switch mat-icon')).toHaveText('light_mode');
  expect(await scheme()).toBe('light');

  await page.locator('app-scheme-switch rail-nav-item').click();
  await expect(page.locator('app-scheme-switch mat-icon')).toHaveText('dark_mode');
  expect(await scheme()).toBe('dark');
  expectNoErrors(errors, 'the colour scheme');
  await context.close();
});
