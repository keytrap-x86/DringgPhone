import { test, expect } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
test.beforeEach(async ({ page }) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  page.on('close', () => expect(errors).toEqual([]));
  await page.route('**/', async (route) => {
    const response = await route.fetch();
    const html = (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts');
    await route.fulfill({ response, body: html });
  });
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Ready when you are' })).toBeVisible();
});
test('empty phone cannot place calls and account dialog is reachable', async ({ page }) => {
  await page.getByRole('textbox', { name: 'Number or SIP address' }).fill('1234');
  await expect(page.getByRole('button', { name: 'Call', exact: true })).toBeDisabled();
  await page.getByRole('button', { name: 'Add an account', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'Add account' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
});
test('contact form persists through IPC and cancellation restores focus', async ({ page }) => {
  await page.getByRole('button', { name: 'Contacts ⌘4', exact: true }).click();
  const trigger = page.getByRole('button', { name: 'Add contact', exact: true }).first();
  await trigger.click();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Test contact');
  await page
    .getByRole('textbox', { name: 'Address', exact: true })
    .fill('sip:test@example.invalid');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Test contact', { exact: true })).toBeVisible();
  await trigger.click();
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(trigger).toBeFocused();
});
for (const theme of ['light', 'dark'] as const) {
  test(`${theme} shell and settings have no serious accessibility violations`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: theme });
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    const dial = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
      .analyze();
    expect(
      dial.violations.map((v) => ({
        id: v.id,
        impact: v.impact,
        nodes: v.nodes.map((n) => n.target),
      })),
    ).toEqual([]);
    await page.getByRole('button', { name: 'Settings ⌘,', exact: true }).click();
    const settings = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
      .analyze();
    expect(
      settings.violations.map((v) => ({
        id: v.id,
        impact: v.impact,
        nodes: v.nodes.map((n) => n.target),
      })),
    ).toEqual([]);
    await page.screenshot({ path: `test-results/settings-${theme}.png`, fullPage: true });
  });
}
test('760 by 540 layout fits and preferences switch with keyboard', async ({ page }) => {
  await page.setViewportSize({ width: 760, height: 540 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(760);
  await page.screenshot({ path: 'test-results/dial-compact.png', fullPage: true });
  await page.getByRole('button', { name: 'Settings ⌘,', exact: true }).click();
  const control = page.getByRole('switch', { name: 'Incoming calls', exact: true });
  await control.focus();
  await page.keyboard.press('Space');
  await expect(control).toHaveAttribute('aria-checked', 'false');
  await page.getByRole('combobox', { name: 'Theme', exact: true }).click();
  await page.getByRole('option', { name: 'Dark', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
});

test('account form gates insecure media, saves through IPC and clears the password', async ({
  page,
}) => {
  await page.getByRole('button', { name: 'Add an account', exact: true }).click();
  await page.getByRole('textbox', { name: 'Display name', exact: true }).fill('Test SIP account');
  await page.getByRole('textbox', { name: 'Username', exact: true }).fill('test-user');
  await page.getByRole('textbox', { name: 'Server', exact: true }).fill('sip.example.invalid');
  await page.getByLabel('Password', { exact: true }).fill('test-only-placeholder');
  await expect(page.getByLabel('Password', { exact: true })).toHaveAttribute('data-agent-secret');
  await page.getByRole('combobox', { name: 'Media encryption', exact: true }).click();
  await page.getByRole('option', { name: 'Required', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
  await page.getByRole('switch', { name: 'I accept this risk' }).click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Test SIP account', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Edit account Test SIP account' }).click();
  await expect(page.getByLabel('Password', { exact: true })).toHaveValue('');
  expect(
    await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage })),
  ).not.toContain('test-only-placeholder');
  await page.keyboard.press('Escape');
});

for (const viewport of [
  { width: 380, height: 680 },
  { width: 320, height: 560 },
  { width: 320, height: 480 },
]) {
  for (const theme of ['light', 'dark'] as const) {
    test(`${viewport.width}x${viewport.height} ${theme} phone fits dial, navigation and editors`, async ({
      page,
    }) => {
      await page.setViewportSize(viewport);
      await page.emulateMedia({ colorScheme: theme });
      const nav = page.locator('.compact-nav');
      await expect(nav).toBeVisible();
      await expect(nav.getByRole('button')).toHaveCount(5);
      for (const light of await page.locator('.traffic-lights .traffic').all()) {
        const bounds = await light.boundingBox();
        expect(bounds).not.toBeNull();
        expect(Math.abs(bounds!.width - bounds!.height)).toBeLessThanOrEqual(1);
      }
      const assertFits = async () => {
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
          viewport.width,
        );
        expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(
          viewport.height,
        );
      };
      await assertFits();
      const call = page.getByRole('button', { name: 'Call', exact: true });
      await expect(call).toBeInViewport({ ratio: 1 });
      for (const key of ['1', '9', '*', '#'])
        await expect(page.getByRole('button', { name: key, exact: true })).toBeInViewport({
          ratio: 1,
        });
      for (const item of await nav.getByRole('button').all())
        await expect(item).toBeInViewport({ ratio: 1 });
      await page.screenshot({
        path: `test-results/phone-${viewport.width}x${viewport.height}-${theme}-dial.png`,
      });
      await nav.getByRole('button', { name: 'Settings', exact: true }).click();
      await assertFits();
      await page.getByRole('combobox', { name: 'Theme', exact: true }).click();
      await expect(page.getByRole('option', { name: 'Dark', exact: true })).toBeInViewport();
      await page.keyboard.press('Escape');
      await page.screenshot({
        path: `test-results/phone-${viewport.width}x${viewport.height}-${theme}-settings.png`,
      });
      const accessibility = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
        .analyze();
      expect(
        accessibility.violations.map((v) => ({ id: v.id, nodes: v.nodes.map((n) => n.target) })),
      ).toEqual([]);
      await page.getByRole('tab', { name: 'Audio', exact: true }).click();
      const microphone = page.getByRole('combobox', { name: 'Microphone', exact: true });
      await expect(microphone).toContainText('System default (MacBook Pro Microphone)');
      await expect(page.getByRole('combobox', { name: 'Speaker', exact: true })).toContainText(
        'System default (MacBook Pro Speakers)',
      );
      for (const value of await page.locator('.audio-device-field .select-value').all()) {
        expect(await value.evaluate((el) => el.scrollHeight <= el.clientHeight + 1)).toBe(true);
        expect(await value.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
      }
      const devicePanel = await page.locator('.audio-device-panel').boundingBox();
      const systemAction = await page
        .getByRole('button', { name: 'Open System Settings', exact: true })
        .boundingBox();
      expect(devicePanel).not.toBeNull();
      expect(systemAction).not.toBeNull();
      expect(systemAction!.y - (devicePanel!.y + devicePanel!.height)).toBeGreaterThanOrEqual(8);
      await assertFits();
      await page.screenshot({
        path: `test-results/phone-${viewport.width}x${viewport.height}-${theme}-audio.png`,
      });
      const audioAccessibility = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
        .analyze();
      expect(
        audioAccessibility.violations.map((v) => ({
          id: v.id,
          nodes: v.nodes.map((n) => n.target),
        })),
      ).toEqual([]);
      await microphone.click();
      await page
        .getByRole('option', { name: 'Focusrite Scarlett USB Microphone', exact: true })
        .click();
      await expect(microphone).toContainText('Focusrite Scarlett USB Microphone');
      await nav.getByRole('button', { name: 'Contacts', exact: true }).click();
      await page.getByRole('button', { name: 'Add contact', exact: true }).first().click();
      const editor = page.getByRole('dialog', { name: 'Add contact' });
      await expect(editor).toBeInViewport({ ratio: 1 });
      expect(await editor.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
      await page
        .getByRole('textbox', { name: 'Name', exact: true })
        .fill('A long contact name for the compact phone');
      await page
        .getByRole('textbox', { name: 'Address', exact: true })
        .fill('sip:long-contact-address@example.invalid');
      await page.getByRole('button', { name: 'Save', exact: true }).click();
      await assertFits();
      await expect(
        page.getByRole('button', {
          name: 'Edit contact A long contact name for the compact phone',
        }),
      ).toBeVisible();
      await nav.getByRole('button', { name: 'Settings', exact: true }).click();
      await page.getByRole('tab', { name: 'Accounts' }).click();
      await page.getByRole('button', { name: 'Add account', exact: true }).first().click();
      const accountEditor = page.getByRole('dialog', { name: 'Add account' });
      await expect(accountEditor).toBeInViewport({ ratio: 1 });
      expect(await accountEditor.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
      await page.getByRole('button', { name: 'Cancel', exact: true }).click();
      await expect(nav).toBeInViewport({ ratio: 1 });
    });
  }
}
