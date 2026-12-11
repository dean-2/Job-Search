import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './e2e',
  testMatch: '**/*.e2e.ts',
  timeout: 65_000,
  workers: 1,
  outputDir: 'test-results',
  use: {
    baseURL: process.env.JOBPILOT_SMOKE_FRONTEND || 'http://127.0.0.1:5173',
    browserName: 'chromium',
    channel: process.env.JOBPILOT_BROWSER_CHANNEL || undefined,
  },
})
