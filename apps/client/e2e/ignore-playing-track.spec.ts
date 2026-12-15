import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

// Ignoring a track is saying it should not be heard. When it is the one being
// played, the playback moves on to the next track at once and the ignored one
// leaves the list, rather than waiting for a reload to start a new list.
test('an ignored track is skipped at once and left out of what plays next', async ({ page, library }) => {
  test.setTimeout(90_000);

  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));

  await page.goto(`/albums/${library.albums.Stellar}`);
  const headers = await authorization(page);
  const tracks = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${library.albums.Stellar}"`)}`, { headers });
  const byTitle = new Map(((await tracks.json()) as { items: { id: string; title: string }[] }).items.map((track) => [track.title, track.id]));
  const ignored = byTitle.get('Stella Magica') as string;
  const following = byTitle.get('Thank You Summer') as string;

  const matsuri = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${library.albums.Matsuri}"`)}`, { headers });
  const elsewhere = ((await matsuri.json()) as { items: { id: string }[] }).items[0].id;
  // Tests share one playback record: leave it on another album, and the
  // ignored track rated as it was, whatever happens here.
  const restore = async () => {
    const ratings = await page.request.get(`/api/collections/track_ratings/records?filter=${encodeURIComponent(`track = "${ignored}"`)}`, { headers });
    for (const rating of ((await ratings.json()) as { items: { id: string }[] }).items) {
      await page.request.delete(`/api/collections/track_ratings/records/${rating.id}`, { headers });
    }
    await page.request.post('/api/player/play', { headers, data: { tracks: [elsewhere] } });
  };

  try {
    await page.getByRole('row').filter({ hasText: 'Stella Magica' }).getByText('Stella Magica', { exact: true }).click();
    await expect.poll(() => playerState(page).then((state) => state.playing && state.track), { timeout: 15_000 }).toBe(ignored);
    expect((await playerState(page)).list).toContain(following);

    await page.getByRole('row').filter({ hasText: 'Stella Magica' }).getByRole('button', { name: 'Track actions' }).click();
    await page.getByRole('menuitem', { name: 'Ignore this track' }).click();

    await expect.poll(() => playerState(page).then((state) => state.track), { timeout: 10_000 }).toBe(following);
    const after = await playerState(page);
    expect(after.playing).toBe(true);
    expect(after.list).not.toContain(ignored);

    // A list handed over whole, as an album card does, leaves it out too. The
    // playback is moved elsewhere first, so that only a new start passes.
    await page.request.post('/api/player/play', { headers, data: { tracks: [elsewhere] } });
    expect((await playerState(page)).track).toBe(elsewhere);
    const replay = await page.request.post('/api/player/play', { headers, data: { tracks: [ignored, following] } });
    expect(replay.ok()).toBe(true);
    const replayed = await playerState(page);
    expect(replayed.track).toBe(following);
    expect(replayed.list).not.toContain(ignored);
  } finally {
    await restore();
  }
});
