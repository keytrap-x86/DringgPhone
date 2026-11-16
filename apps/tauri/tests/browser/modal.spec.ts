import { expect, test } from '@playwright/test';
for (const height of [480, 560]) {
  for (const language of ['en', 'fr'] as const) {
    for (const theme of ['light', 'dark'] as const) {
      test(`account footer stays visible at 320x${height} ${language} ${theme}`, async ({
        page,
      }) => {
        await page.setViewportSize({ width: 320, height });
        await page.emulateMedia({ colorScheme: theme });
        await page.route('**/', async (route) => {
          const response = await route.fetch();
          await route.fulfill({
            response,
            body: (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts'),
          });
        });
        await page.goto('/');
        const nav = page.locator('.compact-nav');
        await nav.getByRole('button', { name: 'Settings', exact: true }).click();
        if (language === 'fr') {
          await page.getByRole('combobox', { name: 'Language', exact: true }).click();
          await page.getByRole('option', { name: 'Français', exact: true }).click();
        }
        const text =
          language === 'fr'
            ? {
                accounts: 'Comptes',
                add: 'Ajouter un compte',
                user: 'Identifiant',
                server: 'Serveur',
                cancel: 'Annuler',
                save: 'Enregistrer',
                advanced: 'Réglages avancés',
                auth: 'Identifiant d’authentification',
              }
            : {
                accounts: 'Accounts',
                add: 'Add account',
                user: 'Username',
                server: 'Server',
                cancel: 'Cancel',
                save: 'Save',
                advanced: 'Advanced settings',
                auth: 'Authentication username',
              };
        await page.getByRole('tab', { name: text.accounts }).click();
        const trigger = page.getByRole('button', { name: text.add, exact: true }).first();
        await trigger.click();
        const dialog = page.getByRole('dialog', { name: text.add });
        const cancel = dialog.getByRole('button', { name: text.cancel, exact: true });
        const save = dialog.getByRole('button', { name: text.save, exact: true });
        const assertFrame = async () => {
          await expect(dialog).toBeInViewport({ ratio: 1 });
          await expect(cancel).toBeInViewport({ ratio: 1 });
          await expect(save).toBeInViewport({ ratio: 1 });
          expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
          expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(height);
          expect(await dialog.evaluate((el) => el.scrollHeight <= el.clientHeight + 1)).toBe(true);
        };
        await assertFrame();
        await expect(save).toBeDisabled();
        await page.screenshot({
          path: `test-results/account-modal-320x${height}-${language}-${theme}.png`,
        });
        await dialog.getByText(text.advanced, { exact: true }).click();
        await dialog.getByRole('textbox', { name: text.auth, exact: true }).fill('test-auth');
        expect(await dialog.locator('.modal-body').evaluate((el) => el.scrollTop)).toBeGreaterThan(
          0,
        );
        await assertFrame();
        await dialog.getByRole('combobox', { name: 'Transport', exact: true }).click();
        await expect(page.getByRole('option', { name: 'TLS', exact: true })).toBeInViewport({
          ratio: 1,
        });
        await page.getByRole('option', { name: 'TLS', exact: true }).click();
        await assertFrame();
        await cancel.click();
        await expect(dialog).toHaveCount(0);
        await expect(trigger).toBeFocused();
        await trigger.click();
        await page.keyboard.press('Escape');
        await expect(dialog).toHaveCount(0);
        await expect(trigger).toBeFocused();
        await trigger.click();
        await dialog.getByRole('textbox', { name: text.user, exact: true }).fill('test-user');
        await dialog
          .getByRole('textbox', { name: text.server, exact: true })
          .fill('sip.example.invalid');
        await expect(save).toBeEnabled();
        await assertFrame();
        await save.click();
        await expect(dialog).toHaveCount(0);
        await expect(page.getByText('test-user', { exact: true })).toBeVisible();
      });
    }
  }
}
