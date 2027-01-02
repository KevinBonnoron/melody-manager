import { once } from 'node:events';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import fr from '../src/i18n/locales/fr.json' with { type: 'json' };
import { AdminApi } from './support/api';
import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

test.afterEach(async ({ page }) => {
  if (!process.env.E2E_BASE_URL) {
    await page.request.delete('/api/ask-melody/settings', { headers: await authorization(page) });
  }
});

test('discovering Ask Melody settings leaves the chat new and syncs across devices', async ({ page, browser, baseURL }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'Only change settings on the isolated test server.');
  const api = new AdminApi(baseURL as string);
  await api.signIn();
  await page.goto('/');
  const headers = await authorization(page);
  const setup = 'Configure Ask Melody';
  const fresh = page.getByRole('button', { name: setup });
  await expect(fresh).toBeVisible();
  await expect(fresh).not.toHaveAccessibleDescription('New');

  const email = `announce-${crypto.randomUUID()}@melody.test`;
  const password = 'announcement-e2e-password';
  const user = await api.create('users', { email, password, passwordConfirm: password, role: 'admin', name: 'Administrator', verified: true, onboardingDone: true, preferences: { seen: { askMelody: false, askMelodySettings: false } } });
  const admin = await browser.newPage({ baseURL, storageState: { cookies: [], origins: [] } });
  try {
    await admin.goto('/login');
    await admin.getByLabel('Email').fill(email);
    await admin.getByLabel('Password', { exact: true }).fill(password);
    await admin.getByRole('button', { name: 'Sign in' }).click();
    const header = admin.locator('header').getByRole('button', { name: setup });
    await expect(header).toHaveAccessibleDescription('New');
    const settings = admin.getByRole('link', { name: 'Settings', exact: true });
    await expect(settings.getByText('New')).toBeVisible();
    const toggle = admin.getByRole('button', { name: 'Toggle the sidebar', exact: true });
    await toggle.click();
    await expect(settings.getByText('New')).toHaveCount(0);
    await expect(settings).toHaveAccessibleDescription('New');
    await toggle.click();
    await expect(settings.getByText('New')).toBeVisible();
    await settings.click();
    const main = admin.getByRole('main');
    await expect(main.getByText('New', { exact: true })).toBeVisible();
    await expect(settings.getByText('New')).toBeVisible();

    const mobile = await browser.newPage({ baseURL, storageState: await admin.context().storageState(), viewport: { width: 390, height: 850 } });
    try {
      await mobile.goto('/');
      const mobileSetup = mobile.getByRole('button', { name: setup });
      await expect(mobileSetup).toHaveAccessibleDescription('New');
      await main.getByText('Configure', { exact: true }).click();
      const form = admin.getByRole('dialog', { name: setup });
      await expect(admin.getByRole('menuitem', { name: 'Custom server' })).toBeVisible();
      await expect(form).toBeHidden();
      await expect(mobileSetup).not.toHaveAccessibleDescription('New');
      await admin.keyboard.press('Escape');
      await expect(admin.getByRole('menu')).toBeHidden();
      await expect(header).not.toHaveAccessibleDescription('New');
      await expect(settings.getByText('New')).toHaveCount(0);
      await expect(main.getByText('New', { exact: true })).toHaveCount(0);

      await header.click();
      await admin.getByRole('menuitem', { name: 'Custom server' }).click();
      await form.getByLabel('API base URL').fill('http://127.0.0.1:8080/v1');
      await form.getByLabel('Model name').fill('test-model');
      await form.getByRole('button', { name: 'Save', exact: true }).click();
      await expect(form).toBeHidden();
      const chat = admin.getByRole('button', { name: 'Ask Melody', exact: true });
      await expect(chat).toHaveAccessibleDescription('New');
      await page.reload();
      const freshChat = page.getByRole('button', { name: 'Ask Melody', exact: true });
      await expect(freshChat).toBeVisible();
      await expect(freshChat).not.toHaveAccessibleDescription('New');
      await mobile.reload();
      const mobileChat = mobile.getByRole('button', { name: 'Ask Melody', exact: true });
      await expect(mobileChat).toHaveAccessibleDescription('New');
      await mobileChat.click();
      await mobile.getByRole('button', { name: 'Not now' }).click();
      await expect(chat).not.toHaveAccessibleDescription('New');
      await expect(mobileChat).not.toHaveAccessibleDescription('New');

      await api.update('users', user.id as string, { preferences: { regional: { language: 'fr' } } });
      await mobile.goto('/admin/settings');
      const edit = mobile.getByRole('button', { name: fr.AskMelody.edit });
      await expect(mobile.getByText(`${fr.AskMelody.custom} · test-model`)).toBeVisible();
      await edit.click();
      const configured = mobile.getByRole('dialog', { name: fr.AskMelody.setup });
      const service = configured.getByRole('combobox', { name: fr.AskMelody.service, exact: true });
      await expect(service).toHaveText(fr.AskMelody.custom);
      await expect(configured.getByRole('combobox', { name: fr.AskMelody.model })).toHaveValue('test-model');
      await service.click();
      await mobile.getByRole('option', { name: 'OpenRouter' }).click();
      await expect(configured.getByRole('button', { name: fr.AskMelody.connectOpenRouter })).toBeVisible();
      await expect(configured.getByLabel(fr.AskMelody.baseUrl)).toBeHidden();
      await expect(mobile.getByRole('menu')).toHaveCount(0);
      await mobile.keyboard.press('Escape');
      await expect(configured).toBeHidden();
      await expect(mobile.getByText(`${fr.AskMelody.custom} · test-model`)).toBeVisible();
      const actions = mobile.getByRole('button', { name: fr.AskMelody.actions });
      await actions.click();
      await expect(mobile.getByRole('menuitem', { name: fr.AskMelody.remove })).toBeVisible();
      await mobile.getByRole('menuitem', { name: fr.AskMelody.pauseService }).click();
      await mobile.getByRole('dialog', { name: fr.AskMelody.pauseTitle }).getByRole('button', { name: fr.AskMelody.pauseService }).click();
      await expect(mobile.getByText(fr.AskMelody.inactive, { exact: true })).toBeVisible();
      await actions.click();
      await expect(mobile.getByRole('menuitem', { name: fr.AskMelody.resumeService })).toBeVisible();
      await mobile.keyboard.press('Escape');
      await page.request.delete('/api/ask-melody/settings', { headers });
      await mobile.reload();
      await mobile.getByText(fr.ProviderCardActions.configure, { exact: true }).click();
      const choices = mobile.getByRole('menuitem');
      await expect(choices.first()).toHaveText(fr.AskMelody.custom);
      await expect(choices.last()).toHaveText('OpenRouter');
      await expect(choices).toHaveCount(2);
      await expect(choices.last()).toBeInViewport({ ratio: 1 });
      const heights = await choices.evaluateAll((items) => items.map((item) => item.clientHeight));
      expect(heights[0]).toBe(heights[1]);
    } finally {
      await mobile.close();
    }
  } finally {
    await admin.close();
    await api.delete('users', user.id as string);
  }
});

