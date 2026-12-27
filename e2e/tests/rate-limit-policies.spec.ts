import { expect, request, test } from '@playwright/test';
import { ADMIN_URL, DATA_URL, HTTPBIN_URL } from '../playwright.config';
import { authFile } from '../lib/fixtures';

// What a rate limit does with a request over it (ROUTE-08, QUOTA-02): block,
// throttle or only log. Proven here: the three are written and read back, a
// limit that says nothing blocks, a nonsense policy is refused with the list,
// a limit that only logs serves everything and counts what was over, and the
// route editor writes each one with its own button.

const ROUTE = 'e2e-limit-policies';

function route(limits: unknown[]) {
  return {
    id: ROUTE,
    name: 'Limit policies',
    // Ahead of the seeded catch-all, behind the seeded routes: a test that
    // takes the first route must not be handed one that goes away.
    order: 500,
    enabled: true,
    upstream: HTTPBIN_URL,
    predicates: [{ type: 'path', args: { patterns: [`/${ROUTE}/**`] } }],
    filters: [{ type: 'strip-prefix', args: { parts: 1 } }],
    limits,
  };
}

test('rate limit policies: written, read back, and a limit that only logs serves and counts', async () => {
  const root = await request.newContext({ baseURL: ADMIN_URL, storageState: authFile('root') });
  try {
    const saved = await root.put(`/api/routes/${ROUTE}`, {
      data: route([
        { per: 'route', requests: 2, window: 'PT1M', policy: 'log' },
        { per: 'ip', requests: 1000, window: 'PT1M', policy: 'throttle', maxWait: 'PT2S' },
        { per: 'ip', requests: 5000, window: 'PT1M', policy: 'block', maxWait: 'PT2S' },
      ]),
    });
    expect(saved.ok(), await saved.text()).toBeTruthy();
    const read = await (await root.get(`/api/routes/${ROUTE}`)).json();
    expect(read.limits[0].policy).toBe('log');
    expect(read.limits[1]).toMatchObject({ policy: 'throttle', maxWait: 'PT2S' });
    // Block is what a limit means when it says nothing: not written back, and
    // it waits for nothing.
    expect(read.limits[2].policy).toBeUndefined();
    expect(read.limits[2].maxWait).toBeUndefined();

    const bad = await root.put(`/api/routes/${ROUTE}`, {
      data: route([{ per: 'route', requests: 2, window: 'PT1M', policy: 'slow' }]),
    });
    expect(bad.ok()).toBeFalsy();
    expect(await bad.text()).toContain('block, throttle, log');

    // Five calls on a limit of two that only logs: all served, three counted.
    // Asked again when the count is short: the counters start over whenever
    // the routes are reloaded, and the other tests save routes of their own.
    const data = await request.newContext({ baseURL: DATA_URL });
    await expect
      .poll(async () => {
        for (let i = 0; i < 5; i++) {
          expect((await data.get(`/${ROUTE}/get`)).status()).toBe(200);
        }
        const health = await (await root.get('/api/routes/health')).json();
        expect(health[ROUTE].limits[0].blocked ?? 0).toBe(0);
        return health[ROUTE].limits[0].noted ?? 0;
      })
      .toBeGreaterThanOrEqual(3);
  } finally {
    await root.delete(`/api/routes/${ROUTE}`);
  }
});

test.describe('rate limit policies in the route editor', () => {
  test.use({ storageState: authFile('root') });

  test('a new limit blocks, and its line chooses what it does over the limit', async ({ page }) => {
    const root = await request.newContext({ baseURL: ADMIN_URL, storageState: authFile('root') });
    try {
      expect((await root.put(`/api/routes/${ROUTE}`, { data: route([]) })).ok()).toBeTruthy();
      await page.goto(ADMIN_URL + `/infra/routes/${ROUTE}/limits`);
      const add = page.getByRole('button', { name: 'Add a limit', exact: true });
      await add.click();
      await add.click();
      await add.click();
      await expect(page.getByLabel('Over the limit')).toHaveCount(3);
      // Only a held request waits: the field comes with the policy.
      await expect(page.getByLabel('Longest wait')).toHaveCount(0);
      const over = (i: number) => page.locator('app-rate-limits .limit').nth(i).locator('.policy mat-select');
      await over(0).click();
      await page.getByRole('option', { name: 'Throttle' }).click();
      await expect(page.getByLabel('Longest wait')).toBeVisible();
      await expect(over(0)).toContainText('Throttle');
      await over(1).click();
      await page.getByRole('option', { name: 'Log only' }).click();
      await expect(over(1)).toContainText('Log only');
      await page.getByRole('button', { name: 'Save', exact: true }).click();
      await expect
        .poll(async () => ((await (await root.get(`/api/routes/${ROUTE}`)).json()).limits ?? []).map((l: { policy?: string }) => l.policy ?? 'block'))
        .toEqual(['throttle', 'log', 'block']);
    } finally {
      await root.delete(`/api/routes/${ROUTE}`);
    }
  });
});
