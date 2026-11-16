import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';

test.beforeEach(async ({ page }) => {
  await page.route(/\/$|\/\?/, async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      response,
      body: (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts'),
    });
  });
});

for (const height of [480, 560]) {
  for (const language of ['en', 'fr'] as const) {
    for (const theme of ['light', 'dark'] as const) {
      test(`availability and contact presence fit 320x${height} ${language} ${theme}`, async ({
        page,
      }) => {
        await page.setViewportSize({ width: 320, height });
        await page.emulateMedia({ colorScheme: theme });
        await page.goto('/?presence=all');
        const nav = page.locator('.compact-nav');
        for (const key of ['1', '9', '*', '#'])
          await expect(page.getByRole('button', { name: key, exact: true })).toBeInViewport({
            ratio: 1,
          });
        await expect(page.getByRole('button', { name: 'Call', exact: true })).toBeInViewport({
          ratio: 1,
        });
        for (const item of await nav.getByRole('button').all())
          await expect(item).toBeInViewport({ ratio: 1 });
        if (language === 'fr') {
          await nav.getByRole('button', { name: 'Settings', exact: true }).click();
          await page.getByRole('combobox', { name: 'Language', exact: true }).click();
          await page.getByRole('option', { name: 'Français', exact: true }).click();
        }
        const french = language === 'fr';
        const control = page.getByRole('combobox', {
          name: french ? 'Ma disponibilité' : 'My availability',
          exact: true,
        });
        await expect(control).toContainText(french ? 'Disponible' : 'Available');
        await expect(page.locator('.connection-state')).toHaveText(
          french ? 'Non connecté' : 'Not connected',
        );
        await expect(page.locator('.availability')).toHaveAttribute('data-reachable', 'false');
        await expect(control).toBeInViewport({ ratio: 1 });
        await control.focus();
        await page.keyboard.press('Enter');
        for (const label of french
          ? ['Disponible', 'Occupé', 'Absent', 'Ne pas déranger']
          : ['Available', 'Busy', 'Away', 'Do not disturb']) {
          await expect(page.getByRole('option', { name: label, exact: true })).toBeInViewport({
            ratio: 1,
          });
        }
        await page.keyboard.press('End');
        await page.keyboard.press('Enter');
        await expect(control).toContainText(french ? 'Ne pas déranger' : 'Do not disturb');
        await expect(control).toBeFocused();
        await control.press('Enter');
        await page.keyboard.press('Home');
        await page.keyboard.press('Escape');
        await expect(control).toContainText(french ? 'Ne pas déranger' : 'Do not disturb');
        await expect(control).toBeFocused();
        await nav.getByRole('button', { name: 'Contacts', exact: true }).click();
        for (const [status, label] of Object.entries(
          french
            ? {
                unknown: 'Inconnu',
                available: 'Disponible',
                busy: 'Occupé',
                away: 'Absent',
                offline: 'Hors ligne',
              }
            : {
                unknown: 'Unknown',
                available: 'Available',
                busy: 'Busy',
                away: 'Away',
                offline: 'Offline',
              },
        )) {
          const row = page.locator('.contact-row').filter({ hasText: `Contact ${status}` });
          await expect(row.locator('.contact-presence')).toHaveText(label);
          await expect(row.locator('.contact-presence')).toHaveAttribute('data-presence', status);
        }
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
        expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(height);
        await page.screenshot({
          path: `test-results/availability-320x${height}-${language}-${theme}.png`,
        });
        const add = page
          .getByRole('button', { name: french ? 'Ajouter un contact' : 'Add contact', exact: true })
          .first();
        await add.click();
        const dialog = page.getByRole('dialog');
        const save = dialog.getByRole('button', {
          name: french ? 'Enregistrer' : 'Save',
          exact: true,
        });
        const cancel = dialog.getByRole('button', {
          name: french ? 'Annuler' : 'Cancel',
          exact: true,
        });
        await expect(save).toBeInViewport({ ratio: 1 });
        await expect(cancel).toBeInViewport({ ratio: 1 });
        await expect(save).toBeDisabled();
        const result = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
          .analyze();
        expect(
          result.violations.map((violation) => ({
            id: violation.id,
            nodes: violation.nodes.map((node) => node.target),
          })),
        ).toEqual([]);
        await cancel.click();
        await expect(add).toBeFocused();
      });
    }
  }
}

test('registered accounts, a running engine and an online path are required for the connection indicator', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 480 });
  await page.goto('/?presence=connected');
  await expect(page.locator('.connection-state')).toHaveText('Connected');
  await expect(page.locator('.availability')).toHaveAttribute('data-reachable', 'true');
  await page.goto('/?presence=all');
  await expect(page.locator('.connection-state')).toHaveText('Not connected');
  await expect(page.locator('.availability')).toHaveAttribute('data-reachable', 'false');
});
