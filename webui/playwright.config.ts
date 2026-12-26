import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';

const baseURL = process.env.NB_TEST_APP;
const work = process.env.NB_TEST_ROOT;
if (!baseURL || !/^http:\/\/127\.0\.0\.1:\d+$/.test(baseURL) || !work || !process.env.NB_TEST_HASH) {
  throw new Error('请在仓库根目录运行 python scripts/test.py web，由测试入口准备本地后端和隔离 qB。');
}

export default defineConfig({
  testDir: './tests/local',
  outputDir: './test-results/live',
  workers: 1,
  forbidOnly: true,
  reporter: [
    ['list'],
    ['html', { outputFolder: 'playwright-report/live', open: 'never' }],
    ['json', { outputFile: join(work, 'browser.json') }],
  ],
  use: { ...devices['Desktop Chrome'], baseURL, channel: process.env.NB_TEST_BROWSER },
});
