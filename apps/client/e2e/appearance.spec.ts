import type { Page } from '@playwright/test';
import { AdminApi } from './support/api';
import { expect, test } from './support/test';

async function choose(page: Page, name: string | RegExp, field: 'accent' | 'language' | 'theme' | 'mode' | 'density' | 'coverSize' | 'defaultTab' | 'progressShape' | 'dateFormat', value: string) {
  const section = { accent: 'appearance', theme: 'appearance', mode: 'appearance', density: 'appearance', language: 'regional', dateFormat: 'regional', coverSize: 'library', defaultTab: 'library', progressShape: 'playback' }[field];
  const saved = page.waitForResponse((response) => {
    const request = response.request();
    return response.url().includes('/api/collections/users/records/') && request.method() === 'PATCH' && request.postDataJSON()?.preferences?.[section]?.[field] === value;
  });
  await page.getByRole('button', { name, exact: typeof name === 'string' }).click();
  expect((await saved).ok()).toBe(true);
}

function gate() {
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { wait, release };
}

function waitForAccount(page: Page) {
  return page.waitForResponse((response) => response.url().includes('/api/collections/users/records/') && response.url().includes('fields='));
}

function waitForSeen(page: Page) {
  return page.waitForResponse((response) => response.request().method() === 'PATCH' && response.request().postDataJSON()?.preferences?.seen?.profileThemes === true);
}

const personal = test.extend<{ existingAccount: boolean }>({
  existingAccount: false,
  storageState: { cookies: [], origins: [] },
  page: async ({ page, baseURL, existingAccount }, use) => {
    const api = new AdminApi(baseURL as string);
    await api.signIn();
    const email = `themes-${crypto.randomUUID()}@melody.test`;
    const password = 'themes-e2e-password';
    const user = await api.create('users', { email, password, passwordConfirm: password, name: 'Listener' });
    try {
      await api.update('users', user.id as string, { onboardingDone: true, verified: true, preferences: existingAccount ? { seen: { profileThemes: false } } : undefined });
      await page.goto('/login');
      await page.getByLabel('Email').fill(email);
      await page.getByLabel('Password', { exact: true }).fill(password);
      await page.getByRole('button', { name: 'Sign in' }).click();
      await expect(page).toHaveURL(`${baseURL}/`);
      await use(page);
    } finally {
      await api.delete('users', user.id as string);
    }
  },
});

