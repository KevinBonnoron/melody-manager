import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

test('a track started over another is not counted as finished', async ({ page, library }) => {
  test.setTimeout(60_000);

  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));

  const started: string[] = [];
  const finished: string[] = [];
  page.on('request', (request) => {
    if (!request.url().includes('/api/collections/track_plays/records')) {
      return;
    }
    if (request.method() === 'POST') {
      started.push(request.postDataJSON().track);
    } else if (request.method() === 'PATCH') {
      finished.push(request.url());
    }
  });

  await page.goto(`/albums/${library.albums.Stellar}`);
  const headers = await authorization(page);
  await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });

  const startFromRow = async (title: string) => {
    const before = (await playerState(page)).track;
    await page.getByRole('row').filter({ hasText: title }).getByText(title, { exact: true }).click();
    await expect.poll(() => playerState(page).then((state) => state.playing && !state.waiting && state.track !== before), { timeout: 15_000 }).toBe(true);
    return (await playerState(page)).track;
  };

  try {
    const matsuri = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${library.albums.Matsuri}"`)}`, { headers });
    const elsewhere = ((await matsuri.json()) as { items: { id: string }[] }).items[0].id;
    await page.request.post('/api/player/play', { headers, data: { tracks: [elsewhere] } });

    const first = await startFromRow('Stella Magica');
    const second = await startFromRow('Thank You Summer');

    await expect.poll(() => started.slice(-2)).toEqual([first, second]);
    expect(finished).toEqual([]);
  } finally {
    await page.request.post('/api/player/pause', { headers });
    await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  }
});
