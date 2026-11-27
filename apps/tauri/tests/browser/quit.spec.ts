import { expect, test } from '@playwright/test';
for (const width of [320, 1080]) {
  test(`settings can quit completely at ${width}px and cancel returns focus`, async ({ page }) => {
    await page.setViewportSize({ width, height: 560 });
    await page.route(/\/$|\/\?/, async (route) => {
      const response = await route.fetch();
      await route.fulfill({
        response,
        body: (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts'),
      });
    });
    await page.goto('/');
    await page
      .locator(width === 320 ? '.compact-nav' : '.sidebar')
      .getByRole('button', { name: width === 320 ? 'Settings' : 'Settings ⌘,', exact: true })
      .click();
    const quit = page.getByRole('button', { name: 'Quit Dringg Phone', exact: true });
    await quit.scrollIntoViewIfNeeded();
    await expect(quit).toBeVisible();
    await quit.click();
    const dialog = page.getByRole('dialog', { name: 'Quit Dringg Phone?' });
    await expect(dialog).toBeVisible();
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    await expect(quit).toBeFocused();
    await expect(page.locator('html')).not.toHaveAttribute('data-quit-requested', 'true');
    await quit.click();
    await page
      .getByRole('dialog', { name: 'Quit Dringg Phone?' })
      .getByRole('button', { name: 'Quit', exact: true })
      .click();
    await expect(page.locator('html')).toHaveAttribute('data-quit-requested', 'true');
  });
}
