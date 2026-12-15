import { expect, request, type APIRequestContext, type Browser, type Locator, type Page, type Response } from '@playwright/test';
import { ADMIN_URL } from '../playwright.config';
import { authFile } from './fixtures';
import { watchErrors } from './console';

// What the specs that CLICK share: a write is a click in the browser, and the
// proof is the answer to the request the click sent.

export const uniq = () => Math.random().toString(36).slice(2, 8);

// The write the next click sends: its answer, awaited after the click.
export function nextWrite(page: Page, method: string, path: RegExp): Promise<Response> {
  return page.waitForResponse((r) => r.request().method() === method && path.test(new URL(r.url()).pathname));
}

export async function expectOK(answer: Promise<Response>, what: string): Promise<Response> {
  const res = await answer;
  expect(res.status(), `${what}: ${await res.text()}`).toBeLessThan(300);
  return res;
}

// A row's actions are a toolbar floating over the hovered row, outside it, and
// a live redraw closes it under the cursor: hover and click go together.
export async function rowAction(page: Page, row: Locator, name: string): Promise<void> {
  await expect(async () => {
    await row.hover();
    await page.getByRole('button', { name, exact: true }).click({ timeout: 2000 });
  }).toPass({ timeout: 20_000 });
}

// The class Material gives the cells of a column named by an id.
export const column = (id: string) => `.mat-column-${id.replace(/[^a-z0-9_-]/gi, '-')}`;

export async function rootAPI(): Promise<APIRequestContext> {
  return request.newContext({ baseURL: ADMIN_URL, storageState: authFile('root') });
}

// A console page signed in as root, its errors watched from the first request.
export async function consolePage(browser: Browser) {
  const context = await browser.newContext({ storageState: authFile('root') });
  const page = await context.newPage();
  return { context, page, errors: watchErrors(page) };
}

// The button of the confirmation dialog a dangerous click opens.
export async function confirm(page: Page, label: string): Promise<void> {
  await page.locator('mat-dialog-container').getByRole('button', { name: label, exact: true }).click();
}

// The field an app-form-field (or a mat-form-field) labels.
export function field(scope: Page | Locator, label: string): Locator {
  return scope.locator('mat-form-field').filter({ hasText: label }).locator('input, textarea').first();
}