personal('new accounts do not get badges for features available when they joined', async ({ page }) => {
  const account = page.getByRole('button', { name: /Listener/ });
  await expect(account).not.toHaveAccessibleDescription('New');
  await account.click();
  const profile = page.getByRole('menuitem', { name: /Profile/ });
  await expect(profile.getByText('New')).toHaveCount(0);
  await profile.click();
  const appearance = page.getByRole('button', { name: 'Appearance' });
  await expect(appearance).toBeVisible();
  await expect(appearance.getByText('New')).toHaveCount(0);
  await page.setViewportSize({ width: 390, height: 850 });
  await page.reload();
  await expect(appearance).toBeVisible();
  await expect(appearance.getByText('New')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Listener' })).not.toHaveAccessibleDescription('New');
});

const upgraded = personal.extend({ existingAccount: true });

upgraded('a new feature stays marked until visited and is then seen across devices without saving a theme', async ({ page, browser }) => {
  const account = page.getByRole('button', { name: /Listener/ });
  await expect(account).toHaveAccessibleDescription('New');
  await account.click();
  const profile = page.getByRole('menuitem', { name: /Profile/ });
  await expect(profile.getByText('New')).toBeVisible();
  await profile.click();
  const appearance = page.getByRole('button', { name: 'Appearance' });
  await expect(appearance.getByText('New')).toBeVisible();
  await page.getByRole('button', { name: 'Security' }).click();
  await expect(appearance.getByText('New')).toBeVisible();
  const state = await page.context().storageState();
  const seen = waitForSeen(page);
  await appearance.click();
  expect((await (await seen).json()).preferences).toEqual({ seen: { profileThemes: true } });
  await expect(appearance.getByText('New')).toHaveCount(0);
  await expect(account).not.toHaveAccessibleDescription('New');

  const mobile = await browser.newContext({ locale: 'en-US', storageState: state, viewport: { width: 390, height: 850 } });
  try {
    const other = await mobile.newPage();
    const refreshed = waitForAccount(other);
    await other.goto('/profile');
    await refreshed;
    await expect(other.getByRole('button', { name: 'Appearance' })).toBeVisible();
    await expect(other.getByRole('button', { name: 'Appearance' }).getByText('New')).toHaveCount(0);
    await expect(other.getByRole('link', { name: 'Listener' })).not.toHaveAccessibleDescription('New');
  } finally {
    await mobile.close();
  }
});

upgraded('Appearance clears a late New indicator without another click', async ({ page, baseURL }) => {
  const account = gate();
  await page.route('**/api/collections/users/records/*', async (route) => {
    if (route.request().method() === 'GET' && route.request().url().includes('fields=')) {
      await account.wait;
    }
    await route.continue();
  });
  const seen = waitForSeen(page);
  try {
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Appearance' }).click();
    await expect(page.getByRole('heading', { name: 'Appearance', exact: true })).toBeVisible();
  } finally {
    account.release();
  }
  const user = await (await seen).json();
  expect(user.preferences.seen.profileThemes).toBe(true);
  const api = new AdminApi(baseURL as string);
  await api.signIn();
  const seenAgain = waitForSeen(page);
  await api.update('users', user.id, { preferences: { seen: { profileThemes: false } } });
  expect((await (await seenAgain).json()).preferences.seen.profileThemes).toBe(true);
  await expect(page.getByRole('button', { name: /Listener/ })).not.toHaveAccessibleDescription('New');
});

personal('appearance choices save immediately and resetting keeps the theme, mode and library tab', async ({ page }) => {
  const root = page.locator('html');
  const press = (name: string) => page.getByRole('button', { name, exact: true }).click();
  await page.goto('/profile');
  await press('Appearance');
  await expect(page.getByRole('button', { name: 'Appearance', pressed: true })).toBeFocused();
  await choose(page, 'Vinyl', 'theme', 'vinyl');
  await expect(root).toHaveAttribute('data-skin', 'vinyl');
  await press('Playback');
  await expect(root).toHaveAttribute('data-skin', 'vinyl');
  await choose(page, 'Plain', 'progressShape', 'plain');
  await press('Library');
  await choose(page, 'Small', 'coverSize', 'small');
  await choose(page, 'Artists', 'defaultTab', 'artists');
  await press('Appearance');
  await choose(page, 'Compact', 'density', 'compact');
  await choose(page, 'Sky', 'accent', 'sky');
  await choose(page, 'Prism', 'theme', 'prism');
  await choose(page, 'Light', 'mode', 'light');
  await page.reload();
  await expect(root).toHaveAttribute('data-accent', 'sky');
  await expect(root).toHaveClass(/light/);
  await expect(root).toHaveAttribute('data-skin', 'prism');
  await expect(root).toHaveAttribute('data-density', 'compact');
  await expect(root).toHaveAttribute('data-cover-size', 'small');
  await press('Playback');
  await expect(page.getByRole('button', { name: 'Plain' })).toHaveAttribute('aria-pressed', 'true');
  await press('Appearance');
  await choose(page, 'Reset style', 'progressShape', 'auto');
  await expect(root).toHaveAttribute('data-accent', 'violet');
  await expect(root).toHaveClass(/light/);
  await expect(root).toHaveAttribute('data-skin', 'prism');
  await expect(root).toHaveAttribute('data-density', 'auto');
  await expect(root).toHaveAttribute('data-cover-size', 'auto');
  await press('Library');
  await expect(page.getByRole('button', { name: 'Artists' })).toHaveAttribute('aria-pressed', 'true');
  await choose(page, 'All', 'defaultTab', 'all');
  await press('Appearance');
  await choose(page, 'Melody', 'theme', 'melody');
});

personal('mobile keeps the chosen theme and colour on return and reload', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await page.goto('/profile');
  const appearance = page.getByRole('button', { name: 'Appearance' });
  await appearance.press('Enter');
  await expect(page.getByRole('heading', { name: 'Appearance', exact: true })).toBeFocused();
  await choose(page, 'Studio', 'theme', 'studio');
  await choose(page, 'Emerald', 'accent', 'emerald');
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'emerald');
  await expect(page.locator('html')).toHaveAttribute('data-skin', 'studio');
  await page.getByRole('button', { name: 'Back to profile' }).press('Enter');
  await expect(appearance).toBeFocused();
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-skin', 'studio');
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'emerald');
  await page.getByRole('button', { name: 'Language and region' }).click();
  await choose(page, '2026-12-31', 'dateFormat', 'iso');
  await page.getByRole('button', { name: 'Back to profile' }).click();
  await page.getByRole('button', { name: 'Account', exact: true }).click();
  await expect(page.getByText(/^[0-9]{4}-[0-9]{2}-[0-9]{2}$/)).toBeVisible();
  await page.getByRole('button', { name: 'Back to profile' }).click();
  await page.getByRole('button', { name: 'Language and region' }).click();
  await choose(page, 'Language default', 'dateFormat', 'auto');
});

