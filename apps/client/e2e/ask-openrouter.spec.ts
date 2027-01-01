import { createHash } from 'node:crypto';
import { expect, test } from './support/test';

test('an administrator can authorize OpenRouter without typing a key or model', async ({ page, baseURL }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'Use only the isolated test server.');
  const settings = '/admin/settings';
  await page.goto(settings);
  const configure = page.getByText('Configure Ask Melody', { exact: true });
  const form = page.getByRole('dialog', { name: 'Configure Ask Melody' });
  let challenge = '';
  let state = '';
  let exchanges = 0;
  await page.route('https://openrouter.ai/auth?*', (route) => route.fulfill({ contentType: 'text/html', body: '<title>Authorize Melody Manager</title>' }));
  await page.route('**/api/ask-melody/settings/openrouter', async (route) => {
    exchanges++;
    const { code, codeVerifier, revision } = route.request().postDataJSON();
    expect(code).toBe('approved');
    expect(revision).toBe('');
    expect(createHash('sha256').update(codeVerifier).digest('base64url')).toBe(challenge);
    await route.fulfill({ json: { baseUrl: 'https://openrouter.ai/api/v1', hasKey: true, model: 'openrouter/auto' } });
  });

  async function authorize() {
    await configure.click();
    await form.getByRole('tab', { name: 'OpenRouter' }).click();
    await expect(form.getByText(/all listeners are billed/)).toBeVisible();
    await expect(form.locator('input:not([type=hidden])')).toHaveCount(0);
    await form.getByRole('button', { name: 'Connect OpenRouter' }).click();
    await page.waitForURL('https://openrouter.ai/auth?*');
    const params = new URL(page.url()).searchParams;
    expect(params.get('callback_url')).toBe(new URL(settings, baseURL).href);
    expect(params.get('code_challenge_method')).toBe('S256');
    expect(params.has('code_verifier')).toBe(false);
    expect(params.get('state')).toBeTruthy();
    expect(params.get('state')).not.toBe(state);
    state = params.get('state') as string;
    challenge = params.get('code_challenge') as string;
    return params.get('callback_url') as string;
  }

  const failure = page.getByText(/OpenRouter connection interrupted/);
  await page.goto(`${await authorize()}?error=access_denied`);
  await expect(failure).toBeVisible();
  await expect(page).toHaveURL(settings);
  await page.goto(`${await authorize()}?code=approved&state=mismatch`);
  await expect(failure).toBeVisible();
  expect(exchanges).toBe(0);
  const callback = `${await authorize()}?code=approved&state=${state}`;
  await page.goto(callback);
  await expect(page.getByText('OpenRouter is connected to this server.')).toBeVisible();
  await expect(page).toHaveURL(settings);
  await page.goto(callback);
  await expect(failure).toBeVisible();
  expect(exchanges).toBe(1);
});
