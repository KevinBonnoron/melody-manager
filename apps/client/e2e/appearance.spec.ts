import type { Page } from '@playwright/test';
import { AdminApi } from './support/api';
import { expect, test } from './support/test';

async function choose(page: Page, name: string | RegExp, field: 'accent' | 'language', value: string) {
  const saved = page.waitForResponse((response) => {
    const request = response.request();
    const section = field === 'accent' ? 'appearance' : 'regional';
    return response.url().includes('/api/collections/users/records/') && request.method() === 'PATCH' && request.postDataJSON()?.preferences?.[section]?.[field] === value;
  });
  await page.getByRole('button', { name, exact: typeof name === 'string' }).click();
  expect((await saved).ok()).toBe(true);
}

test('an accent follows the account to another browser and leaves it on sign-out', async ({ page, browser, baseURL }) => {
  const otherContext = await browser.newContext({ locale: 'en-US', storageState: { cookies: [], origins: [] } });
  const other = await otherContext.newPage();
  try {
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Appearance' }).click();
    await choose(page, 'Emerald', 'accent', 'emerald');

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
    await choose(page, 'Violet', 'accent', 'violet');
  }
});

test('a language follows the account to another browser and leaves it on sign-out', async ({ page, browser, baseURL }) => {
  const otherContext = await browser.newContext({ locale: 'en-US', storageState: { cookies: [], origins: [] } });
  const other = await otherContext.newPage();
  try {
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Appearance' }).click();
    await choose(page, 'Français', 'language', 'fr');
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
    await choose(page, /^(Follow the browser|Suivre le navigateur)$/, 'language', 'browser');
    await expect(page.getByRole('button', { name: 'Appearance' })).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem('i18nextLng'))).toBeNull();
  }
});

test('a different account does not inherit cached choices when a session disappears', async ({ page, browser, baseURL }) => {
  const api = new AdminApi(baseURL as string);
  await api.signIn();
  const email = `preferences-${crypto.randomUUID()}@melody.test`;
  const password = 'other-e2e-password';
  const user = await api.create('users', { email, password, passwordConfirm: password, name: 'Other' });
  try {
    await api.update('users', user.id as string, { onboardingDone: true, verified: true });
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Appearance' }).click();
    await choose(page, 'Emerald', 'accent', 'emerald');
    await choose(page, 'Français', 'language', 'fr');
    const state = await page.context().storageState();
    for (const origin of state.origins) {
      origin.localStorage = origin.localStorage.filter(({ name }) => name !== 'pb_auth_melody-manager');
    }
    const other = await browser.newContext({ locale: 'en-US', storageState: state });
    try {
      const login = await other.newPage();
      await login.goto('/login');
      await expect(login.locator('html')).toHaveAttribute('data-accent', 'emerald');
      await login.getByLabel('Email').fill(email);
      await login.getByLabel('Mot de passe', { exact: true }).fill(password);
      await login.getByRole('button', { name: 'Se connecter' }).click();
      await expect(login).toHaveURL(`${baseURL}/`);
      await expect(login.locator('html')).toHaveAttribute('data-accent', 'violet');
      await login.getByRole('button', { name: /Other/ }).click();
      await expect(login.getByRole('menuitem', { name: 'Log out' })).toBeVisible();
      expect(await api.first('users', `email = "${email}"`)).toMatchObject({ preferences: null });
    } finally {
      await other.close();
    }
  } finally {
    await api.delete('users', user.id as string);
    await choose(page, /^(Follow the browser|Suivre le navigateur)$/, 'language', 'browser');
    await choose(page, 'Violet', 'accent', 'violet');
  }
});