test('replacing, pausing and removing the service keep the live connection until confirmed', async ({ page }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'Only change settings on the isolated test server.');
  await page.goto('/');
  const headers = await authorization(page);
  const path = '/api/ask-melody/settings';
  const settings = async () => (await page.request.get(path, { headers })).json();
  const provider = createServer((req, res) => {
    res.setHeader('content-type', 'application/json');
    if (req.method === 'GET') {
      res.end(JSON.stringify({ data: [{ id: 'local' }] }));
    } else if (req.headers.authorization === 'Bearer replacement-key') {
      const content = JSON.stringify({ blocks: [{ type: 'Text', props: { text: 'Bill Evans and Nina Simone.' } }] });
      res.end(JSON.stringify({ choices: [{ message: { content } }] }));
    } else {
      res.writeHead(401).end();
    }
  });
  provider.listen(0, '127.0.0.1');
  await once(provider, 'listening');
  const endpoint = `http://127.0.0.1:${(provider.address() as AddressInfo).port}/v1`;
  try {
    const original = { enabled: true, baseUrl: 'https://openrouter.ai/api/v1', model: 'openrouter/auto' };
    await page.request.put(path, { headers, data: { ...original, apiKey: 'original-key' } });
    await page.goto('/admin/settings');
    const edit = page.getByRole('button', { name: 'Edit Ask Melody' });
    const form = page.getByRole('dialog', { name: 'Configure Ask Melody' });
    const action = (name: string) => page.getByRole('button', { name, exact: true }).click();
    await expect(page.getByText('OpenRouter · Automatic selection')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Service actions' })).toBeHidden();
    await edit.click();
    const service = form.getByRole('combobox', { name: 'Service', exact: true });
    await expect(service).toHaveText('OpenRouter');
    await service.click();
    await page.getByRole('option', { name: 'Custom server' }).click();
    await expect(form.getByLabel('API base URL')).toHaveValue('');
    await expect(form.getByLabel('Model name')).toHaveValue('');
    await form.getByLabel('API base URL').fill(endpoint);
    await form.getByLabel('Model name').click();
    await page.getByRole('option', { name: 'local', exact: true }).click();
    const save = form.getByRole('button', { name: 'Save', exact: true });
    const check = form.getByRole('button', { name: 'Test connection' });
    await expect(save).toBeDisabled();
    await check.click();
    await expect(form.getByRole('alert')).toContainText('No compatible response');
    expect(await settings()).toEqual({ ...original, hasKey: true });
    await form.getByLabel('API key (optional)').fill('replacement-key');
    await check.click();
    await expect(save).toBeEnabled();
    expect(await settings()).toEqual({ ...original, hasKey: true });
    await service.click();
    await page.getByRole('option', { name: 'OpenRouter' }).click();
    await expect(form.getByLabel('Model name')).toHaveValue('openrouter/auto');
    await expect(save).toBeDisabled();
    await service.click();
    await page.getByRole('option', { name: 'Custom server' }).click();
    await expect(form.getByLabel('API base URL')).toHaveValue(endpoint);
    await expect(form.getByLabel('Model name')).toHaveValue('local');
    await expect(save).toBeDisabled();
    await check.click();
    await save.click();
    await expect(page.getByText('Custom server · local')).toBeVisible();

    await edit.click();
    await expect(service).toHaveText('Custom server');
    await service.click();
    await page.getByRole('option', { name: 'OpenRouter' }).click();
    await expect(form.getByRole('button', { name: 'Connect OpenRouter' })).toBeVisible();
    await form.getByRole('button', { name: 'Cancel' }).click();
    for (const [label, enabled] of [
      ['Disable Ask Melody', false],
      ['Re-enable Ask Melody', true],
    ] as const) {
      await action(label);
      await page.getByRole('dialog').getByRole('button', { name: label, exact: true }).click();
      await expect(page.getByText(enabled ? 'Enabled' : 'Disabled', { exact: true })).toBeVisible();
      expect(await settings()).toEqual({ enabled, baseUrl: endpoint, model: 'local', hasKey: true, nativeTools: false });
    }

    await edit.click();
    await check.click();
    await expect(form.getByText('Connected. Melody will use JSON compatibility mode.')).toBeVisible();
    await form.getByRole('button', { name: 'Cancel' }).click();
    await action('Delete configuration');
    const confirmation = page.getByRole('dialog', { name: 'Delete the Ask Melody configuration?' });
    await confirmation.getByRole('button', { name: 'Cancel' }).click();
    expect((await settings()).enabled).toBe(true);
    await action('Delete configuration');
    await confirmation.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(page.getByText('Configure', { exact: true })).toBeVisible();
    expect(await settings()).toEqual({ enabled: false, baseUrl: '', model: '', hasKey: false });
  } finally {
    provider.closeAllConnections();
    provider.close();
  }
});

test('Ask Melody waits for Retry-After seconds or dates and retries immediately without a delay', async ({ page }) => {
  const start = Math.floor(Date.now() / 1000) * 1000 + 60_000;
  await page.clock.install({ time: new Date(start - 60_000) });
  let retryAfter: string | undefined = '2';
  await page.route('**/api/ask-melody', (route) => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ json: { configured: true, revision: 'rate-limit' } });
    }
    return route.fulfill({ status: 429, headers: retryAfter ? { 'Retry-After': retryAfter } : undefined, json: { message: 'Busy' } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: 'Ask Melody', exact: true }).click();
  const chat = page.getByRole('dialog', { name: 'Ask Melody', exact: true });
  await chat.getByRole('button', { name: 'I agree' }).click();
  const discover = chat.getByRole('button', { name: 'Help me discover new artists' });
  const retry = chat.getByRole('button', { name: 'Try again' });
  await expect(discover).toBeVisible();
  await page.clock.pauseAt(new Date(start));
  await discover.click();
  await expect(chat.getByRole('alert')).toContainText('Ask Melody is busy');
  await expect(retry).toBeDisabled();
  await page.clock.fastForward(1999);
  await expect(retry).toBeDisabled();
  await page.clock.fastForward(1);
  await expect(retry).toBeEnabled();

  retryAfter = new Date(start + 5000).toUTCString();
  await retry.click();
  await expect(retry).toBeDisabled();
  await expect(chat.getByRole('textbox')).toBeEditable();
  await page.clock.fastForward(2999);
  await expect(retry).toBeDisabled();
  await page.clock.fastForward(1);
  await expect(retry).toBeEnabled();

  retryAfter = '60';
  await retry.click();
  await expect(retry).toBeDisabled();
  await chat.getByRole('button', { name: 'New conversation' }).click();
  retryAfter = undefined;
  await discover.click();
  await expect(chat.getByRole('alert')).toContainText('Ask Melody is busy');
  await expect(retry).toBeEnabled();
});

