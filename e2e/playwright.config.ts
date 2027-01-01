import { defineConfig, devices } from '@playwright/test'

// The tests drive the real stack: site, server, test bank, PostgreSQL.
// Start it with `./dev.sh demo` on an empty database, then `npm test` here.
export default defineConfig({
  testDir: 'tests',
  timeout: 45_000,
  workers: 1, // the tests share one database and tell one story
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['github'], ['html', { open: 'never' }]] : 'list',
  globalSetup: './tests/setup.ts',
  use: { baseURL: 'http://kasa.localhost:3000', locale: 'uk-UA', trace: process.env.CI ? 'on-first-retry' : 'off' },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'] } },
    { name: 'phone', use: { ...devices['Pixel 7'] }, testMatch: /(buyer|screens)\.spec\.ts/ },
  ],
})
