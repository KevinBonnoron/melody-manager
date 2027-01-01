import { once } from 'node:events';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import fr from '../src/i18n/locales/fr.json' with { type: 'json' };
import { AdminApi } from './support/api';
import { authorization, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

test('only administrators configure Ask Melody, and each listener controls what leaves the library', async ({ page, browser, baseURL, library }) => {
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
      replies.push(history.find((message) => message.role === 'assistant')?.content);
      searchEnabled.push(JSON.stringify(request.response_format).includes('searchLibrary'));
    }
    const last = messages.at(-1);
    if ((last === 'Surprise me' || last === tonight) && JSON.stringify(request.response_format).includes('requestLibraryAccess')) {
      res.end(JSON.stringify({ choices: [{ message: { content: JSON.stringify({ requestLibraryAccess: true }) } }] }));
      return;
    }
    if (last === tonight && searchEnabled.at(-1)) {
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
    if (last === 'Find my Stellar album') {
      res.end(JSON.stringify({ choices: [{ message: { content: JSON.stringify({ searchLibrary: { album: 'Stellar' } }) } }] }));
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
    await api.update('users', user.id as string, { onboardingDone: true, verified: true });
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
    const browse = form.getByRole('button', { name: 'Browse' });
    const check = form.getByRole('button', { name: 'Test connection' });
    const model = form.getByLabel('Model name');
    const success = form.getByText('The model responded in the expected format.');
    await expect(browse).toBeDisabled();
    await form.getByLabel('API base URL').fill(endpoint);
    await expect(save).toBeDisabled();
    await expect(check).toBeDisabled();
    await browse.click();
    await expect(page.getByText(/Model list unavailable/)).toBeVisible();
    await page.keyboard.press('Escape');
    await form.getByLabel('API key (optional)').fill('test-key');
    await browse.click();
    await page.getByRole('combobox').fill('local');
    await page.getByRole('option', { name: 'local-model' }).click();
    await expect(model).toHaveValue('local-model');
    await check.click();
    await expect(success).toBeVisible();
    expect((await (await page.request.get('/api/ask-melody', { headers })).json()).configured).toBe(false);
    await model.fill('unknown');
    await expect(success).toHaveCount(0);
    await check.click();
    await expect(form.getByRole('alert')).toContainText('No compatible response');
    await model.fill('local-model');
    await expect(form.getByRole('alert')).toHaveCount(0);
    await save.click();
    await expect(form).toBeHidden();
    await listener.reload();
    const open = listener.getByRole('button', { name: 'Ask Melody', exact: true });
    await expect(open).toHaveAttribute('title', /Ask Melody \((Ctrl\+I|⌘I)\)/);
    const chat = listener.getByRole('dialog', { name: 'Ask Melody', exact: true });
    await listener.keyboard.press('Control+Alt+i');
    await expect(chat).toHaveCount(0);
    await listener.keyboard.press('Control+i');
    await expect(chat).toBeVisible();
    const input = chat.getByRole('textbox');
    const consent = chat.getByRole('button', { name: 'I agree' });
    const discover = chat.getByRole('button', { name: 'Help me discover new artists' });
    await expect(chat).not.toContainText('local-model');
    await expect(chat.getByText(/recent messages.*AI service/)).toBeVisible();
    await expect(chat).not.toContainText('127.0.0.1');
    await expect(input).toHaveCount(0);
    await expect(discover).toHaveCount(0);
    await chat.getByRole('button', { name: 'Not now' }).click();
    await expect(chat).toBeHidden();
    await open.click();
    await consent.click();
    await expect(discover).toBeVisible();
    const privateMode = chat.getByRole('button', { name: 'Library: off' });
    const temporaryMode = chat.getByRole('button', { name: 'Library: temporary access' });
    const alwaysMode = chat.getByRole('button', { name: 'Library: always' });
    await expect(privateMode).toBeVisible();
    expect(calls).toEqual([]);
    await listener.route('**/api/ask-melody', (route) => route.fulfill({ status: 502, json: { message: 'Unavailable' } }), { times: 1 });
    await discover.click();
    await chat.getByRole('button', { name: 'Try again' }).click();
    await expect(chat.locator(`a[href="/artists/${library.artists['Couple N']}"]`)).toBeVisible();
    await expect(chat.getByRole('link', { name: /New Artist/ })).toHaveAttribute('href', /\/search\?q=New/);
    expect(calls).toEqual([['Help me discover new artists']]);
    expect(searchEnabled).toEqual([false]);
    const continuePrivate = chat.getByRole('button', { name: 'No access' });
    const ask = async (prompt: string, decline = false) => {
      await input.fill(prompt);
      await input.press('Enter');
      if (decline) {
        await continuePrivate.click();
      }
      await expect(input).toBeEditable();
    };
    await ask('Albums');
    await expect(chat.locator(`a[href="/albums/${library.albums.Stellar}"]`)).toBeVisible();
    await ask('What is tempo?');
    await expect(chat.getByText('The speed of the music.')).toBeVisible();
    await ask('Find Magica');
    await chat.getByRole('button', { name: 'Play Stella Magica' }).click();
    await chat.getByRole('button', { name: 'Pause Stella Magica' }).click();
    await ask('Mix', true);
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
    await privateMode.click();
    await listener.getByRole('button', { name: 'This conversation' }).click();
    await expect(temporaryMode).toBeVisible();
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
    const searchDialog = listener.getByRole('dialog', { name: 'Search', exact: true });
    await listener.keyboard.press('Control+k');
    await expect(searchDialog).toBeVisible();
    await expect(chat).toBeHidden();
    await listener.keyboard.press('Control+i');
    await expect(searchDialog).toBeHidden();
    await expect(input).toHaveValue('Keep this draft');
    await expect(temporaryMode).toBeVisible();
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
      await expect(temporaryMode).toBeVisible();
      await expect(input).toHaveValue('Keep this draft');
      await expect(chat.getByText(/Searched library/)).toHaveCount(2);
      await expect(chat.getByText('Find my Stellar album', { exact: true })).toBeVisible();
    }
    await chat.getByRole('button', { name: 'New conversation' }).click();
    await expect(privateMode).toBeVisible();
    await expect(input).toHaveValue('');
    await expect(chat.getByText(/Searched library/)).toHaveCount(0);
    await ask('What is tempo?');
    expect(searchEnabled.at(-1)).toBe(false);
    await chat.getByRole('button', { name: 'New conversation' }).click();
    for (const draft of ['', 'Not sent']) {
      await input.fill(draft);
      await privateMode.click();
      await listener.getByRole('button', { name: 'This conversation' }).click();
      await expect(temporaryMode).toBeVisible();
      await listener.keyboard.press('Escape');
      await expect(chat).toBeHidden();
      await open.click();
      await expect(privateMode).toBeVisible();
      await expect(input).toHaveValue(draft);
    }
    await privateMode.click();
    await listener.getByRole('button', { name: 'This conversation' }).click();
    await expect(temporaryMode).toBeVisible();
    await listener.reload();
    await open.click();
    await expect(discover).toBeVisible();
    await expect(input).toHaveValue('');
    await privateMode.click();
    await listener.getByRole('button', { name: 'Always on this device' }).click();
    await expect(alwaysMode).toBeVisible();
    await listener.reload();
    await open.click();
    await expect(alwaysMode).toBeVisible();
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
    await expect(alwaysMode).toBeVisible();
    await chat.getByRole('button', { name: 'New conversation' }).click();
    await expect(alwaysMode).toBeVisible();
    await alwaysMode.click();
    await listener.getByRole('button', { name: 'Off', exact: true }).click();
    await expect(privateMode).toBeVisible();
    await listener.setViewportSize({ width: 390, height: 850 });
    await expect(chat.getByRole('heading', { name: 'How can I help?' })).toBeVisible();
    await expect(chat).toHaveCSS('width', '390px');
    await privateMode.click();
    await listener.getByRole('button', { name: 'Always on this device' }).click();
    await expect(alwaysMode).toBeVisible();
    await withdraw.click();
    await confirmation.getByRole('button', { name: 'Withdraw consent' }).click();
    await expect(confirmation).toBeHidden();
    await expect(chat).toBeHidden();
    await open.click();
    await expect(consent).toBeVisible();
    await expect(input).toHaveCount(0);
    await expect(discover).toHaveCount(0);
    await consent.click();
    await expect(input).toBeVisible();
    await expect(privateMode).toBeVisible();
    await ask('What is tempo?');
    await expect(chat.getByText('The speed of the music.')).toBeVisible();
    expect(calls.at(-1)).toEqual(['What is tempo?']);
    expect(searchEnabled.at(-1)).toBe(false);
    await chat.getByRole('button', { name: 'New conversation' }).click();
    await expect(discover).toBeVisible();
    await expect(chat.getByText('The speed of the music.')).toHaveCount(0);
    await ask('Make me a playlist');
    await expect(chat.getByText('What mood would you like, or should I surprise you?')).toBeVisible();
    await expect(chat.getByRole('region')).toHaveCount(0);
    await ask('Surprise me', true);
    await expect(chat.getByRole('region', { name: 'Midnight shuffle' }).getByText('Stella Magica')).toBeVisible();
    await expect(chat.getByRole('region', { name: 'Midnight shuffle' }).getByText('Shuffled by Melody Manager')).toBeVisible();
    expect(searchEnabled.at(-1)).toBe(false);
    await ask('Only songs by a missing artist');
    const empty = chat.getByRole('region', { name: 'Deep cuts' });
    await expect(empty.getByText('Filters: Missing Artist')).toBeVisible();
    await empty.getByRole('button', { name: 'Try without filters' }).click();
    await expect(empty.getByText('Stella Magica')).toBeVisible();
    expect(calls.at(-1)?.at(-1)).toBe('Only songs by a missing artist');
    await api.update('users', user.id as string, { preferences: { regional: { language: 'fr' } } });
    await listener.reload();
    await open.click();
    await input.fill('Unsent draft');
    await chat.getByRole('button', { name: tonight }).click();
    const conversation = chat.getByRole('button', { name: mobile.accessConversation, exact: true });
    const actions = conversation.or(chat.getByRole('button', { name: mobile.alwaysShort, exact: true })).or(chat.getByRole('button', { name: mobile.continuePrivate, exact: true }));
    await expect(actions).toHaveCount(3);
    await expect.poll(() => actions.evaluateAll((buttons) => new Set(buttons.map((button) => button.getBoundingClientRect().top)).size)).toBe(1);
    expect(calls.at(-1)).toEqual([tonight]);
    expect(searchEnabled.at(-1)).toBe(false);
    await expect(chat.getByText(mobile.searchedLibrary)).toHaveCount(0);
    await listener.keyboard.press('Escape');
    await expect(chat).toBeHidden();
    await open.click();
    await conversation.click();
    await expect(chat.getByRole('button', { name: mobile.libraryTemporary })).toBeVisible();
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

    await page.goto('/admin/settings');
    await configure.click();
    await expect(form.getByLabel('API base URL')).toHaveValue(endpoint);
    await expect(form.getByLabel('API key (optional)')).toHaveValue('');
    await check.click();
    await expect(success).toBeVisible();
    await expect(save).toBeDisabled();
    await browse.click();
    await page.getByRole('option', { name: 'another-model' }).click();
    await expect(success).toHaveCount(0);
    await save.click();
    await expect(form).toBeHidden();
    await listener.reload();
    await open.click();
    await expect(chat.getByRole('button', { name: mobile.enable })).toBeVisible();
    await expect(chat).not.toContainText('another-model');
    await expect(input).toHaveCount(0);
    await configure.click();
    const beforeDisconnect = calls.length;
    await form.getByRole('switch').click();
    await save.click();
    await expect(form).toBeHidden();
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
    await page.request.put('/api/ask-melody/settings', { headers, data: { enabled: false } });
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
      return [{ type: 'Tracks', props: { query: 'Magica' } }];
    case 'Make me a playlist':
      return [{ type: 'Text', props: { text: 'What mood would you like, or should I surprise you?' } }];
    case 'Surprise me':
      return [{ type: 'Playlist', props: { title: 'Midnight shuffle', order: 'shuffle' } }];
    case 'Only songs by a missing artist':
      return [{ type: 'Playlist', props: { title: 'Deep cuts', artists: ['Missing Artist'] } }];
    case 'Mix':
      return [{ type: 'Playlist', props: { title: 'Recent picks', fromYear: 2024 } }];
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
