import { expect, test } from '@playwright/test';

for (const height of [480, 560]) {
  for (const theme of ['light', 'dark'] as const) {
    test(`Windows chrome and phone fit 320x${height} ${theme} with mocked IPC`, async ({
      page,
    }) => {
      const errors: string[] = [];
      page.on('pageerror', (error) => errors.push(error.message));
      await page.setViewportSize({ width: 320, height });
      await page.emulateMedia({ colorScheme: theme });
      await page.addInitScript(() => {
        Object.defineProperty(navigator, 'platform', { configurable: true, get: () => 'Win32' });
      });
      await page.route('**/', async (route) => {
        const response = await route.fetch();
        await route.fulfill({
          response,
          body: (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts'),
        });
      });
      await page.goto('/');
      await expect(page.getByRole('heading', { name: 'Ready when you are' })).toBeVisible();
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await expect(page.locator('.traffic-lights')).toHaveCount(0);
      await expect(page.locator('.window-chrome')).not.toHaveClass(/\bmac\b/);
      const controls = page.locator('.window-controls');
      await expect(controls.getByRole('button')).toHaveCount(3);
      for (const name of ['Minimize window', 'Toggle maximized window', 'Close window']) {
        await expect(controls.getByRole('button', { name, exact: true })).toBeInViewport({
          ratio: 1,
        });
      }
      for (const key of ['1', '2', '3', '4', '5', '6', '7', '8', '9', '*', '0', '#']) {
        await expect(
          page.getByRole('button', { name: key === '0' ? '0, hold for +' : key, exact: true }),
        ).toBeInViewport({
          ratio: 1,
        });
      }
      await expect(page.getByRole('textbox', { name: 'Number or SIP address' })).toBeInViewport({
        ratio: 1,
      });
      await expect(page.getByRole('button', { name: 'Call', exact: true })).toBeInViewport({
        ratio: 1,
      });
      const navigation = page.locator('.compact-nav');
      await expect(navigation.getByRole('button')).toHaveCount(5);
      for (const button of await navigation.getByRole('button').all()) {
        await expect(button).toBeInViewport({ ratio: 1 });
      }
      await expect(page.locator('.footer-status')).toBeInViewport({ ratio: 1 });
      await expect(
        page.getByRole('combobox', { name: 'My availability', exact: true }),
      ).toBeInViewport({ ratio: 1 });
      await expect(page.locator('.connection-state')).toHaveText('Not connected');
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
      expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(height);

      // Wrap the fixture's IPC function without changing the production app or shared fixture.
      await page.evaluate(() => {
        const browser = window as unknown as {
          __TAURI_INTERNALS__: { invoke: (command: string, args?: unknown) => Promise<unknown> };
          windowsIPCCalls: string[];
        };
        browser.windowsIPCCalls = [];
        const invoke = browser.__TAURI_INTERNALS__.invoke.bind(browser.__TAURI_INTERNALS__);
        browser.__TAURI_INTERNALS__.invoke = (command, args) => {
          browser.windowsIPCCalls.push(command);
          return invoke(command, args);
        };
      });
      await controls.getByRole('button', { name: 'Minimize window', exact: true }).click();
      await controls.getByRole('button', { name: 'Toggle maximized window', exact: true }).click();
      await expect
        .poll(() =>
          page.evaluate(() => (window as unknown as { windowsIPCCalls: string[] }).windowsIPCCalls),
        )
        .toEqual(
          expect.arrayContaining(['plugin:window|minimize', 'plugin:window|toggle_maximize']),
        );
      await expect(page.locator('.chrome-error')).toHaveCount(0);
      await expect(
        page.getByText('The window action could not be completed.', { exact: true }),
      ).toHaveCount(0);
      expect(errors).toEqual([]);
      await page.screenshot({ path: `test-results/windows-320x${height}-${theme}.png` });
    });
  }
}
