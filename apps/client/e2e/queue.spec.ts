import type { Page } from '@playwright/test';
import { authorization, playerState, SILENCE_WAV } from './support/playback';
import type { SeededLibrary } from './support/seed';
import { expect, test } from './support/test';

async function playOrder(page: Page): Promise<string[]> {
  const response = await page.request.get('/api/player', { headers: await authorization(page) });
  const state: { list: string[]; order: number[] } = await response.json();
  return state.order.map((at) => state.list[at]);
}

// Looked up inside the seeded albums: a library holding more could leave them
// off the first page, or hold other tracks of the same name.
async function seededTracks(page: Page, library: SeededLibrary) {
  const headers = await authorization(page);
  const trackOf = async (album: string, title: string) => {
    const filter = encodeURIComponent(`album = "${album}" && title = "${title}"`);
    const found = await page.request.get(`/api/collections/tracks/records?filter=${filter}`, { headers });
    const [track] = ((await found.json()) as { items: { id: string }[] }).items;
    if (!track) {
      throw new Error(`the seed holds no track named ${title}`);
    }
    return track.id;
  };
  return {
    stella: await trackOf(library.albums.Stellar, 'Stella Magica'),
    summer: await trackOf(library.albums.Stellar, 'Thank You Summer'),
    matsuri: await trackOf(library.albums.Matsuri, 'Matsuri'),
  };
}

// What is queued is the server's, shared by every device: a track asked for
// next or last, a row dragged or moved from the keyboard, all land in the
// record, and saving the queue keeps the order it plays in.
test('the queue takes tracks next or last, is rearranged by pointer or keyboard, and saves as a playlist', async ({ page, library }) => {
  test.setTimeout(120_000);

  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));

  await page.goto(`/albums/${library.albums.Stellar}`);
  const headers = await authorization(page);
  const { stella, summer, matsuri } = await seededTracks(page, library);
  const name = `Queue ${Date.now()}`;

  try {
    await page.getByRole('button', { name: 'Play Album' }).click();
    await expect.poll(() => playerState(page).then((state) => state.playing && state.track), { timeout: 15_000 }).toBe(stella);
    // A list that repeats is never extended with tracks found to follow, so
    // the queue holds what the test put there whatever else the library has.
    await page.request.post('/api/player/repeat', { headers, data: { repeat: 'all' } });
    await page.request.post('/api/player/play', { headers, data: { tracks: [stella, summer, matsuri] } });
    await expect.poll(() => playOrder(page)).toEqual([stella, summer, matsuri]);

    await page.goto(`/albums/${library.albums.Matsuri}`);
    const matsuriActions = page.getByRole('row').filter({ hasText: 'Matsuri' }).getByRole('button', { name: 'Track actions' });
    await matsuriActions.click();
    await page.getByRole('menuitem', { name: 'Play next' }).click();
    await expect.poll(() => playOrder(page)).toEqual([stella, matsuri, summer]);
    await expect(page.getByRole('menu')).toBeHidden();

    await matsuriActions.click();
    await page.getByRole('menuitem', { name: 'Add to queue' }).click();
    await expect.poll(() => playOrder(page)).toEqual([stella, summer, matsuri]);
    await expect(page.getByRole('menu')).toBeHidden();

    await page.getByRole('button', { name: 'Queue', exact: true }).first().click();
    const sheet = page.getByRole('dialog');
    const handle = (title: string) => sheet.getByRole('button', { name: `Move ${title}`, exact: true });

    await handle('Matsuri').hover();
    const from = await handle('Matsuri').boundingBox();
    const to = await handle('Stella Magica').boundingBox();
    if (!from || !to) {
      throw new Error('the queue rows are not on screen');
    }
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2 - 10, { steps: 5 });
    await page.mouse.move(to.x + to.width / 2, to.y + to.height / 2 - 4, { steps: 20 });
    await page.mouse.up();
    await expect.poll(() => playOrder(page)).toEqual([matsuri, stella, summer]);
    expect((await playerState(page)).track).toBe(stella);

    // The keyboard sensor starts listening a moment after it is picked up,
    // and each step waits for the rows to settle, as a person's would.
    await handle('Thank You Summer').focus();
    for (const key of ['Space', 'ArrowUp', 'ArrowUp', 'Space']) {
      await page.keyboard.press(key);
      await page.waitForTimeout(250);
    }
    await expect.poll(() => playOrder(page)).toEqual([summer, matsuri, stella]);

    await sheet.getByRole('button', { name: 'Save as playlist' }).click();
    await page.getByLabel('Name', { exact: true }).fill(name);
    await page.getByRole('button', { name: 'Create a playlist' }).click();
    const savedTracks = async () => {
      const saved = await page.request.get(`/api/collections/playlists/records?filter=${encodeURIComponent(`name = "${name}"`)}`, { headers });
      return ((await saved.json()) as { items: { tracks: string[] }[] }).items.map((playlist) => playlist.tracks);
    };
    await expect.poll(savedTracks).toEqual([[summer, matsuri, stella]]);
  } finally {
    const saved = await page.request.get(`/api/collections/playlists/records?filter=${encodeURIComponent(`name = "${name}"`)}`, { headers });
    for (const playlist of ((await saved.json()) as { items: { id: string }[] }).items) {
      await page.request.delete(`/api/playlists/${playlist.id}`, { headers });
    }
    await page.request.post('/api/player/repeat', { headers, data: { repeat: 'none' } });
    await page.request.post('/api/player/play', { headers, data: { tracks: [matsuri] } });
  }
});

test('a queue cleared from another device stays cleared when the answer to a move lands late', async ({ page, library }) => {
  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));

  await page.goto(`/albums/${library.albums.Stellar}`);
  const headers = await authorization(page);
  const { stella, summer, matsuri } = await seededTracks(page, library);

  try {
    await page.getByRole('button', { name: 'Play Album' }).click();
    await expect.poll(() => playerState(page).then((state) => state.playing && state.track), { timeout: 15_000 }).toBe(stella);
    await page.request.post('/api/player/repeat', { headers, data: { repeat: 'all' } });
    await page.request.post('/api/player/play', { headers, data: { tracks: [stella, summer, matsuri] } });

    await page.getByRole('button', { name: 'Queue', exact: true }).first().click();
    const handles = page.getByRole('dialog').getByRole('button', { name: /^Move / });
    await expect(handles).toHaveCount(3);

    let answer = () => {};
    const held = new Promise<void>((resolve) => {
      answer = resolve;
    });
    await page.route('**/api/player/move', async (route) => {
      const response = await route.fetch();
      await held;
      await route.fulfill({ response });
    });

    await handles.last().focus();
    for (const key of ['Space', 'ArrowUp', 'Space']) {
      await page.keyboard.press(key);
      await page.waitForTimeout(250);
    }
    await expect.poll(() => playOrder(page)).toEqual([stella, matsuri, summer]);

    await page.request.post('/api/player/clear', { headers, data: {} });
    await expect(handles).toHaveCount(0);

    const answered = page.waitForResponse('**/api/player/move');
    answer();
    await answered;
    await page.waitForTimeout(500);
    await expect(handles).toHaveCount(0);
  } finally {
    await page.request.post('/api/player/repeat', { headers, data: { repeat: 'none' } });
    await page.request.post('/api/player/play', { headers, data: { tracks: [matsuri] } });
  }
});
