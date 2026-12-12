import type { Page } from '@playwright/test';
import { expect, test } from './support/test';

async function chooseAccent(page: Page, name: string) {
  const saved = page.waitForResponse((response) => response.url().includes('/api/collections/users/records/') && response.request().method() === 'PATCH');
  await page.getByRole('button', { name, exact: true }).click();
  expect((await saved).ok()).toBe(true);
}

test('an accent follows the account to another browser and leaves it on sign-out', async ({ page, browser, baseURL }) => {
  const otherContext = await browser.newContext({ locale: 'en-US', storageState: { cookies: [], origins: [] } });
  const other = await otherContext.newPage();
  try {
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Appearance' }).click();
    await chooseAccent(page, 'Emerald');

    await other.goto('/login');
    await expect(other.locator('html')).toHaveAttribute('data-accent', 'violet');
    await other.getByLabel('Email').fill('e2e@melody.test');
    await other.getByLabel('Password', { exact: true }).fill('e2e-password');
    await other.getByRole('button', { name: 'Sign in' }).click();
    await expect(other).toHaveURL(`${baseURL}/`);
    await expect(other.locator('html')).toHaveAttribute('data-accent', 'emerald');
    expect(await other.evaluate(() => localStorage.getItem('melody-manager-theme-cursor'))).toBeNull();

    await other.getByRole('button', { name: /E2E/ }).click();
    await other.getByRole('menuitem', { name: 'Log out' }).click();
    await expect(other).toHaveURL(/\/login$/);
    await expect(other.locator('html')).toHaveAttribute('data-accent', 'violet');
    expect(await other.evaluate(() => localStorage.getItem('melody-manager-theme-accent'))).toBeNull();
  } finally {
    await otherContext.close();
    await chooseAccent(page, 'Violet');
  }
});
