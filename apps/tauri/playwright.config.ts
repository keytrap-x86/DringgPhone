import { existsSync } from 'node:fs';
import { defineConfig } from '@playwright/test';
const macChrome = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const chrome =
  process.env.PLAYWRIGHT_CHROME_PATH ||
  (process.platform === 'darwin' && existsSync(macChrome) ? macChrome : undefined);
export default defineConfig({
  testDir: './tests/browser',
  workers: 1,
  timeout: 30000,
  use: {
    baseURL: 'http://127.0.0.1:1420',
    viewport: { width: 1080, height: 760 },
    locale: 'en-US',
    launchOptions: {
      executablePath: chrome,
    },
  },
  webServer: { command: 'pnpm dev', url: 'http://127.0.0.1:1420', reuseExistingServer: true },
  reporter: 'list',
});
