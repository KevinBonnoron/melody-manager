import type { Page } from '@playwright/test';
import { authorization, playerState, silence } from './support/playback';
import { expect, test } from './support/test';

const trackOf = (url: string) => new URL(url).pathname.split('/')[3];

async function stellar(page: Page, albumId: string, matsuriId: string) {
  const headers = await authorization(page);
  const tracks = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${albumId}"`)}`, { headers });
  const byTitle = new Map(((await tracks.json()) as { items: { id: string; title: string }[] }).items.map((track) => [track.title, track.id]));
  const matsuri = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${matsuriId}"`)}`, { headers });
  const elsewhere = ((await matsuri.json()) as { items: { id: string }[] }).items[0].id;

  await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  await page.request.post('/api/player/repeat', { headers, data: { repeat: 'none' } });
  return {
    first: byTitle.get('Stella Magica') as string,
    second: byTitle.get('Thank You Summer') as string,
    // Tests share one playback record: it is left stopped on another album.
    restore: async () => {
      await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
      await page.request.post('/api/player/play', { headers, data: { tracks: [elsewhere] } });
    },
  };
}

// The next track is loaded while the one before it plays, so moving on to it
// does not wait for its stream to arrive.
test('the next track is loaded ahead and starts without waiting for its stream', async ({ page, library }) => {
  test.setTimeout(90_000);

  const asked = new Map<string, number>();
  const audio = silence(6);
  await page.route('**/api/tracks/*/stream?**', async (route) => {
    const track = trackOf(route.request().url());
    if (!asked.has(track)) {
      asked.set(track, Date.now());
    }
    await new Promise((resolve) => setTimeout(resolve, 2_000));
    await route.fulfill({ body: audio, contentType: 'audio/wav' });
  });

  await page.goto(`/albums/${library.albums.Stellar}`);
  const { first, second, restore } = await stellar(page, library.albums.Stellar, library.albums.Matsuri);

  try {
    await page.getByRole('row').filter({ hasText: 'Stella Magica' }).getByText('Stella Magica', { exact: true }).click();
    await expect.poll(() => playerState(page).then((state) => state.playing && state.track), { timeout: 15_000 }).toBe(first);

    await expect.poll(() => playerState(page).then((state) => state.track), { timeout: 30_000 }).toBe(second);
    const moved = await playerState(page);
    expect(asked.get(second)).toBeLessThan(Date.parse(moved.beganAt));
    await expect.poll(() => playerState(page).then((state) => state.playing && !state.waiting), { timeout: 1_500 }).toBe(true);
  } finally {
    await restore();
  }
});

test('a crossfade moves on to the next track before the playing one ends', async ({ page, library }) => {
  test.setTimeout(90_000);

  await page.addInitScript(() => localStorage.setItem('melody-manager-crossfade', '3'));
  const audio = silence(8);
  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: audio, contentType: 'audio/wav' }));

  await page.goto(`/albums/${library.albums.Stellar}`);
  const { first, second, restore } = await stellar(page, library.albums.Stellar, library.albums.Matsuri);

  try {
    await page.getByRole('row').filter({ hasText: 'Stella Magica' }).getByText('Stella Magica', { exact: true }).click();
    await expect.poll(() => playerState(page).then((state) => state.playing && !state.waiting && state.track), { timeout: 15_000 }).toBe(first);
    const started = await playerState(page);

    await expect.poll(() => playerState(page).then((state) => state.track), { timeout: 30_000 }).toBe(second);
    const moved = await playerState(page);
    const after = Date.parse(moved.beganAt) - Date.parse(started.beganAt);
    expect(after).toBeGreaterThan(3_000);
    expect(after).toBeLessThan(7_000);
    await expect.poll(() => playerState(page).then((state) => state.playing && !state.waiting), { timeout: 1_500 }).toBe(true);
  } finally {
    await restore();
  }
});
