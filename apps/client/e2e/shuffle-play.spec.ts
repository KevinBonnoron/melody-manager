import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

test('shuffle play starts an album with shuffle on, from one of its tracks', async ({ page, library }) => {
  test.setTimeout(60_000);
  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));

  await page.goto(`/albums/${library.albums.Stellar}`);
  const headers = await authorization(page);
  await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  await page.request.post('/api/player/shuffle', { headers, data: { shuffle: false } });
  const response = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${library.albums.Stellar}"`)}`, { headers });
  const albumTracks = ((await response.json()) as { items: { id: string }[] }).items.map((track) => track.id);

  try {
    await page.getByRole('button', { name: 'Shuffle play', exact: true }).click();

    await expect.poll(() => playerState(page).then((state) => state.shuffle), { timeout: 15_000 }).toBe(true);
    const state = await playerState(page);
    expect(state.playing).toBe(true);
    expect(albumTracks).toContain(state.track);
    expect(state.list.slice(0, albumTracks.length).sort()).toEqual([...albumTracks].sort());
    await expect(page.getByRole('button', { name: 'Disable shuffle' }).first()).toBeVisible();
  } finally {
    await page.request.post('/api/player/pause', { headers });
    await page.request.post('/api/player/shuffle', { headers, data: { shuffle: false } });
    await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  }
});

test('the artist and playlist pages offer shuffle play beside play', async ({ page, library }) => {
  await page.goto(`/artists/${library.artists['Couple N']}`);
  await expect(page.getByRole('button', { name: 'Shuffle play', exact: true })).toBeEnabled();

  const headers = await authorization(page);
  const response = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${library.albums.Stellar}"`)}`, { headers });
  const trackIds = ((await response.json()) as { items: { id: string }[] }).items.map((track) => track.id);
  const created = await page.request.post('/api/playlists', { headers, data: { name: `Shuffle ${Date.now()}`, trackIds } });
  const { id } = (await created.json()) as { id: string };

  try {
    await page.goto(`/playlists/${id}`);
    await expect(page.getByRole('button', { name: 'Shuffle play', exact: true })).toBeEnabled();
  } finally {
    await page.request.delete(`/api/playlists/${id}`, { headers });
  }
});
