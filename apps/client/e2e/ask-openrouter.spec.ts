import { createHash } from 'node:crypto';
import { expect, test } from './support/test';

const connected = { enabled: true, baseUrl: 'https://openrouter.ai/api/v1', hasKey: true, model: 'openrouter/auto' };

test('an administrator can authorize OpenRouter without typing a key or model', async ({ page, baseURL }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'Use only the isolated test server.');
  await page.goto('/');
  await page.locator('header').getByRole('button', { name: 'Configure Ask Melody' }).click();
  const form = page.getByRole('dialog', { name: 'Configure Ask Melody' });
  await page.getByRole('menuitem', { name: 'OpenRouter' }).click();
  await expect(form.getByText(/all listeners are billed/)).toBeVisible();
  await expect(form.locator('input:not([type=hidden])')).toHaveCount(0);
  const settings = new URL('/admin/settings', baseURL).href;
  let challenge = '';
  let state = '';
  let exchanges = 0;
  await page.context().route('https://openrouter.ai/auth?*', (route) => route.fulfill({ contentType: 'text/html', body: '<title>Authorize Melody Manager</title>' }));
  await page.route('**/api/ask-melody', (route) => (exchanges ? route.fulfill({ json: { configured: true, revision: 'authorized' } }) : route.continue()));
  await page.route('**/api/ask-melody/settings', (route) => (exchanges ? route.fulfill({ json: connected }) : route.continue()));
  await page.route('**/api/ask-melody/settings/openrouter', async (route) => {
    exchanges++;
    const { code, codeVerifier, revision } = route.request().postDataJSON();
    expect(code).toBe('approved');
    expect(revision).toBe('');
    expect(createHash('sha256').update(codeVerifier).digest('base64url')).toBe(challenge);
    await expect(form.getByRole('button', { name: 'Saving…' })).toBeDisabled();
    await expect(form.getByRole('button', { name: 'Restart connection' })).toBeHidden();
    await route.fulfill({ json: connected });
  });

  async function authorize(restart = false) {
    const opened = page.context().waitForEvent('page');
    await form.getByRole('button', { name: restart ? 'Restart connection' : 'Connect OpenRouter' }).click();
    const popup = await opened;
    await popup.waitForURL('https://openrouter.ai/auth?*');
    await expect(page).toHaveURL('/');
    await expect(form.getByRole('status')).toContainText('OpenRouter window');
    const params = new URL(popup.url()).searchParams;
    const callback = new URL(params.get('callback_url') as string);
    expect(callback.origin + callback.pathname).toBe(settings);
    expect(callback.searchParams.get('openrouter')).toBeTruthy();
    expect(params.get('code_challenge_method')).toBe('S256');
    expect(params.has('code_verifier')).toBe(false);
    expect(params.get('state')).toBeTruthy();
    expect(params.get('state')).not.toBe(state);
    state = params.get('state') as string;
    challenge = params.get('code_challenge') as string;
    return { popup, callback };
  }

  const cancelled = await authorize();
  await cancelled.popup.close();
  for (const query of ['error=access_denied', 'code=approved&state=mismatch']) {
    const { popup, callback } = await authorize(query === 'error=access_denied');
    const closed = popup.waitForEvent('close');
    await popup.goto(`${callback}&${query}`, { waitUntil: 'commit' });
    await closed;
    await expect(form.getByRole('alert')).toContainText('OpenRouter connection interrupted');
  }
  expect(exchanges).toBe(0);
  const approved = await authorize();
  const callback = `${approved.callback}&code=approved&state=${state}`;
  await approved.popup.goto(callback, { waitUntil: 'commit' });
  await expect(form.getByText('OpenRouter is connected to this server.')).toBeVisible();
  await expect(form.getByRole('combobox', { name: 'Model name' })).toHaveValue('openrouter/auto');
  await expect(form.getByRole('button', { name: 'Save' })).toBeDisabled();
  await expect(page).toHaveURL('/');
  const replay = await page.context().newPage();
  await replay.goto(callback, { waitUntil: 'commit' });
  await expect.poll(() => replay.isClosed() || replay.url() === settings).toBe(true);
  await replay.close();
  expect(exchanges).toBe(1);
  await form.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.locator('header').getByRole('button', { name: 'Ask Melody', exact: true })).toBeVisible();
  await page.goto('/admin/settings');
  await expect(page.getByText('OpenRouter · Automatic selection')).toBeVisible();
  await page.getByRole('button', { name: 'Edit Ask Melody' }).click();
  await expect(form.getByText('OpenRouter is connected to this server.')).toBeVisible();
  await expect(page.getByRole('menu')).toHaveCount(0);
});

test('an administrator can retry settings and scroll the OpenRouter model list on a narrow screen', async ({ page }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'Use only the isolated test server.');
  await page.setViewportSize({ width: 320, height: 640 });
  let unavailable = true;
  await page.route('**/api/ask-melody', (route) => route.fulfill({ json: { configured: true, revision: 'authorized' } }));
  await page.route('**/api/ask-melody/settings', (route) => route.fulfill(unavailable ? { status: 503, json: { message: 'Unavailable' } } : { json: connected }));
  const models = Array.from({ length: 60 }, (_, index) => `provider/model-${index}`);
  await page.route('**/api/ask-melody/settings/models', (route) => route.fulfill({ json: { models } }));
  await page.route('**/api/ask-melody/settings/test', (route) => route.fulfill({ status: 429, json: { message: 'Busy' } }));

  await page.goto('/admin/settings');
  await expect(page.getByRole('alert').filter({ hasText: 'Settings are unavailable.' })).toBeVisible();
  unavailable = false;
  await page.getByRole('button', { name: 'Try again' }).click();
  await page.getByRole('button', { name: 'Service actions' }).click();
  await expect(page.getByRole('menuitem', { name: 'Delete configuration' })).toBeInViewport({ ratio: 1 });
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Edit Ask Melody' }).click();
  const form = page.getByRole('dialog', { name: 'Configure Ask Melody' });
  await form.getByRole('button', { name: 'Test connection' }).click();
  await expect(form.getByRole('alert')).toContainText('Ask Melody is busy');
  const model = form.getByRole('combobox', { name: 'Model name' });
  await model.click();
  const list = form.getByRole('listbox', { name: 'Model name' });
  await expect(list).toBeInViewport({ ratio: 1 });
  const last = list.getByRole('option', { name: 'provider/model-59' });
  await expect(last).not.toBeInViewport();
  await list.hover();
  await page.mouse.wheel(0, 3000);
  await expect(last).toBeInViewport({ ratio: 1 });
  await last.click();
  await expect(model).toHaveValue('provider/model-59');
  await expect(form.getByRole('alert')).toBeHidden();
  await model.fill('unlisted');
  await expect(form.getByText(/No matching model/)).toBeVisible();
  await model.press('Escape');
  await expect(form.getByText(/No matching model/)).toBeHidden();
  await expect(model).toBeFocused();
  await expect(model).toHaveValue('unlisted');
});
