import { expect, test, type Page } from '@playwright/test';
import { ADMIN_URL, HTTPBIN_URL } from '../playwright.config';
import { expectNoErrors } from '../lib/console';
import { confirm, consolePage, expectOK, field, nextWrite, rootAPI, rowAction, uniq } from '../lib/actions';

// What an object names can go away after the object was saved: a field taken
// out of the model, a role deleted from the catalogue. The object is not
// rewritten when that happens, so it goes on carrying the name - and every
// later save of it sends the name back. A save that checks the WHOLE object
// against today's catalogue then refuses changes that have nothing to do with
// the name: a route that named a retired field could not even be paused
// (2026-12-15). Retiring a field on the Model screen takes it out of the
// routes (model-fields.spec.ts), so that is not how a route comes to name one
// the model lacks: a
// configuration IMPORTED without its definitions is, and that is how these
// tests get there. Then they make the clicks an operator makes next.

type API = Awaited<ReturnType<typeof rootAPI>>;

function routeNamed(id: string, more: Record<string, unknown>): Record<string, unknown> {
  return {
    id, name: id, order: 10, enabled: true, upstream: HTTPBIN_URL,
    predicates: [{ type: 'path', args: { patterns: [`/${id}/**`] } }],
    filters: [],
    ...more,
  };
}

// A route arriving the way a pulled configuration brings it: merged in, with
// whatever it names and this gateway does not have.
async function importRoute(root: API, route: Record<string, unknown>): Promise<void> {
  const res = await root.post('/api/config/import', { data: { version: 1, routes: [route] } });
  expect(res.ok(), `importing ${route['id']}: ${await res.text()}`).toBeTruthy();
  const back = await root.get(`/api/routes/${route['id']}`);
  expect(back.ok(), `the imported route ${route['id']} is not there: ${await back.text()}`).toBeTruthy();
}

async function pauseAndStart(page: Page, id: string, what: string, start = true): Promise<void> {
  await page.goto(ADMIN_URL + '/infra/routes');
  const row = page.locator('mat-row', { hasText: id });
  await expect(row).toBeVisible();
  const write = new RegExp(`/api/routes/${id}$`);
  let saved = nextWrite(page, 'PUT', write);
  await rowAction(page, row, 'Disable route');
  expect((await (await expectOK(saved, `pausing ${what}`)).json()).enabled).toBe(false);
  if (!start) return;
  saved = nextWrite(page, 'PUT', write);
  await rowAction(page, row, 'Enable route');
  expect((await (await expectOK(saved, `starting ${what} again`)).json()).enabled).toBe(true);
}

async function rename(page: Page, id: string, what: string): Promise<void> {
  await page.goto(`${ADMIN_URL}/infra/routes/${id}/target`);
  const editor = page.locator('app-route-editor');
  const name = editor.locator('header input');
  await expect(name).toHaveValue(id);
  await name.fill(`${id}-renamed`);
  const saved = nextWrite(page, 'PUT', new RegExp(`/api/routes/${id}$`));
  await editor.getByRole('button', { name: 'Save', exact: true }).click();
  expect((await (await expectOK(saved, `renaming ${what}`)).json()).name).toBe(`${id}-renamed`);
}

test('console-stale: an imported route naming a field the model lacks is still paused, started and edited', async ({ browser }) => {
  const root = await rootAPI();
  const id = `e2e-stale-${uniq()}`;
  const unknown = `e2eNeverDefined${uniq()}`;
  await importRoute(root, routeNamed(id, {
    identity: { mechanism: 'headers', attributes: [{ field: 'username' }, { field: unknown }] },
  }));
  // The import kept the name: that is the state the clicks below start from.
  expect(JSON.stringify((await (await root.get(`/api/routes/${id}`)).json()).identity)).toContain(unknown);

  const { context, page, errors } = await consolePage(browser);
  await pauseAndStart(page, id, 'a route that names an unknown field');
  await rename(page, id, 'a route that names an unknown field');
  expectNoErrors(errors, 'a route naming an unknown field');
  await context.close();
  await root.delete(`/api/routes/${id}`);
  await root.dispose();
});

test('console-stale: an imported route asking for a role the catalogue lacks is still paused, started and edited', async ({ browser }) => {
  const root = await rootAPI();
  const id = `e2e-stale-${uniq()}`;
  await importRoute(root, routeNamed(id, { access: { level: 'auth', roles: [`E2E_NEVER_DECLARED_${uniq().toUpperCase()}`] } }));

  const { context, page, errors } = await consolePage(browser);
  await pauseAndStart(page, id, 'a route that asks for an unknown role');
  await rename(page, id, 'a route that asks for an unknown role');
  expectNoErrors(errors, 'a route asking for an unknown role');
  await context.close();
  await root.delete(`/api/routes/${id}`);
  await root.dispose();
});

test('console-stale: an imported route reading a vault entry that is not there can still be paused', async ({ browser }) => {
  const root = await rootAPI();
  const id = `e2e-stale-${uniq()}`;
  await importRoute(root, routeNamed(id, { upstream: `\${e2e_never_stored_${uniq()}}` }));

  const { context, page, errors } = await consolePage(browser);
  await pauseAndStart(page, id, 'a route that reads a missing vault entry', false);
  expectNoErrors(errors, 'a route reading a missing vault entry');
  await context.close();
  await root.delete(`/api/routes/${id}`);
  await root.dispose();
});

test('console-stale: a role a route asks for is not deleted, and the drawer says which route', async ({ browser }) => {
  const root = await rootAPI();
  const role = `E2E_STALE_${uniq().toUpperCase()}`;
  const id = `e2e-stale-${uniq()}`;
  const { context, page } = await consolePage(browser);

  // Created from its drawer.
  await page.goto(ADMIN_URL + '/application/roles/new');
  const drawer = page.locator('app-role-editor');
  await field(drawer, 'Role name').fill(role);
  const made = nextWrite(page, 'POST', /\/api\/roles$/);
  await drawer.getByRole('button', { name: 'Create', exact: true }).click();
  await expectOK(made, 'creating the role');

  const route = await root.put(`/api/routes/${id}`, { data: routeNamed(id, { access: { level: 'auth', roles: [role] } }) });
  expect(route.ok(), await route.text()).toBeTruthy();

  // Deleting asks first, and is refused while the route asks for the role.
  const path = new RegExp(`/api/roles/${role}$`);
  await page.goto(`${ADMIN_URL}/application/roles/${role}`);
  let gone = nextWrite(page, 'DELETE', path);
  await drawer.getByRole('button', { name: 'Delete', exact: true }).click();
  await confirm(page, 'Delete');
  expect((await gone).status()).toBe(422);
  await expect(page.getByText(new RegExp(`still named by 1 rule.*${id}`))).toBeVisible();

  // The route let go of it: the same click goes through.
  const freed = await root.put(`/api/routes/${id}`, { data: { ...(await (await root.get(`/api/routes/${id}`)).json()), access: { level: 'auth' } } });
  expect(freed.ok(), await freed.text()).toBeTruthy();
  await page.goto(`${ADMIN_URL}/application/roles/${role}`);
  gone = nextWrite(page, 'DELETE', path);
  await drawer.getByRole('button', { name: 'Delete', exact: true }).click();
  await confirm(page, 'Delete');
  await expectOK(gone, 'deleting a role nothing asks for any more');

  await context.close();
  await root.delete(`/api/routes/${id}`);
  await root.dispose();
});
