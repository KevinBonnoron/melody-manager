import { AdminApi } from './support/api';
import { expect, test } from './support/test';

test('concurrent profile edits merge individual choices and reject invalid patches atomically', async ({ baseURL }) => {
  const api = new AdminApi(baseURL as string);
  await api.signIn();
  const email = `preferences-${crypto.randomUUID()}@melody.test`;
  const password = 'preferences-password';
  const user = await api.create('users', { email, password, passwordConfirm: password, name: 'Listener' });
  const id = user.id as string;
  try {
    await Promise.all([api.update('users', id, { preferences: { appearance: { mode: 'system' } } }), api.update('users', id, { preferences: { appearance: { accent: 'cyan' } } }), api.update('users', id, { preferences: { playback: { progressCursor: false } } }), api.update('users', id, { name: 'Updated' })]);
    await expect(api.update('users', id, { preferences: { appearance: { mode: 'dark', accent: 'invalid' } } })).rejects.toThrow('400');
    expect(await api.first('users', `email = "${email}"`)).toMatchObject({
      name: 'Updated',
      preferences: { appearance: { mode: 'system', accent: 'cyan' }, playback: { progressCursor: false } },
    });
  } finally {
    await api.delete('users', id);
  }
});
