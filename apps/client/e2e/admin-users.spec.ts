import { expect, test } from './support/test';

test('an administrator creates, edits and deletes a user', async ({ page }) => {
  await page.goto('/admin/users');

  await page.getByRole('button', { name: 'Create user' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Name').fill('Managed E2E');
  await dialog.getByLabel('Email address').fill('managed-e2e@melody.test');
  await dialog.getByLabel('Password', { exact: true }).fill('managed-e2e-password');
  // An unconfirmed password is one typo away from an account nobody can sign in to.
  await expect(dialog.getByRole('button', { name: 'Create', exact: true })).toBeDisabled();
  await dialog.getByLabel('Confirm password').fill('managed-e2e-password');
  await dialog.getByRole('button', { name: 'Create', exact: true }).click();

  await expect(page.getByText('Managed E2E has been created')).toBeVisible();
  const row = page.getByRole('row', { name: /managed-e2e@melody\.test/ });
  await expect(row).toBeVisible();

  await row.getByRole('button', { name: 'Edit' }).click();
  const save = dialog.getByRole('button', { name: 'Save' });
  await expect(save).toBeDisabled();
  await dialog.getByLabel('Name').fill('Managed account');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: 'Keep editing' }).click();
  await expect(dialog.getByLabel('Name')).toHaveValue('Managed account');
  await dialog.getByLabel('Name').press('Enter');
  await expect(row).toContainText('Managed account');
  await row.getByRole('button', { name: 'Delete' }).click();
  const confirm = page.getByRole('dialog');
  await expect(confirm.getByText('Delete Managed account?')).toBeVisible();
  await confirm.getByRole('button', { name: 'Delete' }).click();

  await expect(page.getByText('Managed account has been deleted')).toBeVisible();
  await expect(row).toHaveCount(0);
});

test('repeated Back keeps the draft until an explicit choice and replays one traversal', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('link', { name: 'Library', exact: true }).click();
  await expect(page).toHaveURL(/\/library$/);
  await page.getByRole('link', { name: 'Users', exact: true }).click();
  await page.getByRole('button', { name: 'Create user' }).click();
  const name = page.getByRole('dialog').getByLabel('Name');
  await name.fill('Unfinished account');
  const prompt = page.getByRole('alertdialog');
  for (const choice of ['Keep editing', 'Discard']) {
    await page.goBack();
    await expect(prompt).toBeVisible();
    await expect(page).toHaveURL(/\/admin\/users$/);
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/users$/);
    await prompt.getByRole('button', { name: choice, exact: true }).click();
    if (choice === 'Keep editing') {
      await expect(name).toHaveValue('Unfinished account');
      await expect(page).toHaveURL(/\/admin\/users$/);
    }
  }
  await expect(page).toHaveURL(/\/library$/);
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('discarding a new account clears its draft without creating it', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 560 });
  await page.goto('/admin/users');
  const create = page.getByRole('button', { name: 'Create user' });
  await create.click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Email address').fill('discard@melody.test');
  await dialog.getByLabel('Password', { exact: true }).fill('discard-this-password');
  await expect.poll(() => dialog.boundingBox()).toEqual({ x: 0, y: 0, width: 390, height: 560 });
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeInViewport({ ratio: 1 });
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await page.getByRole('button', { name: 'Discard', exact: true }).click();
  await expect(page.getByRole('row', { name: /discard@melody.test/ })).toHaveCount(0);
  await create.click();
  await expect(dialog.getByLabel('Email address')).toHaveValue('');
  await expect(dialog.getByLabel('Password', { exact: true })).toHaveValue('');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
});
