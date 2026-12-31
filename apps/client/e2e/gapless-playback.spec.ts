import type { Page } from '@playwright/test';
import { account } from '../playwright.config';
import { AdminApi } from './support/api';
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

    // Played through to its fade, the first track counts as finished.
    const headers = await authorization(page);
    const filter = encodeURIComponent(`track = "${first}"`);
    await expect
      .poll(async () => {
        const plays = await page.request.get(`/api/collections/track_plays/records?sort=-created&perPage=1&filter=${filter}`, { headers });
        return ((await plays.json()) as { items: { completed: boolean }[] }).items[0]?.completed;
      })
      .toBe(true);
    await expect.poll(() => playerState(page).then((state) => state.playing && !state.waiting), { timeout: 1_500 }).toBe(true);
  } finally {
    await restore();
  }
});

for (const width of [390, 1280]) {
  test(`the crossfade can be set from the profile at ${width} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await page.goto('/profile');
    await page.getByRole('button', { name: 'Playback', exact: true }).click();
    const slider = page.getByRole('slider', { name: 'Crossfade' });
    await slider.focus();
    await slider.press('ArrowRight');
    await slider.press('ArrowRight');
    await expect(page.getByText('2 seconds')).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem('melody-manager-crossfade'))).toBe('2');
  });
}

// iOS takes a level and puts it back a moment later.
const LOCK_VOLUME = `
  const volume = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, 'volume');
  Object.defineProperty(HTMLMediaElement.prototype, 'volume', {
    ...volume,
    set(value) {
      volume.set.call(this, value);
      setTimeout(() => volume.set.call(this, 1), 0);
    },
  });
`;

test('the crossfade is not offered where the page cannot set the volume', async ({ page }) => {
  await page.addInitScript(LOCK_VOLUME);
  await page.goto('/profile');
  await page.getByRole('button', { name: 'Playback', exact: true }).click();
  await expect(page.getByRole('switch').first()).toBeVisible();
  await page.waitForTimeout(500);
  await expect(page.getByRole('slider', { name: 'Crossfade' })).toHaveCount(0);
});

const WATCH_ROUTING = `
  const session = JSON.parse(localStorage.getItem('pb_auth_melody-manager') ?? '{}');
  if (session.record) {
    session.record.normalizeLoudness = true;
    localStorage.setItem('pb_auth_melody-manager', JSON.stringify(session));
  }
  const routed = new Map();
  window.starts = [];
  const source = AudioContext.prototype.createMediaElementSource;
  AudioContext.prototype.createMediaElementSource = function (element) {
    routed.set(element, this);
    return source.call(this, element);
  };
  const play = HTMLMediaElement.prototype.play;
  HTMLMediaElement.prototype.play = function () {
    const elements = [...routed.keys()];
    window.starts.push({ element: elements.indexOf(this), context: [...new Set(routed.values())].indexOf(routed.get(this)), cors: this.crossOrigin });
    return play.call(this);
  };
`;

test('each element goes through its own gain before it plays', async ({ page, baseURL, library }) => {
  test.setTimeout(90_000);

  const api = new AdminApi(baseURL as string);
  await api.signIn();
  const user = (await api.first('users', `email = "${account.email}"`)).id as string;
  await api.update('users', user, { normalizeLoudness: true });

  await page.addInitScript(() => localStorage.setItem('melody-manager-crossfade', '3'));
  await page.addInitScript(WATCH_ROUTING);
  const audio = silence(8);
  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: audio, contentType: 'audio/wav' }));

  await page.goto(`/albums/${library.albums.Stellar}`);
  const { second, restore } = await stellar(page, library.albums.Stellar, library.albums.Matsuri);
  try {
    await page.getByRole('row').filter({ hasText: 'Stella Magica' }).getByText('Stella Magica', { exact: true }).click();
    await expect.poll(() => playerState(page).then((state) => state.track), { timeout: 30_000 }).toBe(second);

    const starts = await page.evaluate<{ element: number; context: number; cors: string }[]>('window.starts');
    expect(new Set(starts.map((start) => start.element))).toEqual(new Set([0, 1]));
    expect(starts.every((start) => start.context === 0 && start.cors === 'anonymous')).toBe(true);
  } finally {
    await restore();
    await api.update('users', user, { normalizeLoudness: false });
  }
});
