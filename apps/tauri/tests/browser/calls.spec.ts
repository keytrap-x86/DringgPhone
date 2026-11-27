import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
test.beforeEach(async ({ page }) => {
  await page.route('**/*', async (route) => {
    if (!route.request().isNavigationRequest()) return route.continue();
    const response = await route.fetch();
    await route.fulfill({
      response,
      body: (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts'),
    });
  });
});
for (const theme of ['light', 'dark'] as const) {
  test(`call window controls, keypad, contact transfer and audio at minimum size in ${theme}`, async ({
    page,
  }) => {
    const errors: string[] = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.setViewportSize({ width: 320, height: 480 });
    await page.goto(`/?window=call&calls=active&theme=${theme}`);
    await expect(page.getByRole('heading', { name: '600', exact: true })).toBeVisible();
    await expect(page.getByRole('navigation')).toHaveCount(0);
    const mute = page.getByRole('button', { name: 'Mute', exact: true });
    await mute.focus();
    await page.keyboard.press('Space');
    await expect(mute).toHaveAttribute('aria-pressed', 'true');
    await page.getByRole('button', { name: 'Dial pad', exact: true }).click();
    for (const digit of ['1', '*', '#'])
      await page.getByRole('button', { name: digit, exact: true }).click();
    await page.keyboard.press('9');
    await page.screenshot({ path: `test-results/call-window-keypad-${theme}.png`, fullPage: true });
    await page.getByRole('button', { name: 'Hold', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Dial pad', exact: true })).toBeDisabled();
    await expect(page.getByRole('button', { name: '1', exact: true })).toHaveCount(0);
    await page.getByRole('button', { name: 'Resume', exact: true }).click();
    const transfer = page.getByRole('button', { name: 'Transfer', exact: true });
    await transfer.click();
    const dialog = page.getByRole('dialog', { name: 'Transfer call', exact: true });
    await expect(dialog).toBeInViewport({ ratio: 1 });
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await expect(dialog.getByRole('button', { name: 'Transfer', exact: true })).toBeDisabled();
    await dialog.getByRole('combobox', { name: 'Contact', exact: true }).click();
    await page
      .getByRole('option', { name: 'Alice Martin · sip:602@example.invalid', exact: true })
      .click();
    await expect(dialog.getByRole('textbox', { name: 'Destination' })).toHaveValue(
      'sip:602@example.invalid',
    );
    const accessibility = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
      .analyze();
    expect(
      accessibility.violations.map((v) => ({ id: v.id, nodes: v.nodes.map((n) => n.target) })),
    ).toEqual([]);
    await page.screenshot({ path: `test-results/call-window-transfer-${theme}.png` });
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(transfer).toBeFocused();
    await page.getByRole('button', { name: 'Audio devices', exact: true }).click();
    await page.getByRole('combobox', { name: 'Speaker', exact: true }).click();
    await page
      .getByRole('option', { name: 'Focusrite Scarlett USB Speakers', exact: true })
      .click();
    await expect(page.getByRole('combobox', { name: 'Speaker', exact: true })).toContainText(
      'Focusrite Scarlett USB Speakers',
    );
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(480);
    expect(errors).toEqual([]);
  });
}
test('supervised consultation can be cancelled, then completed after a new consultation', async ({
  page,
}) => {
  await page.setViewportSize({ width: 380, height: 660 });
  await page.goto('/?window=call&calls=active');
  for (const finish of ['cancel', 'complete']) {
    await page.getByRole('button', { name: 'Transfer', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Transfer call' });
    await dialog.getByRole('radio', { name: 'Supervised transfer' }).check();
    await dialog.getByRole('textbox', { name: 'Destination' }).fill('602');
    await dialog.getByRole('button', { name: 'Call to consult' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByText('Speak privately, then complete the transfer.')).toBeVisible();
    await page.screenshot({ path: `test-results/call-window-consultation-${finish}.png` });
    await page
      .getByRole('button', { name: finish === 'cancel' ? 'Return to caller' : 'Complete transfer' })
      .click();
  }
  await expect(page.getByText('ended', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Dismiss', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'No active calls' })).toBeVisible();
});
test('incoming popout answers and hangs up without workspace navigation', async ({ page }) => {
  await page.goto('/?window=call&calls=incoming&language=fr');
  await page.getByRole('button', { name: 'Répondre', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Couper le micro', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Raccrocher', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Raccrocher', exact: true })).toHaveCount(0);
  await expect(page.getByRole('navigation')).toHaveCount(0);
});
