import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

test('a playlist card shows when it is the playlist playing, not when its tracks are', async ({ page, library }) => {
  test.setTimeout(90_000);

  let releaseStream!: () => void;
  const streamReady = new Promise<void>((resolve) => {
    releaseStream = resolve;
  });
  await page.route('**/api/tracks/*/stream?**', async (route) => {
    await streamReady;
    await route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' });
  });

  await page.goto('/library?tab=playlists');
  const headers = await authorization(page);
  await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  const stellar = await page.request.get(`/api/collections/tracks/records?sort=title&filter=${encodeURIComponent(`album = "${library.albums.Stellar}"`)}`, { headers });
  const stellarTracks: { items: { id: string }[] } = await stellar.json();
  const albumOrder = stellarTracks.items.map((track) => track.id);
  const matsuri = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${library.albums.Matsuri}"`)}`, { headers });
  const matsuriTracks: { items: { id: string }[] } = await matsuri.json();
  const elsewhere = matsuriTracks.items[0].id;
  const playElsewhere = () => page.request.post('/api/player/play', { headers, data: { tracks: [elsewhere] } });

  const created = await page.request.post('/api/playlists', { headers, data: { name: `Reversed ${Date.now()}`, trackIds: [...albumOrder].reverse() } });
  expect(created.ok()).toBe(true);
  const playlist: { id: string } = await created.json();
  const playlistId = playlist.id;

  try {
    // The same tracks in another order are the album, not this playlist.
    await page.request.post('/api/player/play', { headers, data: { tracks: albumOrder } });
    await page.goto('/library?tab=playlists');
    const card = page.getByRole('main').locator(`a[href="/playlists/${playlistId}"]`);
    const ring = card.locator('.playing-ring');
    const badge = card.locator('.lucide-volume-2');
    await card.hover();
    const play = card.getByRole('button', { name: 'Play Playlist', exact: true });
    await expect(play).toHaveAttribute('aria-pressed', 'false');
    await expect(ring).toHaveCount(0);
    await expect(badge).toHaveCount(0);

    await play.click();
    await expect(page).toHaveURL(/\/library\?tab=playlists$/);
    const loading = card.getByRole('button', { name: 'Loading playback', exact: true });
    await expect(loading).toBeDisabled();
    await expect(loading).toHaveAttribute('aria-busy', 'true');
    await expect(ring).toHaveCount(1);
    await expect(badge).toBeVisible();
    releaseStream();

    const pause = card.getByRole('button', { name: 'Pause Playlist', exact: true });
    await expect(pause).toBeEnabled();
    await expect(pause).toHaveAttribute('aria-pressed', 'true');
    expect((await playerState(page)).track).toBe(albumOrder[albumOrder.length - 1]);

    await card.hover();
    await pause.click();
    const resume = card.getByRole('button', { name: 'Resume Playlist', exact: true });
    await expect(resume).toHaveAttribute('aria-pressed', 'false');
    await expect.poll(() => playerState(page).then((state) => state.playing)).toBe(false);
    await expect(ring).toHaveCount(1);
    await expect(badge).toBeVisible();

    await playElsewhere();
    await expect(card.getByRole('button', { name: 'Play Playlist', exact: true })).toBeAttached();
    await expect(ring).toHaveCount(0);
    await expect(badge).toHaveCount(0);
  } finally {
    releaseStream();
    await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
    await playElsewhere();
    await page.request.delete(`/api/playlists/${playlistId}`, { headers });
  }
});
