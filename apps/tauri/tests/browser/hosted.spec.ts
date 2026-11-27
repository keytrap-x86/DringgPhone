import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { mkdirSync } from 'node:fs';
test.beforeEach(async ({ page }) => {
  await page.route(/\/$|\/\?/, async (route) => {
    const response = await route.fetch();
    await route.fulfill({
      response,
      body: (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts'),
    });
  });
});
for (const language of ['en', 'fr']) {
  for (const theme of ['light', 'dark']) {
    test(`compact destination handles reconnect and long names ${language} ${theme}`, async ({
      page,
    }) => {
      await page.setViewportSize({ width: 320, height: 560 });
      await page.addInitScript(
        ({ language, theme }) => {
          localStorage.setItem('dringg.language', language);
          localStorage.setItem('dringg.theme', theme);
        },
        { language, theme },
      );
      mkdirSync('../../build/master-device-notice-tests', { recursive: true });
      for (const state of ['unknown', 'long']) {
        await page.goto(`/?hosted=${state}&language=${language}&theme=${theme}`);
        const notice = page.getByLabel(
          language === 'fr' ? 'Réception des appels' : 'Incoming calls',
          { exact: true },
        );
        await expect(notice).toBeVisible();
        expect((await notice.boundingBox())!.height).toBeLessThanOrEqual(52);
        if (state === 'unknown') {
          await expect(notice).toContainText(language === 'fr' ? 'Reconnexion…' : 'Reconnecting…');
          await expect(notice.getByRole('button')).toHaveCount(0);
        } else {
          const destination = notice.locator('.master-destination');
          await expect(destination).toHaveAttribute('title', /Ordinateur du studio/);
          expect(
            await notice
              .locator('.master-destination-name')
              .evaluate((el) => el.scrollWidth > el.clientWidth),
          ).toBe(true);
          const options = notice.getByRole('button', {
            name: language === 'fr' ? 'Options de réception des appels' : 'Incoming call options',
          });
          await options.press('ArrowDown');
          await expect(page.getByRole('menuitem')).toBeFocused();
          await page.keyboard.press('Escape');
          await expect(options).toBeFocused();
        }
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
          true,
        );
        await page.screenshot({
          path: `../../build/master-device-notice-tests/tauri-compact-${state}-${language}-${theme}.png`,
        });
      }
    });
    test(`automatic hosted master fits 320px ${language} ${theme}`, async ({ page }) => {
      await page.setViewportSize({ width: 320, height: 560 });
      await page.addInitScript(
        ({ language, theme }) => {
          localStorage.setItem('dringg.settingsSection', 'accounts');
          localStorage.setItem('dringg.language', language);
          localStorage.setItem('dringg.theme', theme);
        },
        { language, theme },
      );
      await page.goto(`/?hosted=master&language=${language}&theme=${theme}`);
      await page
        .locator('.compact-nav')
        .getByRole('button', { name: language === 'fr' ? 'Réglages' : 'Settings', exact: true })
        .click();
      await expect(page.getByText(/Studio computer/)).toBeVisible();
      await expect(page.getByText(/Master device:|Appareil maître :/).first()).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
      await page.goto(`/?language=${language}&theme=${theme}`);
      await page
        .locator('.compact-nav')
        .getByRole('button', { name: language === 'fr' ? 'Réglages' : 'Settings', exact: true })
        .click();
      await expect(page.getByLabel(/Pairing code|Code d’association/)).toHaveCount(0);
      const reconnect = page.getByRole('button', {
        name: language === 'fr' ? 'Reconnecter' : 'Reconnect',
        exact: true,
      });
      await reconnect.scrollIntoViewIfNeeded();
      await expect(reconnect).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
    });
    test(`main screen switches master at 320px ${language} ${theme}`, async ({ page }) => {
      await page.setViewportSize({ width: 320, height: 560 });
      await page.addInitScript(
        ({ language, theme }) => {
          localStorage.setItem('dringg.language', language);
          localStorage.setItem('dringg.theme', theme);
        },
        { language, theme },
      );
      await page.goto(`/?hosted=switch&language=${language}&theme=${theme}`);
      const notice = page.getByLabel(
        language === 'fr' ? 'Réception des appels' : 'Incoming calls',
        { exact: true },
      );
      await expect(notice).toContainText('Studio computer');
      const receive = notice.getByRole('button', {
        name: language === 'fr' ? 'Recevoir les appels ici' : 'Receive calls here',
        exact: true,
      });
      await expect(receive).toBeVisible();
      expect((await notice.boundingBox())!.height).toBeLessThanOrEqual(52);
      expect(
        (
          await new AxeBuilder({ page })
            .include('.master-notice')
            .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
            .analyze()
        ).violations,
      ).toEqual([]);
      await receive.click();
      await expect(notice).toContainText(
        language === 'fr' ? 'Les appels sonnent ici' : 'Calls ring here',
      );
      await notice
        .getByRole('button', {
          name: language === 'fr' ? 'Options de réception des appels' : 'Incoming call options',
        })
        .press('ArrowDown');
      await page
        .getByRole('menuitem', {
          name: language === 'fr' ? 'Sélection automatique' : 'Automatic selection',
          exact: true,
        })
        .press('Enter');
      await expect(notice).toContainText('Studio computer');
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
    });
  }
}
