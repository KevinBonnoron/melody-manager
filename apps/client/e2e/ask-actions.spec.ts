import { once } from 'node:events';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { AdminApi } from './support/api';
import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

test('native search feeds a structured answer and only the listener applies actions', async ({ browser, page, baseURL, library }) => {
  test.skip(!!process.env.E2E_BASE_URL, 'Only configure the isolated server.');
  test.setTimeout(60_000);
  const api = new AdminApi(baseURL as string);
  await api.signIn();
  const password = 'listener-e2e-password';
  const email = `search-${crypto.randomUUID()}@melody.test`;
  const user = await api.create('users', { email, password, passwordConfirm: password, name: 'Listener' });
  const listener = await browser.newPage({ baseURL, storageState: { cookies: [], origins: [] } });
  const list = `Drive ${crypto.randomUUID()}`;
  const provider = createServer(async (req, res) => {
    res.setHeader('content-type', 'application/json');
    if (req.method === 'GET') {
      res.end(JSON.stringify({ data: [{ id: 'tool-model' }] }));
      return;
    }
    let body = '';
    for await (const chunk of req) {
      body += chunk;
    }
    const { messages, tools } = JSON.parse(body);
    const last = messages.at(-1);
    const call = (name: string, args: Record<string, string>) => res.end(JSON.stringify({ choices: [{ finish_reason: 'tool_calls', message: { role: 'assistant', content: null, tool_calls: [{ type: 'function', id: 'lookup', function: { name, arguments: JSON.stringify(args) } }] } }] }));
    const answer = (type: string, props: Record<string, unknown>) => res.end(JSON.stringify({ choices: [{ message: { role: 'assistant', content: JSON.stringify({ blocks: [{ type, props }] }) } }] }));
    if (last.role === 'tool') {
      const result = JSON.parse(last.content);
      if (last.tool_call_id !== 'lookup' || messages.at(-2).tool_calls[0].id !== last.tool_call_id) {
        return res.writeHead(400).end();
      }
      if (result.success) {
        return answer('Artists', { names: ['Bill Evans', 'Nina Simone'] });
      }
      if (result.tracks.length !== 1 || result.tracks[0].id) {
        return res.writeHead(400).end();
      }
      return answer('Tracks', { track: result.tracks[0].title });
    }
    if (tools?.[0]?.function.name === 'checkConnection') {
      return call('checkConnection', {});
    }
    if (!tools && last.content === 'Which track have I played most on Stellar?') {
      return answer('Tracks', { order: 'popular', album: 'Stellar', limit: 1 });
    }
    if (!tools && last.content === 'And the least?') {
      return answer('Tracks', { order: 'leastPlayed' });
    }
    if (tools?.[0]?.function.name !== 'searchLibrary') {
      return res.writeHead(400).end();
    }
    switch (last.content) {
      case 'Find Magica':
        return call('searchLibrary', { query: 'Magica' });
      case 'Which track have I played most on Stellar?':
        return answer('Tracks', { order: 'mostPlayed', album: 'Stellar' });
      case 'And the least?':
        return answer('Theme', {});
      case 'Show my top track again':
        return res.end(
          JSON.stringify({
            choices: [
              {
                message: {
                  content: JSON.stringify({
                    blocks: [
                      { type: 'Tracks', props: { track: 'Stellar' } },
                      { type: 'Tracks', props: { order: 'popular', album: 'Stellar', track: 'Stellar', limit: 1 } },
                    ],
                  }),
                },
              },
            ],
          }),
        );
      case 'Next track':
        return answer('Player', { action: 'next' });
      case 'Previous track':
        return answer('Player', { action: 'previous' });
      case 'Queue Summer':
        return answer('LibraryAction', { action: 'addToQueue', target: { kind: 'track', name: 'Thank You Summer' } });
      case 'Like Summer':
        return answer('LibraryAction', { action: 'like', target: { kind: 'track', name: 'Thank You Summer', artist: 'Couple N' } });
      case 'Save this to my playlist':
        return answer('LibraryAction', { action: 'addToPlaylist', target: { kind: 'track', current: true }, playlist: list });
      case 'Create a playlist named congratulations':
        return answer('LibraryAction', { action: 'createPlaylist', name: 'congratulations' });
      case 'Move Stella Magica to the top':
        return answer('LibraryAction', { action: 'moveInPlaylist', target: { kind: 'track', name: 'Stella Magica' }, playlist: list, position: 1 });
      case 'Bigger covers':
        return answer('AppAction', { action: 'coverSize', value: 'large' });
      case 'Open albums':
        return answer('AppAction', { action: 'library', tab: 'albums' });
      default:
        return res.writeHead(400).end();
    }
  });
  provider.listen(0, '127.0.0.1');
  await once(provider, 'listening');
  const endpoint = `http://127.0.0.1:${(provider.address() as AddressInfo).port}/v1`;
  await page.goto('/admin/settings');
  const headers = await authorization(page);
  const settings = '/api/ask-melody/settings';
  try {
    await page.request.put(settings, { headers, data: { enabled: true, baseUrl: endpoint, model: 'tool-model' } });
    await page.reload();
    await page.getByRole('button', { name: 'Edit Ask Melody' }).click();
    await page.getByRole('button', { name: 'Test connection' }).click();
    await expect(page.getByText('Connected. The model supports native tool calls.')).toBeVisible();
    const stella = await api.first('tracks', `album = "${library.albums.Stellar}" && title = "Stella Magica"`);
    const summer = await api.first('tracks', `album = "${library.albums.Stellar}" && title = "Thank You Summer"`);
    await api.update('users', user.id as string, { onboardingDone: true, verified: true });
    await listener.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));
    await listener.goto('/login');
    await listener.getByLabel('Email').fill(email);
    await listener.getByLabel('Password', { exact: true }).fill(password);
    await listener.getByRole('button', { name: 'Sign in' }).click();
    const open = listener.getByRole('button', { name: 'Ask Melody', exact: true });
    await expect(open).toBeVisible();
    const auth = await authorization(listener);
    const created = await listener.request.post('/api/playlists', { headers: auth, data: { name: list, trackIds: [summer.id] } });
    expect(created.ok()).toBe(true);
    const playlist = () => api.first('playlists', `name = "${list}"`);
    await listener.request.post('/api/player/repeat', { headers: auth, data: { repeat: 'all' } });
    let release: (() => void) | undefined;
    const load = new Promise<void>((resolve) => {
      release = resolve;
    });
    await listener.route('**/assets/conversation-*.js', async (route) => {
      await load;
      await route.continue();
    });
    await open.click();
    const chat = listener.getByRole('dialog', { name: 'Ask Melody', exact: true });
    await chat.getByRole('button', { name: 'I agree' }).click();
    const log = chat.getByRole('log');
    const opening = await chat.elementHandle();
    try {
      await expect(log).toHaveAttribute('aria-busy', 'true');
      await expect(chat.getByPlaceholder('Opening the conversation…')).toBeDisabled();
      await expect(chat.getByRole('button', { name: 'Help me discover new artists' })).toBeDisabled();
    } finally {
      release?.();
    }
    await expect(log).toHaveAttribute('aria-busy', 'false');
    expect(await chat.evaluate((node, initial) => node === initial, opening)).toBe(true);
    await expect(chat.getByRole('textbox')).toBeFocused();
    await listener.keyboard.press('Escape');
    await expect(chat).toBeHidden();
    await open.click();
    await expect(chat.getByRole('textbox')).toBeFocused();
    const ask = async (prompt: string) => {
      await chat.getByRole('textbox').fill(prompt);
      await chat.getByRole('textbox').press('Enter');
    };
    for (const track of [stella.id, stella.id, summer.id]) {
      await api.create('track_plays', { user: user.id, track });
    }
    await ask('Which track have I played most on Stellar?');
    await expect(chat.getByText('2 plays', { exact: true })).toBeVisible();
    await expect(chat.getByRole('heading', { name: 'Your most played track · Stellar' })).toBeVisible();
    await ask('And the least?');
    const least = chat.locator('section').filter({ hasText: 'Your least played track · Stellar' });
    await expect(least.getByRole('button', { name: 'Play Thank You Summer' })).toBeVisible();
    await expect(least.getByText('1 play', { exact: true })).toBeVisible();
    await expect(chat.getByText('Theme', { exact: true })).toHaveCount(0);
    await ask('Show my top track again');
    await expect(chat.getByRole('heading', { name: 'Your most played track · Stellar' })).toHaveCount(2);
    await expect(chat.getByRole('log').locator('section')).toHaveCount(3);
    await chat.getByRole('button', { name: 'New conversation' }).click();
    await ask('Find Magica');
    await expect(chat.getByText('Searched library · Magica · 1 match')).toBeVisible();
    await chat.getByRole('button', { name: 'Play Stella Magica' }).click();
    await chat.getByRole('button', { name: 'Pause Stella Magica' }).click();
    await ask('Queue Summer');
    const queue = chat.getByRole('button', { name: /Add to queue/ });
    await expect(queue).toBeVisible();
    expect((await playerState(listener)).list).toEqual([stella.id]);
    await queue.click();
    await expect.poll(async () => (await playerState(listener)).list).toEqual([stella.id, summer.id]);
    const skip = (direction: string, title: string) => chat.getByRole('button', { name: `${direction} track · ${title} · Couple N`, exact: true });
    await ask('Next track');
    await skip('Next', 'Thank You Summer').click();
    await expect.poll(async () => (await playerState(listener)).track).toBe(summer.id);
    await expect(skip('Next', 'Stella Magica')).toBeEnabled();
    await ask('Previous track');
    await skip('Previous', 'Stella Magica').click();
    await expect.poll(async () => (await playerState(listener)).track).toBe(stella.id);
    await expect(skip('Previous', 'Thank You Summer')).toBeEnabled();
    await expect(skip('Next', 'Thank You Summer')).toBeEnabled();
    await chat.getByRole('button', { name: 'Pause Stella Magica' }).click();
    await ask('Like Summer');
    const rating = () => api.first('track_ratings', `user = "${user.id}"`);
    const rate = chat.getByRole('button', { name: /Like Thank You Summer/ });
    await expect(rate).toBeVisible();
    expect(await rating()).toBeUndefined();
    await rate.click();
    await expect.poll(rating).toMatchObject({ track: summer.id, value: 'like' });
    await ask('Save this to my playlist');
    const add = chat.getByRole('button', { name: new RegExp(list) });
    await expect(add).toBeVisible();
    expect((await playlist()).tracks).toEqual([summer.id]);
    await skip('Next', 'Thank You Summer').click();
    await expect.poll(async () => (await playerState(listener)).track).toBe(summer.id);
    await add.click();
    await expect.poll(playlist).toMatchObject({ tracks: [summer.id, stella.id] });
    await ask('Move Stella Magica to the top');
    const move = chat.getByRole('button', { name: /Move from 2 to 1/ });
    await expect(move).toBeVisible();
    const playlistId = (await playlist()).id as string;
    await listener.route(
      `**/api/playlists/${playlistId}/tracks/${stella.id}`,
      async (route) => {
        await api.update('playlists', playlistId, { tracks: [summer.id] });
        await route.continue();
      },
      { times: 1 },
    );
    await move.click();
    await expect(chat.getByText('The playlist changed. Ask again before moving the track.')).toBeVisible();
    expect((await playlist()).tracks).toEqual([summer.id]);
    await ask('Create a playlist named congratulations');
    await expect(chat.getByRole('button', { name: /congratulations/ })).toBeVisible();
    await ask('Bigger covers');
    const size = chat.getByRole('button', { name: /Large/i });
    await expect(size).toBeVisible();
    const profile = () => api.first('users', `id = "${user.id}"`);
    expect(await profile()).not.toMatchObject({ preferences: { library: { coverSize: 'large' } } });
    await size.click();
    await expect.poll(profile).toMatchObject({ preferences: { library: { coverSize: 'large' } } });
    await ask('Open albums');
    await chat.getByRole('link', { name: /Library · Albums/i }).click();
    await expect(chat).toBeHidden();
    await expect(listener).toHaveURL(/\/library\/?\?.*tab=albums/);
    await open.click();
    await expect(chat.getByText('Searched library · Magica · 1 match')).toBeVisible();
  } finally {
    await page.request.delete(settings, { headers });
    provider.closeAllConnections();
    provider.close();
    await listener.close();
    await api.delete('users', user.id as string);
  }
});