test('only administrators configure Ask Melody, and each listener consents before the first library search', async ({ page, browser, baseURL, library }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'Only change settings on the isolated test server.');
  test.setTimeout(60_000);
  const api = new AdminApi(baseURL as string);
  await api.signIn();
  const email = `ask-${crypto.randomUUID()}@melody.test`;
  const password = 'listener-e2e-password';
  const user = await api.create('users', { email, password, passwordConfirm: password, name: 'Listener' });
  const listener = await browser.newPage({ baseURL, storageState: { cookies: [], origins: [] } });
  await page.goto('/');
  const headers = await authorization(page);
  const calls: string[][] = [];
  const replies: (string | undefined)[] = [];
  let instructions = '';
  const searchEnabled: boolean[] = [];
  const mobile = fr.AskMelody;
  const tonight = mobile.mix;
  const provider = createServer(async (req, res) => {
    if (req.headers.authorization !== 'Bearer test-key') {
      res.writeHead(401).end();
      return;
    }
    res.setHeader('content-type', 'application/json');
    if (req.method === 'GET' && req.url === '/v1/models') {
      res.end(JSON.stringify({ data: [{ id: 'local-model' }, { id: 'another-model' }] }));
      return;
    }
    let body = '';
    for await (const chunk of req) {
      body += chunk;
    }
    const request = JSON.parse(body);
    if (request.model !== 'local-model') {
      res.writeHead(404).end();
      return;
    }
    const history: { role: string; content: string }[] = request.messages;
    const messages = history.filter((message) => message.role === 'user').map((message) => message.content);
    const probe = messages[0] === 'Recommend two jazz artists for a quiet evening.';
    if (!probe) {
      calls.push(messages);
      instructions = history[0].content;
      replies.push(history.find((message) => message.role === 'assistant')?.content);
      expect(request.tools).toBeUndefined();
      searchEnabled.push(JSON.stringify(request.response_format).includes('searchLibrary'));
    }
    const last = messages.at(-1);
    if (last === tonight || last === 'Find my Stellar album') {
      res.end(JSON.stringify({ choices: [{ message: { content: JSON.stringify({ searchLibrary: { album: 'Stellar' } }) } }] }));
      return;
    }
    if (last?.startsWith('{') && JSON.parse(last).question === tonight) {
      const album = JSON.parse(last).searches[0].tracks[0].album;
      const content = JSON.stringify({
        blocks: [
          { type: 'Playlist', props: { title: 'Evening mix', album } },
          { type: 'Text', props: { text: 'Here is my pick for tonight.' } },
        ],
      });
      res.end(JSON.stringify({ choices: [{ message: { content } }] }));
      return;
    }
    if (last?.startsWith('{') && JSON.parse(last).searches.length === 1) {
      res.end(JSON.stringify({ choices: [{ message: { content: JSON.stringify({ searchLibrary: { artist: 'Couple N', query: 'Magica' } }) } }] }));
      return;
    }
    const blocks = probe ? [{ type: 'Artists', props: { names: ['Bill Evans', 'Nina Simone'] } }] : reply(messages[messages.length - 1]);
    const content = JSON.stringify(messages.at(-1) === 'Find Magica' ? blocks[0] : { blocks });
    res.end(JSON.stringify({ choices: [{ message: { content } }] }));
  });
  provider.listen(0, '127.0.0.1');
  await once(provider, 'listening');
  const endpoint = `http://127.0.0.1:${(provider.address() as AddressInfo).port}/v1`;
  try {
    await api.update('users', user.id as string, { onboardingDone: true, verified: true, preferences: { seen: { askMelody: false } } });
    await listener.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));
    await listener.goto('/login');
    await listener.getByLabel('Email').fill(email);
    await listener.getByLabel('Password', { exact: true }).fill(password);
    const disabled = listener.waitForResponse('**/api/ask-melody');
    await listener.getByRole('button', { name: 'Sign in' }).click();
    expect((await (await disabled).json()).configured).toBe(false);
    await expect(listener.getByRole('button', { name: /Ask Melody/ })).toHaveCount(0);

    const configure = page.getByRole('button', { name: 'Configure Ask Melody' });
    await expect(configure).toBeVisible();
    await page.keyboard.press('Control+i');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await configure.click();
    const form = page.getByRole('dialog', { name: 'Configure Ask Melody' });
    const save = form.getByRole('button', { name: 'Save', exact: true });
    const check = form.getByRole('button', { name: 'Test connection' });
    const model = form.getByRole('combobox', { name: 'Model name' });
    const success = form.getByText('Connected. Melody will use JSON compatibility mode.');
    await expect(form).toBeHidden();
    const custom = page.getByRole('menuitem', { name: /Custom server/ });
    const router = page.getByRole('menuitem', { name: /OpenRouter/ });
    await expect(router).toBeVisible();
    await custom.click();
    await expect(form.getByRole('button', { name: 'Show or hide models' })).toBeDisabled();
    await form.getByLabel('API base URL').fill(endpoint);
    await expect(save).toBeDisabled();
    await expect(check).toBeDisabled();
    await model.click();
    await expect(page.getByText(/Model list unavailable/)).toBeVisible();
    await model.fill('unlisted-model');
    await expect(check).toBeEnabled();
    await form.getByLabel('API key (optional)').fill('test-key');
    await model.click();
    await expect(page.getByRole('option', { name: 'another-model' })).toBeVisible();
    await model.fill('LOCAL');
    await expect(page.getByRole('option', { name: 'another-model' })).toHaveCount(0);
    await expect(page.getByRole('option', { name: 'local-model' })).toBeVisible();
    await model.press('ArrowDown');
    await model.press('Enter');
    await expect(model).toHaveValue('local-model');
    await expect(model).toHaveAttribute('aria-expanded', 'false');
    await check.click();
    await expect(success).toBeVisible();
    expect((await (await page.request.get('/api/ask-melody', { headers })).json()).configured).toBe(false);
    await model.fill('unknown');
    await expect(form.getByText(/No matching model/)).toBeVisible();
    await model.press('Enter');
    await expect(model).toHaveValue('unknown');
    await expect(success).toHaveCount(0);
    await check.click();
    await expect(form.getByRole('alert')).toContainText('No compatible response');
    await model.fill('local-model');
    await model.press('Enter');
    await expect(form.getByRole('alert')).toHaveCount(0);
    await check.click();
    await expect(success).toBeVisible();
    await save.click();
    await expect(form).toBeHidden();
    const status = await listener.request.get('/api/ask-melody', { headers: await authorization(listener) });
    const { revision } = await status.json();
    await listener.evaluate(
      ({ key, revision }) => {
        localStorage.setItem(key, revision);
        localStorage.setItem(`${key}:library-search`, revision);
      },
      { key: `melody-manager-ask:v2:${baseURL}/api:${user.id}`, revision },
    );
    await listener.reload();
    const open = listener.getByRole('button', { name: 'Ask Melody', exact: true });
    await expect(open).toHaveAttribute('title', /Ask Melody \((Ctrl\+I|⌘I)\)/);
    await expect(open).toHaveAccessibleDescription('New');
    const chat = listener.getByRole('dialog', { name: 'Ask Melody', exact: true });
    await listener.keyboard.press('Control+Alt+i');
    await expect(chat).toHaveCount(0);
    await listener.keyboard.press('Control+i');
    await expect(chat).toBeVisible();
    const input = chat.getByRole('textbox');
    const consent = chat.getByRole('button', { name: 'I agree' });
    const discover = chat.getByRole('button', { name: 'Help me discover new artists' });
    await expect(chat).not.toContainText('local-model');
    await expect(chat.getByText(/AI service.*external.*recent messages.*searchable sources/)).toBeVisible();
    await expect(chat.getByText(/search your library.*matching tracks.*audio files, ratings and listening history/)).toBeVisible();
    await expect(chat).not.toContainText('127.0.0.1');
    await expect(input).toHaveCount(0);
    await expect(discover).toHaveCount(0);
    await chat.getByRole('button', { name: 'Not now' }).click();
    await expect(chat).toBeHidden();
    await expect(open).not.toHaveAccessibleDescription('New');
    await open.click();
    await consent.click();
    await expect(discover).toBeVisible();
    expect(calls).toEqual([]);
    await listener.route('**/api/ask-melody', (route) => route.fulfill({ status: 502, json: { message: 'Unavailable' } }), { times: 1 });
    await listener.route('**/api/ask-melody', (route) => route.fulfill({ status: 429, json: { message: 'Busy' } }), { times: 1 });
    await discover.click();
    await expect(chat.getByRole('alert')).toContainText('Ask Melody is busy');
    await chat.getByRole('button', { name: 'Try again' }).click();
    await expect(chat.getByRole('alert')).toContainText('Couldn’t get a usable answer');
    await chat.getByRole('button', { name: 'Try again' }).click();
    await expect(chat.locator(`a[href="/artists/${library.artists['Couple N']}"]`)).toBeVisible();
    await expect(chat.getByRole('link', { name: /New Artist/ })).toHaveAttribute('href', /\/search\?q=New/);
    expect(calls).toEqual([['Help me discover new artists']]);
    expect(searchEnabled).toEqual([true]);
    const ask = async (prompt: string) => {
      await input.fill(prompt);
      await input.press('Enter');
      await expect(input).toBeEditable();
    };
    await ask('Play my most played track on Stellar');
    await expect(chat.getByText('No plays found for available tracks matching these filters.')).toBeVisible();
    await expect(chat.getByRole('button', { name: /^Play / })).toHaveCount(0);
    await ask('Like the current track');
    expect(JSON.parse(replies.at(-1) as string)).toEqual({ blocks: [{ type: 'Tracks', props: { album: 'Stellar', order: 'popular', limit: 1 } }] });
    await expect(chat.getByText('There was no current track when you asked.')).toBeVisible();
    await ask('Albums');
    await expect(chat.locator(`a[href="/albums/${library.albums.Stellar}"]`)).toBeVisible();
    await ask('What is tempo?');
    await expect(chat.getByText('The speed of the music.')).toBeVisible();
    await ask('Find Magica');
    await chat.getByRole('button', { name: 'Play Stella Magica' }).click();
    await chat.getByRole('button', { name: 'Pause Stella Magica' }).click();
    await ask('Mix');
    await expect(chat.getByRole('region', { name: 'Recent picks' }).getByText('Stella Magica')).toBeVisible();
    await ask('My stats');
    const stats = chat.getByRole('region', { name: 'Your listening statistics' });
    await expect(stats.getByText('Couple N')).toBeVisible();
    const overview = chat.getByText('Here is your listening overview.');
    expect(await overview.evaluate((node) => node.getBoundingClientRect().bottom)).toBeLessThanOrEqual(await stats.evaluate((node) => node.getBoundingClientRect().top));
    expect(calls.at(-1)).toEqual(['Albums', 'What is tempo?', 'Find Magica', 'Mix', 'My stats']);
    await expect(chat.getByRole('link', { name: /New Artist/ })).toBeVisible();
    await ask('That ranking surprises me!');
    await expect(chat.getByText('Who did you expect to see first?')).toBeVisible();
    await expect(chat.getByRole('region', { name: 'Your listening statistics' })).toHaveCount(1);
    expect(calls.at(-1)).toEqual(['What is tempo?', 'Find Magica', 'Mix', 'My stats', 'That ranking surprises me!']);
    expect(JSON.parse(replies.at(-1) as string)).toEqual({
      blocks: [
        { type: 'Text', props: { text: 'Here is your listening overview.' } },
        { type: 'Stats', props: { focus: 'overview' } },
      ],
    });
    const log = chat.getByRole('log');
    await expect(log).toHaveCSS('scrollbar-width', 'none');
    await log.focus();
    await listener.keyboard.press('Home');
    await expect.poll(() => log.evaluate((node) => node.scrollTop)).toBe(0);
    await listener.keyboard.press('End');
    await expect.poll(() => log.evaluate((node) => node.scrollTop)).toBeGreaterThan(0);
    await input.fill('And the second one?');
    await chat.getByRole('link', { name: 'View all stats' }).click();
    await expect(chat).toBeHidden();
    await expect(listener).toHaveURL(/\/stats\/?$/);
    await expect(listener.getByText('Total plays')).toBeVisible();
    await open.click();
    await expect(input).toHaveValue('And the second one?');
    await expect(chat.getByText('My stats', { exact: true })).toBeVisible();
    await input.press('Enter');
    await expect(chat.getByText('The speed of the music.')).toHaveCount(2);
    expect(calls.at(-1)).toEqual(['Find Magica', 'Mix', 'My stats', 'That ranking surprises me!', 'And the second one?']);
    expect(JSON.parse(replies.at(-1) as string)).toEqual({ blocks: [{ type: 'Text', props: { text: 'Who did you expect to see first?' } }] });
    await ask('What is tempo?');
    await expect(chat.getByText('The speed of the music.')).toHaveCount(3);
    expect(searchEnabled.at(-1)).toBe(true);
    await expect(chat.getByText(/Searched library/)).toHaveCount(0);
    expect(calls.at(-1)?.at(-1)).toBe('What is tempo?');
    await ask('Find my Stellar album');
    await expect(chat.getByText('The speed of the music.')).toHaveCount(4);
    await expect(chat.getByText('Searched library · Stellar · 2 matches', { exact: true })).toBeVisible();
    await expect(chat.getByText('Searched library · Magica · Couple N · 1 match', { exact: true })).toBeVisible();
    await expect(chat.getByText('The speed of the music.').last()).toBeInViewport({ ratio: 1 });
    expect(calls.at(-3)?.at(-1)).toBe('Find my Stellar album');
    const shared = JSON.parse(calls.at(-1)?.at(-1) as string);
    expect(shared.question).toBe('Find my Stellar album');
    expect(shared.searches[0].total).toBe(2);
    expect(shared.searches[1]).toEqual({
      search: { artist: 'Couple N', query: 'Magica' },
      total: 1,
      tracks: [expect.objectContaining({ title: 'Stella Magica', album: 'Stellar', artists: 'Couple N' })],
    });
    await input.fill('Keep this draft');
    await input.press('Control+i');
    await expect(chat).toBeHidden();
    await listener.keyboard.press('Meta+i');
    await expect(input).toHaveValue('Keep this draft');
    await listener.keyboard.insertText('!');
    await expect(input).toHaveValue('Keep this draft!');
    await input.press('Backspace');
    const searchDialog = listener.getByRole('dialog', { name: 'Search', exact: true });
    await listener.keyboard.press('Control+k');
    await expect(searchDialog).toBeVisible();
    await expect(chat).toBeHidden();
    await listener.keyboard.press('Control+i');
    await expect(searchDialog).toBeHidden();
    await expect(input).toHaveValue('Keep this draft');
    await listener.route('**/api/ask-melody', (route) => route.abort('failed'), { times: 1 });
    await listener.locator('body').dispatchEvent('focus', { bubbles: true });
    const statusWarning = chat.getByRole('alert').filter({ hasText: 'Couldn’t check whether Ask Melody is available.' });
    await expect(statusWarning).toBeVisible();
    await expect(input).toHaveValue('Keep this draft');
    await expect(chat.getByText('Find my Stellar album', { exact: true })).toBeVisible();
    await statusWarning.getByRole('button', { name: 'Try again' }).click();
    await expect(statusWarning).toHaveCount(0);
    await expect(input).toHaveValue('Keep this draft');
    await expect(chat.getByText(/Searched library/)).toHaveCount(2);
    for (const close of [() => listener.keyboard.press('Escape'), () => chat.getByRole('button', { name: 'Close', exact: true }).click(), () => listener.mouse.click(10, 10)]) {
      await close();
      await expect(chat).toBeHidden();
      await open.click();
      await expect(input).toHaveValue('Keep this draft');
      await expect(chat.getByText(/Searched library/)).toHaveCount(2);
      await expect(chat.getByText('Find my Stellar album', { exact: true })).toBeVisible();
    }
    await input.press('Control+a');
    await input.press('Escape');
    await expect(chat).toBeHidden();
    await open.click();
    await expect(input).toBeFocused();
    await listener.keyboard.insertText(' for later');
    await expect(input).toHaveValue('Keep this draft for later');
    await chat.getByRole('button', { name: 'New conversation' }).click();
    await expect(input).toHaveValue('');
    await expect(chat.getByText(/Searched library/)).toHaveCount(0);
    await ask('What is tempo?');
    expect(searchEnabled.at(-1)).toBe(true);
    await ask('Find Summer');
    const magica = (await playerState(listener)).track;
    const rating = () => api.first('track_ratings', `user = "${user.id}"`);
    await listener.route(
      '**/api/ask-melody',
      async (route) => {
        await chat.getByRole('button', { name: 'Play Thank You Summer' }).click();
        await chat.getByRole('button', { name: 'Pause Thank You Summer' }).click();
        await route.continue();
      },
      { times: 1 },
    );
    const submitted = listener.waitForRequest((request) => request.method() === 'POST' && request.url().endsWith('/api/ask-melody'));
    await ask('Like the current track');
    expect((await submitted).postDataJSON()).toEqual({ client: 'web', revision, context: expect.any(String), prompt: 'Like the current track' });
    const like = chat.getByRole('button', { name: 'Like Stella Magica · Couple N' });
    await expect(like).toBeEnabled();
    expect(await rating()).toBeUndefined();
    await like.click();
    await expect.poll(rating).toMatchObject({ track: magica, value: 'like' });
    await expect(like).toBeDisabled();
    await ask('Resume the current track');
    const resume = chat.getByRole('button', { name: 'Resume · Thank You Summer · Couple N' });
    await expect(resume).toBeEnabled();
    await ask('Pause playback');
    await expect(chat.getByRole('button', { name: 'Pause · Thank You Summer · Couple N' })).toBeDisabled();
    await ask('Find Magica');
    await chat.getByRole('button', { name: 'Play Stella Magica' }).click();
    const pauseCurrent = chat.getByRole('button', { name: 'Pause · Stella Magica · Couple N' });
    const resumeCurrent = chat.getByRole('button', { name: 'Resume · Stella Magica · Couple N' });
    await expect(resumeCurrent).toBeDisabled();
    await pauseCurrent.click();
    await expect.poll(async () => (await playerState(listener)).playing).toBe(false);
    await resumeCurrent.click();
    await expect.poll(async () => (await playerState(listener)).playing).toBe(true);
    await pauseCurrent.click();
    await expect(resumeCurrent).toBeEnabled();
    await ask('Clear the current rating');
    const clearRating = chat.getByRole('button', { name: 'Clear rating for Stella Magica · Couple N' });
    await clearRating.click();
    await expect.poll(rating).toBeUndefined();
    await expect(clearRating).toBeDisabled();
    await expect(like).toBeEnabled();
    await chat.getByRole('button', { name: 'New conversation' }).click();
    for (const draft of ['', 'Not sent']) {
      await input.fill(draft);
      await listener.keyboard.press('Escape');
      await expect(chat).toBeHidden();
      await open.click();
      await expect(input).toHaveValue(draft);
      await listener.keyboard.insertText(' yet');
      await expect(input).toHaveValue(`${draft} yet`);
    }
    await listener.reload();
    await open.click();
    await expect(discover).toBeVisible();
    await expect(input).toHaveValue('');
    await ask('What is tempo?');
    await input.fill('Keep this draft');
    const withdraw = chat.getByRole('button', { name: 'Withdraw consent' });
    const confirmation = listener.getByRole('alertdialog', { name: 'Withdraw consent for Ask Melody?' });
    await withdraw.click();
    const cancel = confirmation.getByRole('button', { name: 'Cancel' });
    await expect(cancel).toBeFocused();
    await cancel.click();
    await expect(confirmation).toBeHidden();
    await expect(input).toHaveValue('Keep this draft');
    await expect(chat.getByText('The speed of the music.')).toBeVisible();
    await listener.setViewportSize({ width: 390, height: 850 });
    await withdraw.click();
    await confirmation.getByRole('button', { name: 'Withdraw consent' }).click();
    await expect(confirmation).toBeHidden();
    await expect(chat).toBeHidden();
    await listener.setViewportSize({ width: 568, height: 320 });
    await open.click();
    await expect(consent).toBeVisible();
    await expect(input).toHaveCount(0);
    await expect(discover).toHaveCount(0);
    await expect(chat.getByText(/audio files, ratings and listening history/)).toBeInViewport({ ratio: 1 });
    await expect(consent).toBeInViewport({ ratio: 1 });
    await consent.click();
    await listener.setViewportSize({ width: 390, height: 850 });
    await expect(input).toHaveValue('');
    await expect(chat.getByText('The speed of the music.')).toHaveCount(0);
    await expect(chat.getByRole('heading', { name: 'What shall we listen to today?' })).toBeVisible();
    await expect(chat).toHaveCSS('width', '390px');
    await ask('What is tempo?');
    await expect(chat.getByText('The speed of the music.')).toBeVisible();
    expect(calls.at(-1)).toEqual(['What is tempo?']);
    expect(searchEnabled.at(-1)).toBe(true);
    await chat.getByRole('button', { name: 'New conversation' }).click();
    await expect(discover).toBeVisible();
    await expect(chat.getByText('The speed of the music.')).toHaveCount(0);
    await ask('Make me a playlist');
    await expect(chat.getByText('What mood would you like, or should I surprise you?')).toBeVisible();
    await expect(chat.getByRole('region')).toHaveCount(0);
    await ask('Surprise me');
    await expect(chat.getByRole('region', { name: 'Midnight shuffle' }).getByText('Stella Magica')).toBeVisible();
    await expect(chat.getByRole('region', { name: 'Midnight shuffle' }).getByText('Shuffled by Melody Manager')).toBeVisible();
    expect(searchEnabled.at(-1)).toBe(true);
    await ask('Only songs by a missing artist');
    const empty = chat.getByRole('region', { name: 'Deep cuts' });
    await expect(empty.getByText('Filters: Missing Artist', { exact: true })).toBeVisible();
    await empty.getByRole('button', { name: 'Try without filters' }).click();
    await expect(empty.getByText('Stella Magica')).toBeVisible();
    expect(calls.at(-1)?.at(-1)).toBe('Only songs by a missing artist');
    const searches: unknown[] = [];
    const imports: unknown[] = [];
    const origin = 'https://www.youtube.com/watch?v=fixture01';
    const previews: unknown[] = [];
    await listener.route('**/api/tracks/preview', (route) => {
      previews.push(route.request().postDataJSON());
      if (previews.length === 1) {
        return route.fulfill({ status: 502, json: { message: 'Unavailable.' } });
      }
      return route.fulfill({
        json: {
          tracks: [
            { title: 'Opening', duration: 90, metadata: { startTime: 0, endTime: 90 } },
            { title: 'After dark', duration: 140, metadata: { startTime: 90, endTime: 230 } },
          ],
        },
      });
    });
    const soundcloud = { type: 'track', provider: 'soundcloud', title: 'Sunset Drive', origin: 'https://soundcloud.com/fixture/sunset' };
    const bandcamp = { type: 'track', provider: 'bandcamp', title: 'First Light', origin: 'https://fixture.bandcamp.com/track/light' };
    await listener.route('**/api/search', async (route) => {
      const request = route.request().postDataJSON();
      searches.push(request);
      if (request.query === 'jazz') {
        if (request.source === 'bandcamp') {
          const album = request.type === 'album';
          const result = { type: request.type, provider: 'bandcamp', name: album ? 'Midnight Studio' : 'Night Quartet', origin: album ? 'https://fixture.bandcamp.com/album/studio' : 'https://fixture.bandcamp.com' };
          return route.fulfill({ json: { results: [result], providerErrors: [] } });
        }
        if (request.source === 'spotify') {
          return route.fulfill({ json: { results: [{ type: 'playlist', provider: 'spotify', name: 'Jazz picks', origin: 'https://open.spotify.com/playlist/fixture' }], providerErrors: [] } });
        }
        return route.fulfill({ json: { results: [soundcloud], providerErrors: [] } });
      }
      const results = [
        { type: 'track', provider: 'youtube', title: 'Quiet Horizon', artist: 'Evening Lights', origin, duration: 230 },
        { type: 'track', provider: 'youtube', title: 'Old Favorite', origin: 'https://www.youtube.com/watch?v=fixture02', libraryStatus: { isInLibrary: true } },
      ];
      await route.fulfill({ json: { results, providerErrors: [] } });
    });
    await listener.route('**/api/tracks/add', (route) => {
      imports.push(route.request().postDataJSON());
      return route.fulfill({ status: 202, json: { taskId: 'test-import' } });
    });
    await ask('Find new music on YouTube');
    const youtube = chat.getByRole('region', { name: 'YouTube · Tracks · instrumental jazz' });
    await expect(youtube.getByText('Search · YouTube · Tracks · instrumental jazz', { exact: true })).toBeVisible();
    expect(instructions).not.toContain('id: youtube');
    await expect(youtube.getByRole('link', { name: 'Manage sources' })).toHaveAttribute('href', '/sources');
    expect(searches).toEqual([]);
    await youtube.getByRole('button', { name: 'Try again' }).click();
    await expect(youtube.getByText('Search · YouTube · Tracks · instrumental jazz · 2 matches', { exact: true })).toBeVisible();
    await expect(youtube.getByText('Quiet Horizon')).toBeVisible();
    const search = { type: 'track', source: 'youtube', query: 'instrumental jazz' };
    expect(searches).toEqual([search]);
    expect(imports).toEqual([]);
    const add = youtube.getByRole('button', { name: 'Add to library' });
    await expect(add.last()).toBeInViewport({ ratio: 1 });
    await expect(add.last()).toBeDisabled();
    const preview = youtube.getByRole('button', { name: 'Preview the tracks of "Quiet Horizon"' });
    await expect(preview).toHaveAttribute('aria-expanded', 'false');
    expect(previews).toEqual([]);
    await preview.press('Enter');
    await expect(youtube.getByText('This video is no longer available')).toBeVisible();
    await youtube.getByRole('button', { name: 'Try again' }).press('Enter');
    const segments = youtube.getByRole('list', { name: 'Tracks of "Quiet Horizon"' });
    await expect(segments.getByRole('listitem')).toHaveCount(2);
    await expect(segments.getByText('After dark')).toBeVisible();
    await expect(segments.getByText('1:30 – 3:50')).toBeInViewport({ ratio: 1 });
    await expect(preview).toBeInViewport({ ratio: 1 });
    await preview.press('Enter');
    await expect(segments).toHaveCount(0);
    await preview.click();
    await expect(segments).toBeVisible();
    expect(previews).toEqual([{ url: origin }, { url: origin }]);
    expect(imports).toEqual([]);
    await preview.click();
    await add.first().click();
    await expect(add.first()).toBeDisabled();
    await expect.poll(() => imports).toEqual([{ url: origin }]);
    await listener.keyboard.press('Escape');
    await open.click();
    await expect(youtube.getByText('Quiet Horizon')).toBeVisible();
    await expect(add.first()).toBeDisabled();
    expect(searches).toEqual([search]);
    await ask('Find ambient music on YouTube instead');
    const ambient = chat.getByRole('region', { name: 'YouTube · Tracks · ambient music' });
    await ambient.getByRole('button', { name: 'Try again' }).click();
    await expect(ambient.getByText('Quiet Horizon')).toBeVisible();
    await expect(ambient.getByRole('button', { name: 'Add to library' }).first()).toBeDisabled();
    expect(searches).toEqual([search, { ...search, query: 'ambient music' }]);
    expect(imports).toEqual([{ url: origin }]);
    await listener.route(
      '**/api/ask-melody',
      async (route) => {
        const response = await route.fetch();
        const json = await response.json();
        expect(json.blocks).toEqual([{ type: 'ExternalSearch', props: { query: 'jazz', results: [] } }]);
        json.blocks[0].props.results = [{ type: 'track', provider: 'youtube', title: 'Quiet Horizon', origin, duration: 230 }, soundcloud, bandcamp];
        await route.fulfill({ response, json });
      },
      { times: 1 },
    );
    await ask('Find me some jazz');
    const all = chat.getByRole('region', { name: 'All sources · Tracks · jazz' });
    const badges = all.getByRole('img', { name: /YouTube|SoundCloud|Bandcamp/ });
    await expect(badges).toHaveCount(3);
    await expect(all.getByRole('button', { name: /Preview the tracks/ })).toHaveCount(1);
    const columns = await badges.evaluateAll((items) => items.map((item) => item.getBoundingClientRect().left));
    expect(Math.max(...columns) - Math.min(...columns)).toBeLessThan(1);
    expect(searches).toHaveLength(2);
    expect(JSON.parse(replies.at(-1) as string)).toEqual({ blocks: [{ type: 'ExternalSearch', props: { query: 'ambient music', source: 'youtube' } }] });
    await ask('Only on SoundCloud');
    const scoped = chat.getByRole('region', { name: 'SoundCloud · Tracks · jazz' });
    await scoped.getByRole('button', { name: 'Try again' }).click();
    expect(JSON.parse(replies.at(-1) as string)).toEqual({ blocks: [{ type: 'ExternalSearch', props: { query: 'jazz' } }] });
    await expect(scoped.getByText('Sunset Drive')).toBeVisible();
    await expect(scoped.getByRole('button', { name: /Preview the tracks/ })).toHaveCount(0);
    const marks = scoped.getByRole('img', { name: 'SoundCloud' }).or(scoped.getByRole('button'));
    await expect(marks).toHaveCount(3);
    const centers = await marks.evaluateAll((elements) =>
      elements.map((element) => {
        const { top, height } = element.getBoundingClientRect();
        return top + height / 2;
      }),
    );
    expect(Math.max(...centers) - Math.min(...centers)).toBeLessThan(1);
    await expect(scoped.getByText('First Light')).toHaveCount(0);
    await expect(all.getByText('First Light')).toBeVisible();
    await ask('Find a jazz album on Bandcamp');
    const album = chat.getByRole('region', { name: 'Bandcamp · Albums · jazz' });
    await album.getByRole('button', { name: 'Try again' }).click();
    await expect(album.getByText('Midnight Studio')).toBeVisible();
    await expect(album.getByRole('button', { name: 'Add to library' })).toBeEnabled();
    await ask('Find a jazz artist on Bandcamp');
    const artist = chat.getByRole('region', { name: 'Bandcamp · Artists · jazz' });
    await artist.getByRole('button', { name: 'Try again' }).click();
    await expect(artist.getByText('Night Quartet')).toBeVisible();
    await expect(album.getByText('Midnight Studio')).toBeVisible();
    for (const type of ['soundcloud', 'bandcamp', 'spotify']) {
      await api.create('connections', { type, user: user.id, enabled: true, config: { token: 'private-connection-secret' } });
    }
    await ask('Look up a jazz playlist on Spotify');
    const playlist = chat.getByRole('region', { name: 'Spotify · Playlists · jazz' });
    await playlist.getByRole('button', { name: 'Try again' }).click();
    await expect(playlist.getByText('Jazz picks')).toBeVisible();
    await expect(playlist.getByRole('button', { name: 'Add to library' })).toHaveCount(0);
    expect(instructions).toContain('SoundCloud (id: soundcloud): track');
    expect(instructions).toContain('Bandcamp (id: bandcamp): track, album, artist');
    expect(instructions).not.toContain('id: spotify');
    expect(instructions).not.toContain('private-connection-secret');
    expect(searches.slice(2)).toEqual([
      { type: 'track', query: 'jazz', source: 'soundcloud' },
      { type: 'album', query: 'jazz', source: 'bandcamp' },
      { type: 'artist', query: 'jazz', source: 'bandcamp' },
      { type: 'playlist', query: 'jazz', source: 'spotify' },
    ]);
    expect(imports).toEqual([{ url: origin }]);
    const root = listener.locator('html');
    await ask('Switch to Vinyl in light mode with a cyan accent');
    const applyTheme = chat.getByRole('button', { name: 'Apply: Vinyl · Light · Cyan' });
    await expect(applyTheme).toBeVisible();
    expect(JSON.parse(replies.at(-1) as string)).toEqual({ blocks: [{ type: 'ExternalSearch', props: { query: 'jazz', source: 'spotify', kind: 'playlist' } }] });
    await expect(root).toHaveAttribute('data-skin', 'melody');
    await expect(root).toHaveClass(/\bdark\b/);
    await applyTheme.click();
    await expect(root).toHaveAttribute('data-skin', 'vinyl');
    await expect(root).toHaveAttribute('data-accent', 'cyan');
    await expect(root).toHaveClass(/\blight\b/);
    await expect(chat.getByRole('button', { name: 'Active: Vinyl · Light · Cyan' })).toBeDisabled();
    await ask('Change the theme');
    await chat.getByRole('button', { name: 'Studio', exact: true }).click();
    await chat.getByRole('button', { name: 'Dark', exact: true }).click();
    await expect(root).toHaveAttribute('data-skin', 'studio');
    await expect(root).toHaveClass(/\bdark\b/);
    await listener.keyboard.press('Escape');
    await open.click();
    await expect(applyTheme).toBeEnabled();
    await expect(root).toHaveAttribute('data-skin', 'studio');
    await expect(root).toHaveAttribute('data-accent', 'cyan');
    await expect(root).toHaveClass(/\bdark\b/);
    await chat.getByRole('button', { name: 'New conversation' }).click();
    await api.create('track_plays', { user: user.id, track: magica, completed: true });
    await ask('Play my most played track on Stellar');
    await expect(chat.getByRole('heading', { name: 'Your most played track · Stellar', exact: true })).toBeVisible();
    await chat.getByRole('button', { name: 'Play Stella Magica' }).click();
    await chat.getByRole('button', { name: 'Pause Stella Magica' }).click();
    await ask('What is tempo?');
    expect(JSON.parse(replies.at(-1) as string)).toEqual({ blocks: [{ type: 'Tracks', props: { album: 'Stellar', order: 'popular', limit: 1 } }] });
    await api.update('users', user.id as string, { preferences: { regional: { language: 'fr' } } });
    await listener.reload();
    await open.click();
    await input.fill('Unsent draft');
    await chat.getByRole('button', { name: tonight }).click();
    const matches = mobile.searchMatches_other.replace('{{count}}', '2');
    await expect(chat.getByText(`${mobile.searchedLibrary} · Stellar · ${matches}`, { exact: true })).toBeVisible();
    const mix = chat.getByRole('region', { name: 'Evening mix' });
    await expect(mix.getByText('Stella Magica')).toBeVisible();
    const intro = chat.getByText('Here is my pick for tonight.');
    expect(await intro.evaluate((node) => node.getBoundingClientRect().bottom)).toBeLessThanOrEqual(await mix.evaluate((node) => node.getBoundingClientRect().top));
    await expect(input).toHaveValue('Unsent draft');
    expect(calls.at(-2)).toEqual([tonight]);
    expect(searchEnabled.at(-2)).toBe(true);
    await listener.keyboard.press('Escape');
    await expect(chat).toBeHidden();
    await open.click();
    await expect(mix).toBeVisible();
    await expect(input).toHaveValue('Unsent draft');
    await ask('Thirty minutes by a missing artist');
    const duration = mobile.minutes.replace('{{minutes}}', '30');
    const filters = mobile.appliedFilters.replace('{{criteria}}', `Missing Artist · ${duration}`);
    await expect(chat.getByRole('region', { name: 'Short mix' }).getByText(filters, { exact: true })).toBeVisible();
    await listener.keyboard.press('Escape');

    await page.goto('/admin/settings');
    const edit = page.getByRole('button', { name: 'Edit Ask Melody' });
    await edit.click();
    await expect(page.getByRole('menu')).toHaveCount(0);
    await expect(form.getByLabel('API base URL')).toHaveValue(endpoint);
    await expect(form.getByLabel('API key (optional)')).toHaveValue('');
    await check.click();
    await expect(success).toBeVisible();
    await expect(save).toBeDisabled();
    await expect(model).toHaveValue('local-model');
    await model.click();
    await expect(page.getByRole('option', { name: 'another-model' })).toBeVisible();
    await model.press('Escape');
    await expect(model).toHaveAttribute('aria-expanded', 'false');
    await expect(model).toHaveValue('local-model');
    await form.getByRole('button', { name: 'Show or hide models' }).click();
    await page.getByRole('option', { name: 'another-model' }).click();
    await expect(success).toHaveCount(0);
    await save.click();
    await expect(form).toBeHidden();
    await listener.reload();
    await open.click();
    await expect(chat.getByRole('button', { name: mobile.enable })).toBeVisible();
    await expect(chat).not.toContainText('another-model');
    await expect(input).toHaveCount(0);
    const beforeDisconnect = calls.length;
    await page.getByRole('button', { name: 'Disable Ask Melody', exact: true }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Disable Ask Melody', exact: true }).click();
    await expect(form).toBeHidden();
    await expect(page.getByText('Custom server · another-model')).toBeVisible();
    await expect(page.getByText('Disabled', { exact: true })).toBeVisible();
    const disconnected = listener.waitForResponse('**/api/ask-melody');
    await listener.reload();
    expect((await (await disconnected).json()).configured).toBe(false);
    await expect(open).toHaveCount(0);
    await listener.keyboard.press('Control+i');
    await expect(chat).toHaveCount(0);
    expect(calls).toHaveLength(beforeDisconnect);
  } finally {
    provider.closeAllConnections();
    provider.close();
    await listener.close();
    await api.delete('users', user.id as string);
  }
});

