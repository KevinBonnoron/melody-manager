import type { Page } from '@playwright/test';
import { expect, test } from './support/test';

async function choose(page: Page, name: string | RegExp) {
  const saved = page.waitForResponse((response) => response.url().includes('/api/collections/users/records/') && response.request().method() === 'PATCH');
  await page.getByRole('button', { name, exact: typeof name === 'string' }).click();
  expect((await saved).ok()).toBe(true);
}

test('an accent follows the account to another browser and leaves it on sign-out', async ({ page, browser, baseURL }) => {
  const otherContext = await browser.newContext({ locale: 'en-US', storageState: { cookies: [], origins: [] } });
  const other = await otherContext.newPage();
  try {
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Appearance' }).click();
    await choose(page, 'Emerald');

    await other.goto('/login');
    await expect(other.locator('html')).toHaveAttribute('data-accent', 'violet');
    await other.getByLabel('Email').fill('e2e@melody.test');
    await other.getByLabel('Password', { exact: true }).fill('e2e-password');
    await other.getByRole('button', { name: 'Sign in' }).click();
    await expect(other).toHaveURL(`${baseURL}/`);
    await expect(other.locator('html')).toHaveAttribute('data-accent', 'emerald');

    await other.getByRole('button', { name: /E2E/ }).click();
    await other.getByRole('menuitem', { name: 'Log out' }).click();
    await expect(other).toHaveURL(/\/login$/);
    await expect(other.locator('html')).toHaveAttribute('data-accent', 'violet');
    expect(await other.evaluate(() => localStorage.getItem('melody-manager-theme-accent'))).toBeNull();
  } finally {
    await otherContext.close();
    await choose(page, 'Violet');
  }
});

test('a language follows the account to another browser and leaves it on sign-out', async ({ page, browser, baseURL }) => {
  const otherContext = await browser.newContext({ locale: 'en-US', storageState: { cookies: [], origins: [] } });
  const other = await otherContext.newPage();
  try {
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Appearance' }).click();
    await choose(page, 'Français');
    await expect(page.getByRole('button', { name: 'Apparence' })).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem('i18nextLng'))).toBe('fr');

    await other.goto('/login');
    await expect(other.getByRole('button', { name: 'Sign in' })).toBeVisible();
    expect(await other.evaluate(() => localStorage.getItem('i18nextLng'))).toBeNull();
    await other.getByLabel('Email').fill('e2e@melody.test');
    await other.getByLabel('Password', { exact: true }).fill('e2e-password');
    await other.getByRole('button', { name: 'Sign in' }).click();
    await expect(other).toHaveURL(`${baseURL}/`);
    await other.getByRole('button', { name: /E2E/ }).click();
    await expect(other.getByRole('menuitem', { name: 'Déconnexion' })).toBeVisible();
    expect(await other.evaluate(() => localStorage.getItem('i18nextLng'))).toBe('fr');

    await other.getByRole('menuitem', { name: 'Déconnexion' }).click();
    await expect(other).toHaveURL(/\/login$/);
    await expect(other.getByRole('button', { name: 'Sign in' })).toBeVisible();
    expect(await other.evaluate(() => localStorage.getItem('i18nextLng'))).toBeNull();
  } finally {
    await otherContext.close();
    await choose(page, /^(Follow the browser|Suivre le navigateur)$/);
    await expect(page.getByRole('button', { name: 'Appearance' })).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem('i18nextLng'))).toBeNull();
  }
});
