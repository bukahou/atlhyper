/**
 * 浏览器测试：打开带着页面的主控，点一点、量一量。运行：npm run test:e2e（先构建页面与主控再测，要装着 Go）；只跑测试：npx playwright test。
 * 第一次要下载浏览器：npm run test:e2e:browser（不清理本机上别的 Playwright 版本用的浏览器）。
 *
 * 网页由真的主控给（空的库、不连集群）；页面发的接口请求都由 e2e/support/backend.ts 的假后端在浏览器里接住
 * （数据在 e2e/data，按 api/openapi.yaml 核对）。主控自己答的那几样在 server.spec.ts 里直接问它。不用上网。
 */
import { defineConfig } from "@playwright/test";
import { TIME_ZONE } from "./e2e/data/time";

// 期望的文字里有时刻，在测试进程里算、用的是进程的时区：和浏览器用同一个，跑测试的机器在哪个时区都一样。每个 worker 都读这份配置
process.env.TZ = TIME_ZONE;

const PORT = 3917;
/** 主控的库放这里，每次从空的开始 */
const DATA = ".e2e/data";
const PLACEHOLDER = "e2e-placeholder-not-a-real-secret-0000";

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
    command: `rm -rf ${DATA} && mkdir -p ${DATA} && exec .e2e/master`,
    url: `http://127.0.0.1:${PORT}/health`,
    env: {
      MASTER_GATEWAY_PORT: String(PORT),
      MASTER_AGENTSDK_PORT: String(PORT + 1),
      MASTER_DB_PATH: `${DATA}/master.db`,
      MASTER_JWT_SECRET: PLACEHOLDER,
      MASTER_ENCRYPTION_KEY: PLACEHOLDER,
      MASTER_ADMIN_USERNAME: "alice",
      MASTER_ADMIN_PASSWORD: PLACEHOLDER,
    },
    reuseExistingServer: false,
    timeout: 30_000,
  },
});