function reply(prompt: string) {
  switch (prompt) {
    case 'Help me discover new artists':
      return [{ type: 'Artists', props: { names: ['Couple N', 'New Artist'] } }];
    case 'Albums':
      return [{ type: 'Albums', props: { artist: 'Couple N' } }];
    case 'Find Magica':
      return [{ type: 'Tracks', props: { track: 'Magica' } }];
    case 'Play my most played track on Stellar':
      return [{ type: 'Tracks', props: { album: 'Stellar', order: 'popular', limit: 1 } }];
    case 'Find Summer':
      return [{ type: 'Tracks', props: { track: 'Thank You Summer' } }];
    case 'Like the current track':
      return [{ type: 'Player', props: { action: 'like' } }];
    case 'Resume the current track':
      return [{ type: 'Player', props: { action: 'resume' } }];
    case 'Pause playback':
      return [{ type: 'Player', props: { action: 'pause' } }];
    case 'Clear the current rating':
      return [{ type: 'Player', props: { action: 'clearRating' } }];
    case 'Make me a playlist':
      return [{ type: 'Text', props: { text: 'What mood would you like, or should I surprise you?' } }];
    case 'Surprise me':
      return [{ type: 'Playlist', props: { title: 'Midnight shuffle', order: 'shuffle' } }];
    case 'Only songs by a missing artist':
      return [{ type: 'Playlist', props: { title: 'Deep cuts', artists: ['Missing Artist'] } }];
    case 'Thirty minutes by a missing artist':
      return [{ type: 'Playlist', props: { title: 'Short mix', artists: ['Missing Artist'], minutes: 30 } }];
    case 'Mix':
      return [{ type: 'Playlist', props: { title: 'Recent picks', fromYear: 2024 } }];
    case 'Find new music on YouTube':
      return [{ type: 'ExternalSearch', props: { query: 'instrumental jazz', source: 'youtube' } }];
    case 'Find ambient music on YouTube instead':
      return [{ type: 'ExternalSearch', props: { query: 'ambient music', source: 'youtube' } }];
    case 'Find me some jazz':
      return [{ type: 'ExternalSearch', props: { query: 'jazz' } }];
    case 'Only on SoundCloud':
      return [{ type: 'ExternalSearch', props: { query: 'jazz', source: 'soundcloud' } }];
    case 'Find a jazz album on Bandcamp':
      return [{ type: 'ExternalSearch', props: { query: 'jazz', source: 'bandcamp', kind: 'album' } }];
    case 'Find a jazz artist on Bandcamp':
      return [{ type: 'ExternalSearch', props: { query: 'jazz', source: 'bandcamp', kind: 'artist' } }];
    case 'Look up a jazz playlist on Spotify':
      return [{ type: 'ExternalSearch', props: { query: 'jazz', source: 'spotify', kind: 'playlist' } }];
    case 'Switch to Vinyl in light mode with a cyan accent':
      return [{ type: 'Theme', props: { theme: 'vinyl', mode: 'light', accent: 'cyan' } }];
    case 'Change the theme':
      return [{ type: 'Theme', props: { show: 'choices' } }];
    case 'That ranking surprises me!':
      return [{ type: 'Text', props: { text: 'Who did you expect to see first?' } }];
    case 'My stats':
      return [
        { type: 'Stats', props: { focus: 'overview' } },
        { type: 'Text', props: { text: 'Here is your listening overview.' } },
      ];
    default:
      return [{ type: 'Text', props: { text: 'The speed of the music.' } }];
  }
}
