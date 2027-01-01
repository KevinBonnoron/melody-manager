import { account } from '../playwright.config';
import { AdminApi } from './support/api';
import { authorization, playerState, SILENCE_WAV } from './support/playback';
import { expect, test } from './support/test';

type Heard = { level?: number; on?: string; loaded?: string };

// Turns the setting on in the session the browser starts from, and notes in
// order every stream loaded and every level set, with the stream it is set on.
const WATCH = `
  const key = 'pb_auth_melody-manager';
  const session = JSON.parse(localStorage.getItem(key) ?? '{}');
  if (session.record) {
    session.record.normalizeLoudness = true;
    localStorage.setItem(key, JSON.stringify(session));
  }

  window.heard = [];
  const elements = new Map();
  const connect = AudioNode.prototype.connect;
  AudioNode.prototype.connect = function (...args) {
    if (this.mediaElement && args[0].gain) {
      elements.set(args[0].gain, this.mediaElement);
    }
    return connect.apply(this, args);
  };
  for (const name of ['setValueAtTime', 'setTargetAtTime']) {
    const original = AudioParam.prototype[name];
    AudioParam.prototype[name] = function (...args) {
      window.heard.push({ level: args[0], on: elements.get(this)?.src });
      return original.apply(this, args);
    };
  }
  const src = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, 'src');
  Object.defineProperty(HTMLMediaElement.prototype, 'src', {
    ...src,
    set(value) {
      window.heard.push({ loaded: value });
      src.set.call(this, value);
    },
  });
`;

// The record names the next track before its stream can be loaded. The track
// still playing meanwhile has to keep its own level, or a loud one is boosted
// as if it were the quiet one that follows.
test('the level changes with the track loaded, not with the one the record names', async ({ page, baseURL, library }) => {
  test.setTimeout(90_000);

  const api = new AdminApi(baseURL as string);
  await api.signIn();
  const loud = (await api.first('tracks', 'title = "Stella Magica"')).id as string;
  const quiet = (await api.first('tracks', 'title = "Thank You Summer"')).id as string;
  const user = (await api.first('users', `email = "${account.email}"`)).id as string;
  await api.update('tracks', loud, { loudness: -8, loudnessPeak: 0 });
  await api.update('tracks', quiet, { loudness: -40, loudnessPeak: -30 });
  await api.update('users', user, { normalizeLoudness: true });

  await page.addInitScript(WATCH);
  await page.route('**/api/tracks/*/stream?**', (route) => route.fulfill({ body: SILENCE_WAV, contentType: 'audio/wav' }));
  await page.route(`**/api/stream-token?track=${quiet}`, async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 2_000));
    await route.continue();
  });

  await page.goto(`/albums/${library.albums.Stellar}`);
  const headers = await authorization(page);
  await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });

  try {
    await page.getByRole('row').filter({ hasText: 'Stella Magica' }).getByText('Stella Magica', { exact: true }).click();
    await expect.poll(() => playerState(page).then((state) => state.playing && !state.waiting && state.track), { timeout: 15_000 }).toBe(loud);

    const heard = () => page.evaluate<Heard[]>('window.heard');
    const before = (await heard()).length;
    await page.request.post('/api/player/next', { headers });
    await expect.poll(async () => (await heard()).slice(before).some((event) => event.loaded?.includes(quiet)), { timeout: 15_000 }).toBe(true);
    const levelsOf = async (track: string, from = 0) => (await heard()).slice(from).flatMap((event) => (event.level !== undefined && event.on?.includes(track) ? [event.level] : []));
    await expect.poll(async () => (await levelsOf(quiet)).at(-1)).toBeGreaterThan(1);

    expect((await levelsOf(loud)).at(-1)).toBeLessThan(1);
    expect((await levelsOf(loud, before)).every((level) => level < 1)).toBe(true);
  } finally {
    await page.request.post('/api/player/devices', { headers, data: { deviceIds: [] } });
    await api.update('users', user, { normalizeLoudness: false });
  }
});
