import { expect, request, test, type Page, type Route } from '@playwright/test';
import { ADMIN_URL } from '../playwright.config';
import { authFile, ENTERPRISE, seeded } from '../lib/fixtures';

// The phone test address on the console (MOBILE-08): the Mobile screen's
// section and the shell's banner. The gateway's answers are played by the
// test - opening one for real starts a Cloudflare quick tunnel, which a test
// run has no business doing - so what is proven here is the console's half:
// what it shows for each answer, what it sends, and that the banner follows
// the live channel rather than a timer.

// The times are read in UTC: root has no zone on its profile, so the console
// writes them in the browser's.
test.use({ timezoneId: 'UTC' });

const EXPIRES = '2030-01-02T10:30:00Z';

interface TestAddress {
  allowed: boolean;
  why?: string;
  durations: number[];
  defaultMinutes: number;
  open: boolean;
  address?: string;
  openedAt?: string;
  expiresAt?: string;
  openedBy?: string;
}

const closed = (): TestAddress => ({
  allowed: true,
  durations: [15, 30, 60, 120, 240],
  defaultMinutes: 60,
  open: false,
});

const opened = (): TestAddress => ({
  ...closed(),
  open: true,
  address: 'https://quick-test-words.trycloudflare.com',
  openedAt: '2030-01-02T10:00:00Z',
  expiresAt: EXPIRES,
  openedBy: 'root',
});

// Plays the endpoint: GET answers `state.now`, POST and DELETE record what
// they were sent and answer what the test says they return.
async function playEndpoint(page: Page, state: { now: TestAddress | null; status?: number }) {
  const calls: { method: string; body: unknown }[] = [];
  await page.route('**/api/mobile/test-address', async (route: Route) => {
    const req = route.request();
    const method = req.method();
    calls.push({ method, body: req.postDataJSON?.() ?? null });
    if (method === 'POST') state.now = opened();
    if (method === 'DELETE') state.now = closed();
    if (state.now === null) {
      await route.fulfill({
        status: state.status ?? 404,
        json: { error: 'the phone test address is part of the Enterprise edition, and this is the Community edition' },
      });
      return;
    }
    await route.fulfill({ json: state.now });
  });
  return calls;
}

