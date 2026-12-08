import { AdminApi } from './support/api';
import { expect, test } from './support/test';

// The button on an album header shows the opinion held about it, and pressing
// it undoes that opinion rather than jumping to the opposite one.
test('takes back an ignored album without liking it', async ({ page, library }) => {
  await page.goto(`/albums/${library.albums.Matsuri}`);

  await page.getByRole('button', { name: 'Album actions' }).click();
  await page.getByRole('menuitem', { name: 'Ignore this album' }).click();
  await expect(page.getByRole('button', { name: 'Stop ignoring' })).toBeVisible();

  await page.getByRole('button', { name: 'Stop ignoring' }).click();
  await expect(page.getByRole('button', { name: 'Add', exact: true })).toBeVisible();

  await page.goto('/library?tab=albums');
  await expect(page.getByRole('link', { name: /Matsuri/ })).toHaveCount(0);
});

test('moving tracks to another album only leaves the source page when its last track is removed', async ({ page, library, baseURL }) => {
  if (!baseURL) {
    throw new Error('The browser scenario requires a configured baseURL');
  }
  const api = new AdminApi(baseURL);
  await api.signIn();
  const sourceName = 'Move source';
  const targetName = 'Move target';
  const titles = ['First move', 'Last move'];
  const artists = [library.artists['Couple N']];
  const source = await api.create('albums', { name: sourceName, artists });
  const target = await api.create('albums', { name: targetName, artists });

  try {
    for (const title of titles) {
      await api.create('tracks', { title, duration: 210, origin: `file:///e2e/${title}.flac`, source: 'local', availability: 'file', artists, album: source.id });
    }

    await page.goto(`/albums/${source.id}`);
    for (const [index, title] of titles.entries()) {
      const row = page.getByRole('row').filter({ hasText: title });
      await row.getByRole('button', { name: 'Track actions' }).click();
      await page.getByRole('menuitem', { name: 'Edit' }).click();
      const inspector = page.getByRole('dialog', { name: title });
      await inspector.getByLabel('Album', { exact: true }).click();
      await page.getByPlaceholder('Search or create an album…').fill(targetName);
      await page.getByRole('option', { name: new RegExp(targetName) }).click();
      await inspector.getByRole('button', { name: 'Save 1 change' }).click();
      await expect(inspector).toHaveCount(0);
      await expect(page).toHaveURL(new RegExp(`/albums/${index === 0 ? source.id : target.id}$`));
    }
  } finally {
    for (const title of titles) {
      const track = await api.first('tracks', `title = "${title}"`);
      if (track) {
        await api.delete('tracks', track.id as string);
      }
    }
    for (const name of [sourceName, targetName]) {
      const album = await api.first('albums', `name = "${name}"`);
      if (album) {
        await api.delete('albums', album.id as string);
      }
    }
  }
});

test('a save shows at once, closes the inspector, and is rolled back when the server refuses it', async ({ page, library, baseURL }) => {
  if (!baseURL) {
    throw new Error('The browser scenario requires a configured baseURL');
  }
  const api = new AdminApi(baseURL);
  await api.signIn();
  const sourceName = 'Pending move source';
  const missingName = 'Pending move removed target';
  const targetName = 'Pending move target';
  const title = 'Pending move track';
  const artists = [library.artists['Couple N']];
  const source = await api.create('albums', { name: sourceName, artists });
  const missing = await api.create('albums', { name: missingName, artists });
  const target = await api.create('albums', { name: targetName, artists });
  let releaseSave: (() => void) | undefined;

  try {
    await api.create('tracks', { title, duration: 210, origin: 'file:///e2e/pending-move.flac', source: 'local', availability: 'file', artists, album: source.id });
    let requestStarted: (() => void) | undefined;
    let started = new Promise<void>((resolve) => {
      requestStarted = resolve;
    });
    await page.route(
      (url) => url.pathname === '/api/tracks',
      async (route) => {
        if (route.request().method() !== 'PATCH') {
          await route.fallback();
          return;
        }
        requestStarted?.();
        await new Promise<void>((resolve) => {
          releaseSave = resolve;
        });
        await route.continue();
      },
    );

    await page.goto(`/albums/${source.id}`);
    const row = page.getByRole('row').filter({ hasText: title });
    const inspector = page.getByRole('dialog', { name: title });
    const isSave = (response: { url: () => string; request: () => { method: () => string } }) => new URL(response.url()).pathname === '/api/tracks' && response.request().method() === 'PATCH';
    const moveTo = async (name: string) => {
      await row.getByRole('button', { name: 'Track actions' }).click();
      await page.getByRole('menuitem', { name: 'Edit' }).click();
      await expect(inspector).toBeVisible();
      await inspector.getByLabel('Album', { exact: true }).click();
      await page.getByPlaceholder('Search or create an album…').fill(name);
      await page.getByRole('option', { name: new RegExp(name) }).click();
      await inspector.getByRole('button', { name: /^Save/ }).click();
    };

    // The chosen album is gone by the time the save reaches the server: the track leaves the page at once, then
    // comes back when the server refuses the move.
    await moveTo(missingName);
    await started;
    await expect(inspector).toHaveCount(0);
    await expect(row).toHaveCount(0);
    await api.delete('albums', missing.id as string);
    const failedResponse = page.waitForResponse(isSave);
    releaseSave?.();
    expect((await failedResponse).ok()).toBe(false);
    await expect(row).toHaveCount(1);
    await expect(page.locator('[data-sonner-toast][data-type="error"]')).toBeVisible();

    started = new Promise<void>((resolve) => {
      requestStarted = resolve;
    });
    await moveTo(targetName);
    await started;
    await expect(row).toHaveCount(0);
    const successResponse = page.waitForResponse(isSave);
    releaseSave?.();
    expect((await successResponse).ok()).toBe(true);
    await expect(page).toHaveURL(new RegExp(`/albums/${target.id}$`));
    await expect(page.getByRole('row').filter({ hasText: title })).toHaveCount(1);
  } finally {
    releaseSave?.();
    const track = await api.first('tracks', `title = "${title}"`);
    if (track) {
      await api.delete('tracks', track.id as string);
    }
    for (const name of [sourceName, missingName, targetName]) {
      const album = await api.first('albums', `name = "${name}"`);
      if (album) {
        await api.delete('albums', album.id as string);
      }
    }
  }
});

