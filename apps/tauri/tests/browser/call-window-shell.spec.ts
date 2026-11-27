import { expect, test } from '@playwright/test';

for (const theme of ['light', 'dark'] as const) {
  test(`dedicated call shell fits its minimum window and reveals the main dialer in ${theme}`, async ({
    page,
  }) => {
    const errors: string[] = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.setViewportSize({ width: 320, height: 480 });
    await page.emulateMedia({ colorScheme: theme });
    await page.route('**/*', async (route) => {
      if (!route.request().isNavigationRequest()) return route.continue();
      const response = await route.fetch();
      await route.fulfill({
        response,
        body: (await response.text()).replace('/src/main.ts', '/tests/browser-entry.ts'),
      });
    });
    await page.goto('/?window=call');
    await expect(page.getByRole('main', { name: 'Calls' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'No active calls' })).toBeVisible();
    await expect(page.getByRole('navigation')).toHaveCount(0);
    await expect(page.locator('.footer-status')).toHaveCount(0);
    await expect(page.locator('.window-drag')).toHaveText('DringgPhone · Calls');
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(480);
    await page.evaluate(() => {
      const browser = window as unknown as {
        __TAURI_INTERNALS__: { invoke: (command: string, args?: unknown) => Promise<unknown> };
        callWindowIPCCalls: { command: string; args: unknown }[];
      };
      browser.callWindowIPCCalls = [];
      const invoke = browser.__TAURI_INTERNALS__.invoke.bind(browser.__TAURI_INTERNALS__);
      browser.__TAURI_INTERNALS__.invoke = (command, args) => {
        browser.callWindowIPCCalls.push({ command, args });
        return invoke(command, args);
      };
    });
    await page.getByRole('button', { name: 'New call', exact: true }).first().click();
    await expect
      .poll(() =>
        page.evaluate(
          () =>
            (window as unknown as { callWindowIPCCalls: { command: string; args: unknown }[] })
              .callWindowIPCCalls,
        ),
      )
      .toContainEqual({ command: 'show_main_window', args: { route: 'dial' } });
    expect(errors).toEqual([]);
    await page.screenshot({ path: `test-results/call-window-shell-320x480-${theme}.png` });
  });
}
