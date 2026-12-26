/**
 * 浏览器测试：打开构建好的页面，点一点、量一量。运行：npm run test:e2e（先构建再测）；只跑测试：npx playwright test。
 * 第一次要下载浏览器：npm run test:e2e:browser（不清理本机上别的 Playwright 版本用的浏览器）。
 *
 * 页面连的是 e2e/support/backend.ts 的假后端（数据在 e2e/data，按 api/openapi.yaml 核对），不连任何真实的后端，不用上网。
 */
import { defineConfig } from "@playwright/test";
import { TIME_ZONE } from "./e2e/data/time";

const PORT = 3917;
/** 本机没有程序听的端口：没被假后端接住的请求会真的走页面自己的代理、真的连不上 */
const NO_BACKEND = "http://127.0.0.1:9";

export default defineConfig({
  testDir: "e2e",
  testMatch: "*.spec.ts",
  outputDir: "e2e-results",
  reporter: process.env.CI ? [["list"], ["html", { outputFolder: "e2e-report", open: "never" }]] : [["list"]],
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  // 不重试：数据、时间都是固定的，时好时坏就是有问题，要查
  retries: 0,
  workers: process.env.CI ? 3 : 2,
  // CI 的机器大约慢一倍
  timeout: process.env.CI ? 40_000 : 20_000,
  use: {
    baseURL: `http://127.0.0.1:${PORT}`,
    browserName: "chromium",
    viewport: { width: 1440, height: 900 },
    timezoneId: TIME_ZONE,
    locale: "zh-CN",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
  },
  webServer: {
    command: `node_modules/.bin/next start -H 127.0.0.1 -p ${PORT}`,
    url: `http://127.0.0.1:${PORT}/theme-boot.js`,
    env: { API_URL: NO_BACKEND, KIT_PAGE: "on", NEXT_TELEMETRY_DISABLED: "1" },
    reuseExistingServer: false,
    // 有几条用例故意连不上后端，页面的代理每次都会打一段报错；起不来时手动跑上面那条命令看原因
    stderr: "ignore",
    timeout: 30_000,
  },
});