test('edits several selected tracks in one save', async ({ page, library, baseURL }) => {
  if (!baseURL) {
    throw new Error('The browser scenario requires a configured baseURL');
  }
  const api = new AdminApi(baseURL);
  await api.signIn();
  const albumName = 'Bulk edit album';
  const titles = ['Bulk edit 1', 'Bulk edit 2', 'Bulk edit 3'];
  const artists = [library.artists['Couple N']];
  const album = await api.create('albums', { name: albumName, artists });

  try {
    for (const title of titles) {
      await api.create('tracks', { title, duration: 210, origin: `file:///e2e/${title}.flac`, source: 'local', availability: 'file', artists, album: album.id });
    }

    await page.goto(`/albums/${album.id}`);
    await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0);
    const bar = page.getByRole('region', { name: 'Selection' });
    await expect(bar).toHaveCount(0);
    await page.getByRole('button', { name: 'Album actions' }).click();
    await page.getByRole('menuitem', { name: 'Select tracks' }).click();
    await expect(bar).toContainText('Select tracks');
    await page.getByRole('checkbox', { name: `Select ${titles[0]}` }).click();
    await page
      .getByRole('row')
      .filter({ hasText: titles[2] })
      .getByText(titles[2])
      .click({ modifiers: ['Shift'] });
    await expect(bar).toContainText('3 selected');

    await bar.getByRole('button', { name: 'Edit' }).click();
    const inspector = page.getByRole('dialog', { name: '3 tracks' });
    await expect(inspector.getByLabel('Title', { exact: true })).toHaveAttribute('placeholder', 'Multiple values');
    await inspector.getByLabel('Year', { exact: true }).fill('1999');
    await inspector.getByRole('button', { name: 'Save 1 change' }).click();
    await expect(inspector).toHaveCount(0);
    await expect(bar).toContainText('Select tracks');
    await bar.getByRole('button', { name: 'Done' }).click();
    await expect(bar).toHaveCount(0);
    await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0);

    for (const title of titles) {
      await expect.poll(async () => ((await api.first('tracks', `title = "${title}"`))?.metadata as { year?: number } | undefined)?.year).toBe(1999);
    }
  } finally {
    for (const title of titles) {
      const track = await api.first('tracks', `title = "${title}"`);
      if (track) {
        await api.delete('tracks', track.id as string);
      }
    }
    await api.delete('albums', album.id as string);
  }
});

test('checking a track outside edit mode starts a selection that ends with it', async ({ page, library, baseURL }) => {
  if (!baseURL) {
    throw new Error('The browser scenario requires a configured baseURL');
  }
  const api = new AdminApi(baseURL);
  await api.signIn();
  const artists = [library.artists['Couple N']];
  const album = await api.create('albums', { name: 'Implicit selection album', artists });
  const title = 'Implicit selection track';

  try {
    await api.create('tracks', { title, duration: 210, origin: 'file:///e2e/implicit.flac', source: 'local', availability: 'file', artists, album: album.id });
    await page.goto(`/albums/${album.id}`);
    const bar = page.getByRole('region', { name: 'Selection' });
    const checkbox = page.getByRole('checkbox', { name: `Select ${title}` });

    await page.getByRole('row').filter({ hasText: title }).hover();
    await checkbox.click();
    await expect(bar).toContainText('1 selected');
    await expect(checkbox).toBeChecked();

    await checkbox.click();
    await expect(bar).toHaveCount(0);
  } finally {
    const track = await api.first('tracks', `title = "${title}"`);
    if (track) {
      await api.delete('tracks', track.id as string);
    }
    await api.delete('albums', album.id as string);
  }
});
