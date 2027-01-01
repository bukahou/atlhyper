/** 日志页对照的 P95 与上面的柱图左右对齐：24 小时里只有几个小时有请求的服务，曲线画在那几个小时下面，没有请求的断开 */
import { telemetryData } from "./data/telemetry";
import { ago, HOUR, NOW } from "./data/time";
import { paths } from "@/lib/paths";
import { expect, test } from "./support/test";

test("对照 P95：只在有请求的那几格下面画", async ({ page, app, backend, t }) => {
  const HISTOGRAM = "GET /api/v2/observe/logs/histogram";
  const base = telemetryData[HISTOGRAM];
  const window = { minutes: 24 * 60, from: ago(24 * HOUR), to: NOW };
  const points = Array.from({ length: 24 }, (_, i) => ({ timestamp: ago((24 - i) * HOUR), error: 0, warn: 0, info: 100, other: 0 }));
  backend.on(HISTOGRAM, { ...base, data: { ...base.data, window, intervalMs: HOUR * 1000, points } });
  const at = (hour: number, p95Ms: number) => ({ timestamp: ago((24 - hour) * HOUR), rps: 1, p95Ms, errorCount: 0 });
  backend.on("GET /api/v2/observe/traces/services/{name}/series", {
    message: "ok", data: { service: "checkout", namespace: "shop", points: [at(6, 100), at(7, 200), at(18, 50)], source: "live" },
  });

  await app.open(paths.logs({ name: "checkout", namespace: "shop", env: null }));
  const row = page.locator(".alignrow");
  await expect(row).toContainText("checkout");
  const drawn = row.locator("svg path[fill=none]");
  await expect(drawn).toHaveCount(2);
  const bar = async (hour: number) => (await page.locator(".log-strip .strip > i").nth(hour).boundingBox())!;
  const [first, second] = [(await drawn.nth(0).boundingBox())!, (await drawn.nth(1).boundingBox())!];
  const [six, seven, eighteen] = [await bar(6), await bar(7), await bar(18)];
  // 两格连着的一段从第 6 格中间画到第 7 格中间；单独的一格画满那一格
  expect(Math.abs(first.x - (six.x + six.width / 2))).toBeLessThan(3);
  expect(Math.abs(first.x + first.width - (seven.x + seven.width / 2))).toBeLessThan(3);
  expect(Math.abs(second.x - eighteen.x)).toBeLessThan(3);
  await expect(row).toContainText(t.ui.logs.compare.split("{service}")[0].trim());
});
