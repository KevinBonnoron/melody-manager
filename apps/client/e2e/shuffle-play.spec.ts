import type { Page } from '@playwright/test';
import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

async function albumTracks(page: Page, album: string): Promise<string[]> {
  const response = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${album}"`)}`, { headers: await authorization(page) });
  return ((await response.json()) as { items: { id: string }[] }).items.map((track) => track.id);
}

async function shufflePlays(page: Page, from: string[]): Promise<void> {
  const headers = await authorization(page);
  await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  await page.request.post('/api/player/shuffle', { headers, data: { shuffle: false } });
  try {
    await page.getByRole('button', { name: 'Shuffle play', exact: true }).click();

    await expect.poll(() => playerState(page).then((state) => state.shuffle), { timeout: 15_000 }).toBe(true);
    const state = await playerState(page);
    expect(state.playing).toBe(true);
    expect(from).toContain(state.track);
    expect(state.list.slice(0, from.length).sort()).toEqual([...from].sort());
    await expect(page.getByRole('button', { name: 'Disable shuffle' }).first()).toBeVisible();
  } finally {
    await page.request.post('/api/player/pause', { headers });
    await page.request.post('/api/player/shuffle', { headers, data: { shuffle: false } });
    await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  }
}

test.beforeEach(async ({ page }) => {
  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));
});

test('shuffle play starts an album with shuffle on, from one of its tracks', async ({ page, library }) => {
  test.setTimeout(60_000);
  await page.goto(`/albums/${library.albums.Stellar}`);
  await shufflePlays(page, await albumTracks(page, library.albums.Stellar));
});

test('shuffle play starts a playlist with shuffle on', async ({ page, library }) => {
  test.setTimeout(60_000);
  await page.goto('/');
  const headers = await authorization(page);
  const trackIds = await albumTracks(page, library.albums.Stellar);
  const created = await page.request.post('/api/playlists', { headers, data: { name: `Shuffle ${Date.now()}`, trackIds } });
  const { id } = (await created.json()) as { id: string };

  try {
    await page.goto(`/playlists/${id}`);
    await shufflePlays(page, trackIds);
  } finally {
    await page.request.delete(`/api/playlists/${id}`, { headers });
  }
});

test('the artist page offers shuffle play beside play', async ({ page, library }) => {
  await page.goto(`/artists/${library.artists['Couple N']}`);
  await expect(page.getByRole('button', { name: 'Shuffle play', exact: true })).toBeEnabled();
});
