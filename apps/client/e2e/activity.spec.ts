import { expect, test } from './support/test';

test('Activity keeps deep links and browser history for both views', async ({ page }) => {
  await page.goto('/');
  const activity = page.getByRole('link', { name: 'Activity' });
  await activity.click();
  await expect(page).toHaveURL(/\/history$/);
  const nav = page.getByRole('navigation', { name: 'Activity' });
  const history = nav.getByRole('link', { name: 'History' });
  const stats = nav.getByRole('link', { name: 'Stats' });
  await expect(history).toHaveAttribute('aria-current', 'page');
  await expect(stats).toHaveAttribute('href', '/stats');
  const opened = page.context().waitForEvent('page');
  await stats.click({ modifiers: ['ControlOrMeta'] });
  const other = await opened;
  await expect(other).toHaveURL(/\/stats$/);
  await other.close();
  await expect(page).toHaveURL(/\/history$/);
  await stats.click();
  await expect(page).toHaveURL(/\/stats$/);
  await page.reload();
  await expect(stats).toHaveAttribute('aria-current', 'page');
  await expect(history).not.toHaveAttribute('aria-current', 'page');
  await expect(activity).toHaveAttribute('data-active', 'true');
  await page.goBack();
  await expect(history).toHaveAttribute('aria-current', 'page');
  await page.getByRole('button', { name: /E2E/ }).click();
  await page.getByRole('menuitem', { name: 'Shares' }).click();
  await expect(page).toHaveURL(/\/shares$/);
  await expect(page.getByRole('heading', { name: 'Shares' })).toBeVisible();
  await expect(stats).toHaveCount(0);
});

test('mobile keeps the History shortcut and closes the account menu when opening Shares', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 720 });
  await page.goto('/stats');
  const history = page.getByRole('navigation', { name: 'Activity' }).getByRole('link', { name: 'History' });
  await expect(history).toHaveAttribute('href', '/history');
  await page.locator('nav[data-bottom-nav]').getByRole('link', { name: 'History' }).click();
  await expect(history).toHaveAttribute('aria-current', 'page');
  const sidebar = page.getByRole('dialog', { name: 'Sidebar' });
  await page.getByRole('button', { name: 'Toggle Sidebar' }).click();
  await sidebar.getByRole('button', { name: /E2E/ }).click();
  await page.getByRole('menuitem', { name: 'Shares' }).click();
  await expect(sidebar).toBeHidden();
  await expect(page.getByRole('heading', { name: 'Shares' })).toBeVisible();
});