test.describe('mobile test mode', () => {
  test.skip(!ENTERPRISE, 'the Mobile screen is Enterprise: the community image answers 404 for all of it');

  test('the section is not shown when the gateway answers 404', async ({ browser }) => {
    const context = await browser.newContext({ storageState: authFile('root') });
    const page = await context.newPage();
    await playEndpoint(page, { now: null, status: 404 });
    await page.goto(ADMIN_URL + '/application/mobile');
    await expect(page.getByText('Offer the app on phones')).toBeVisible();
    await expect(page.locator('.test-mode')).toHaveCount(0);
    await expect(page.locator('.test-address')).toHaveCount(0);
    await context.close();
  });

  test('not allowed: the switch is disabled and the reason shown', async ({ browser }) => {
    const context = await browser.newContext({ storageState: authFile('root') });
    const page = await context.newPage();
    const why = 'This gateway already has a public address: pair through it.';
    await playEndpoint(page, { now: { ...closed(), allowed: false, why } });
    await page.goto(ADMIN_URL + '/application/mobile');
    const section = page.locator('.test-mode');
    await expect(section).toBeVisible();
    await expect(section.getByRole('switch', { name: 'Test mode' })).toBeDisabled();
    await expect(section.getByText(why)).toBeVisible();
    await expect(section.getByRole('img', { name: 'Cloudflare' })).toBeVisible();
    await expect(section.getByRole('link', { name: 'How test mode works' })).toHaveAttribute(
      'href',
      'https://meerkat.softwarity.dev/docs/mobile/test-mode',
    );
    await context.close();
  });

  test('opening sends the duration chosen, and the open state shows the address and its end time', async ({ browser }) => {
    const context = await browser.newContext({ storageState: authFile('root') });
    const page = await context.newPage();
    const calls = await playEndpoint(page, { now: closed() });
    await page.goto(ADMIN_URL + '/application/mobile');
    const section = page.locator('.test-mode');
    // The gateway's default is preselected, labelled as a person reads it.
    await expect(section.getByRole('combobox')).toHaveText('1 h');
    await section.getByRole('combobox').click();
    await page.getByRole('option', { name: '30 min' }).click();
    await section.getByRole('switch', { name: 'Test mode' }).click();

    await expect(section.getByText('https://quick-test-words.trycloudflare.com')).toBeVisible();
    expect(calls.filter((c) => c.method === 'POST').map((c) => c.body)).toEqual([{ minutes: 30 }]);
    // An absolute end time, never "in 30 min".
    await expect(section).toContainText('Open until 2030-01-02T10:30Z - opened by root');
    await expect(section.getByRole('switch', { name: 'Test mode' })).toBeChecked();
    // The shell says so on every screen.
    await expect(page.locator('.test-address')).toContainText('Phone test mode is open until 10:30Z');
    await context.close();
  });

  test('turning the switch off closes the address', async ({ browser }) => {
    const context = await browser.newContext({ storageState: authFile('root') });
    const page = await context.newPage();
    const calls = await playEndpoint(page, { now: opened() });
    await page.goto(ADMIN_URL + '/application/mobile');
    const section = page.locator('.test-mode');
    await expect(section.getByRole('switch', { name: 'Test mode' })).toBeChecked();
    await section.getByRole('switch', { name: 'Test mode' }).click();

    await expect(section.getByRole('switch', { name: 'Test mode' })).not.toBeChecked();
    expect(calls.some((c) => c.method === 'DELETE')).toBe(true);
    await expect(section.getByText('trycloudflare.com')).toHaveCount(0);
    await expect(page.locator('.test-address')).toHaveCount(0);
    await context.close();
  });

  test('a refusal puts the switch back and shows the sentence', async ({ browser }) => {
    const context = await browser.newContext({ storageState: authFile('root') });
    const page = await context.newPage();
    await playEndpoint(page, { now: closed() });
    // Registered after: the last route added is the first one asked.
    await page.route('**/api/mobile/test-address', async (route) => {
      if (route.request().method() !== 'POST') return route.fallback();
      await route.fulfill({ status: 503, json: { error: 'Cloudflare did not answer: try again in a minute.' } });
    });
    await page.goto(ADMIN_URL + '/application/mobile');
    const section = page.locator('.test-mode');
    await section.getByRole('switch', { name: 'Test mode' }).click();
    await expect(section.getByText('Cloudflare did not answer: try again in a minute.')).toBeVisible();
    await expect(section.getByRole('switch', { name: 'Test mode' })).not.toBeChecked();
    await context.close();
  });

  test('the banner appears when the live channel says a mobile setting moved', async ({ browser }) => {
    const context = await browser.newContext({ storageState: authFile('root') });
    const page = await context.newPage();
    const state: { now: TestAddress | null } = { now: closed() };
    await playEndpoint(page, state);
    await page.goto(ADMIN_URL + '/vault');
    // The live channel is up: the dot beside the user menu says so.
    await expect(page.locator('.lw-indicator:not(.lw-down)')).toBeVisible();
    await expect(page.locator('.test-address')).toHaveCount(0);

    // Another administrator opens it: the gateway records a mobile change,
    // and the console reads the state again because of it, not of a timer.
    // A real mobile write stands in for that record here.
    state.now = opened();
    const root = await request.newContext({ baseURL: ADMIN_URL, storageState: authFile('root') });
    const before = await (await root.get('/api/mobile/portal')).json();
    let tablet = !!before.tablet.enabled;
    // The channel's first frame is what the tab already knew, never news: a
    // write landing before it is absorbed there. Write again until one is told.
    await expect(async () => {
      tablet = !tablet;
      const put = await root.put('/api/mobile/portal', { data: { ...before, tablet: { ...before.tablet, enabled: tablet } } });
      expect(put.ok(), await put.text()).toBe(true);
      await expect(page.locator('.test-address')).toBeVisible({ timeout: 3000 });
    }).toPass({ timeout: 20_000 });

    await expect(page.locator('.test-address')).toContainText(
      'Phone test mode is open until 10:30Z: a temporary public address through Cloudflare.',
    );
    await expect(page.locator('.test-address').getByRole('link', { name: 'Mobile app' })).toBeVisible();

    expect((await root.put('/api/mobile/portal', { data: before })).ok()).toBe(true);
    await root.dispose();
    await context.close();
  });

  test('a phone paired through the test address says so, open or closed', async ({ browser }) => {
    const context = await browser.newContext({ storageState: authFile('root') });
    const page = await context.newPage();
    await playEndpoint(page, { now: closed() });
    const phone = { platform: 'android', format: 'phone', state: 'active', createdAt: 1893578400, notifications: true, approves: false };
    await page.route('**/api/users/*/pairings', (route) =>
      route.fulfill({
        json: [
          { ...phone, id: 'p-open', name: 'Phone on the test address', testAddress: 'https://quick-test-words.trycloudflare.com' },
          { ...phone, id: 'p-closed', name: 'Phone after the test', testAddress: 'https://quick-test-words.trycloudflare.com', testClosedAt: 1893582000 },
          { ...phone, id: 'p-plain', name: 'Phone on the public name' },
        ],
      }),
    );
    await page.goto(ADMIN_URL + '/application/users');
    await page.getByRole('cell', { name: seeded().users['user'].username }).first().click();
    // The paired phones are under the account's security.
    await page.getByRole('button', { name: /^Security/ }).click();
    const row = (name: string) => page.locator('app-paired-phones .row', { hasText: name });
    await expect(row('Phone on the test address').locator('mat-chip')).toHaveText('Test address');
    await expect(row('Phone after the test').locator('mat-chip')).toHaveText('Test address closed');
    await expect(row('Phone on the public name').locator('mat-chip')).toHaveCount(0);
    await context.close();
  });
});
