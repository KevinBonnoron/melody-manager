import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

test('an album card pauses and resumes its current track without restarting', async ({ page, library }) => {
  test.setTimeout(90_000);

  // The seed's file paths do not exist. Use the suite's playable audio fixture,
  // while leaving the player commands, record and realtime updates real.
  let releaseStream!: () => void;
  const streamReady = new Promise<void>((resolve) => {
    releaseStream = resolve;
  });
  await page.route('**/api/tracks/*/stream?**', async (route) => {
    await streamReady;
    await route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' });
  });

  await page.goto(`/albums/${library.albums.Stellar}`);
  const headers = await authorization(page);
  await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
  // The playback record cannot be emptied: the server refills its list. A retry
  // or a rerun on the same data would find Stellar still current and the card
  // offering Resume, so another album is made current before and after.
  const matsuri = await page.request.get(`/api/collections/tracks/records?filter=${encodeURIComponent(`album = "${library.albums.Matsuri}"`)}`, { headers });
  const matsuriTracks: { items: { id: string }[] } = await matsuri.json();
  const elsewhere = matsuriTracks.items[0].id;
  const playElsewhere = () => page.request.post('/api/player/play', { headers, data: { tracks: [elsewhere] } });
  await playElsewhere();
  const add = page.getByRole('button', { name: 'Add', exact: true });
  const remove = page.getByRole('button', { name: 'Remove', exact: true });
  await expect(add.or(remove)).toBeVisible();
  // Tests share one database: put the album back out of the library afterwards
  // if this test is the one that added it.
  const added = (await add.count()) > 0;

  try {
    if (added) {
      await add.click();
    }
    await expect(remove).toBeVisible();

    await page.goto('/library?tab=albums');
    const card = page
      .getByRole('main')
      .locator(`a[href="/albums/${library.albums.Stellar}"]`)
      .filter({ has: page.getByRole('button') });
    await card.hover();
    const play = card.getByRole('button', { name: 'Play Album', exact: true });
    await expect(play).toHaveAttribute('title', 'Play Album');
    await play.click();
    await expect(page).toHaveURL(/\/library\?tab=albums$/);

    const loading = card.getByRole('button', { name: 'Loading playback', exact: true });
    await expect(loading).toBeDisabled();
    await expect(loading).toHaveAttribute('aria-busy', 'true');
    await expect(loading).toHaveAttribute('title', 'Loading playback');
    await expect(loading.locator('.lucide-loader-circle')).toBeVisible();
    releaseStream();

    const pause = card.getByRole('button', { name: 'Pause Album', exact: true });
    await expect(pause).toBeEnabled();
    await expect(pause).toHaveAttribute('title', 'Pause Album');
    await expect(pause.locator('.lucide-pause')).toBeVisible();
    const firstTrack = (await playerState(page)).track;
    await page.getByRole('button', { name: 'Next track', exact: true }).first().click();
    await expect.poll(() => playerState(page).then((state) => state.track), { timeout: 15_000 }).not.toBe(firstTrack);
    await expect.poll(() => playerState(page).then((state) => state.position), { timeout: 15_000 }).toBeGreaterThan(2);
    const secondTrack = (await playerState(page)).track;

    await card.hover();
    await pause.click();
    const resume = card.getByRole('button', { name: 'Resume Album', exact: true });
    await expect(resume).toHaveAttribute('title', 'Resume Album');
    await expect(resume.locator('.lucide-play')).toBeVisible();
    await expect.poll(() => playerState(page).then((state) => state.playing)).toBe(false);
    const paused = await playerState(page);
    expect(paused.track).toBe(secondTrack);
    expect(paused.position).toBeGreaterThan(2);

    await resume.click();
    await expect(pause).toBeEnabled();
    await expect.poll(() => playerState(page).then((state) => state.playing && !state.waiting)).toBe(true);
    const resumed = await playerState(page);
    expect(resumed.track).toBe(paused.track);
    expect(resumed.position).toBeGreaterThanOrEqual(paused.position);
    await expect.poll(() => playerState(page).then((state) => state.position), { timeout: 15_000 }).toBeGreaterThan(paused.position + 1);
    await expect(page).toHaveURL(/\/library\?tab=albums$/);
  } finally {
    releaseStream();
    await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
    await playElsewhere();
    if (added) {
      await page.goto(`/albums/${library.albums.Stellar}`);
      await remove.click();
      await expect(add).toBeVisible();
    }
  }
});