personal('a failed explicit language choice matching the browser is saved again after reload', async ({ page }) => {
  await page.goto('/profile');
  await page.getByRole('button', { name: 'Language and region' }).click();
  await page.route('**/api/collections/users/records/*', (route) => (route.request().method() === 'PATCH' ? route.abort() : route.continue()));
  await page.getByRole('button', { name: 'English' }).click();
  await expect(page.getByText(/Could not save your language/)).toBeVisible();
  await page.unroute('**/api/collections/users/records/*');
  const saved = page.waitForResponse((response) => response.request().method() === 'PATCH' && response.request().postDataJSON()?.preferences?.regional?.language === 'en');
  await page.reload();
  expect((await (await saved).json()).preferences.regional.language).toBe('en');
  await page.getByRole('button', { name: 'Language and region' }).click();
  await expect(page.getByRole('button', { name: 'English', pressed: true })).toBeVisible();
});

personal('a late save in one tab preserves the other tab’s failed language choice on reload', async ({ page, context }) => {
  const other = await context.newPage();
  const first = gate();
  try {
    for (const tab of [page, other]) {
      const ready = waitForAccount(tab);
      await tab.goto('/profile');
      await ready;
      await tab.getByRole('button', { name: 'Language and region' }).click();
    }
    const records = '**/api/collections/users/records/*';
    await page.route(records, async (route) => {
      if (route.request().method() === 'PATCH') {
        await first.wait;
      }
      await route.continue();
    });
    await other.route(records, (route) => (route.request().method() === 'PATCH' ? route.abort() : route.continue()));
    await page.getByRole('button', { name: 'Français' }).click();
    await expect(page.getByRole('button', { name: 'Apparence' })).toBeVisible();
    await other.getByRole('button', { name: 'English' }).click();
    await expect(other.getByText(/Could not save your language/)).toBeVisible();
    await other.unroute(records);
    first.release();
    await expect(other.getByRole('button', { name: 'Apparence' })).toBeVisible();
    const retried = other.waitForResponse((response) => response.request().method() === 'PATCH' && response.request().postDataJSON()?.preferences?.regional?.language === 'en');
    await other.reload();
    expect((await (await retried).json()).preferences.regional.language).toBe('en');
    await expect(page.getByRole('button', { name: 'Appearance' })).toBeVisible();
  } finally {
    first.release();
    await other.close();
  }
});

personal('open devices receive other changes without replacing a pending local choice', async ({ page, browser }) => {
  const other = await browser.newPage({ locale: 'en-US', storageState: await page.context().storageState() });
  const held = gate();
  try {
    for (const device of [page, other]) {
      const ready = waitForAccount(device);
      await device.goto('/profile');
      await ready;
      await device.getByRole('button', { name: 'Appearance' }).click();
    }
    await choose(other, 'Vinyl', 'theme', 'vinyl');
    await expect(page.locator('html')).toHaveAttribute('data-skin', 'vinyl');
    await page.route('**/api/collections/users/records/*', async (route) => {
      if (route.request().method() === 'PATCH') {
        await held.wait;
      }
      await route.continue();
    });
    await page.getByRole('button', { name: 'Prism', exact: true }).click();
    await expect(page.locator('html')).toHaveAttribute('data-skin', 'prism');
    await choose(other, 'Sky', 'accent', 'sky');
    await expect(page.locator('html')).toHaveAttribute('data-accent', 'sky');
    await expect(page.locator('html')).toHaveAttribute('data-skin', 'prism');
    expect(await page.evaluate(() => localStorage.getItem('melody-manager-theme-skin'))).toBe('prism');
    expect(await page.evaluate(() => localStorage.getItem('melody-manager-theme-accent'))).toBe('sky');
    held.release();
    await expect(other.locator('html')).toHaveAttribute('data-skin', 'prism');
    await other.getByRole('button', { name: 'Language and region' }).click();
    await choose(other, 'Français', 'language', 'fr');
    await expect(page.getByRole('button', { name: 'Apparence' })).toBeVisible();
  } finally {
    held.release();
    await other.close();
  }
});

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
    await page.getByRole('button', { name: 'Language and region' }).click();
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
    await page.getByRole('button', { name: 'Language and region' }).click();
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
    await page.getByRole('button', { name: 'Appearance' }).click();
    await choose(page, 'Violet', 'accent', 'violet');
  }
});
