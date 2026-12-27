/** 服务表的状态在最前面、1440 宽不用横着滚；总览的事件卡把失联关闭的写成失联关闭，不写「持续多久后恢复」 */
import { LANGUAGES } from "@/i18n/language-preference";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { incidentsData, resolvedIncidents } from "../data/incidents";
import { servicesData } from "../data/services";
import { telemetryData } from "../data/telemetry";
import { expect, test } from "../support/test";

for (const language of LANGUAGES) {
  test.describe(language, () => {
    test.use({ language });

    test("服务表先写状态，整张表都露在外面", async ({ page, app, t }) => {
      for (const path of [paths.services(), paths.home()]) {
        await app.open(path);
        const table = page.getByRole("table", { name: t.ui.services.tableTitle });
        const row = table.getByRole("link").first();
        await expect(row.locator(":scope > span").first()).toHaveText(t.ui.services.status.slow);
        expect(await table.evaluate((el) => el.scrollWidth - el.clientWidth), path).toBe(0);
      }
    });

    test("在失败、延迟和平时一样的服务：写请求失败，只标出错误率", async ({ page, app, backend, t }) => {
      const KEY = "GET /api/v2/observe/services";
      const reply = servicesData[KEY];
      const [first, ...rest] = reply.items;
      const failing = { ...first, errorPct: 19.4, p95Ms: 26, status: { tone: "crit" as const, code: "failing" }, errorsHigh: true, latencyHigh: false };
      backend.on(KEY, { ...reply, items: [failing, ...rest] });
      for (const path of [paths.services(), paths.home()]) {
        await app.open(path);
        const row = page.getByRole("table", { name: t.ui.services.tableTitle }).getByRole("link").first();
        await expect(row.locator(":scope > span").first()).toHaveText(t.ui.services.status.failing);
        await expect(row.getByText("19.4%")).toHaveClass(/crit/);
        await expect(row.locator(".sp em.hot")).toHaveCount(0);
      }
    });

    test("失联关闭的不说成恢复了", async ({ page, app, backend, t }) => {
      const KEY = "GET /api/v2/aiops/incidents";
      const lost = resolvedIncidents.filter((x) => x.endUnknown);
      expect(lost.length).toBeGreaterThan(0);
      const reply = incidentsData[KEY];
      backend.on(KEY, { ...(typeof reply === "function" ? await reply({ params: {}, query: new URLSearchParams(), body: undefined } as never) : reply), data: lost } as never);
      await app.open(paths.home());
      const card = page.locator("section").filter({ has: page.getByRole("heading", { name: t.ui.home.recent.title }) });
      await expect(card.locator(".g-li", { hasText: "node-3" })).toContainText(t.ui.incidents.stateLost);
      await expect(card).not.toContainText(t.ui.incidents.table.endUnknown);
    });
  });
}

const HISTOGRAM = "GET /api/v2/observe/logs/histogram";

test("日志卡片只数应用日志：总数、柱图与旁边那几个数同一个口径，容器日志另写一句；没有容器日志时不写", async ({ page, app, backend, t }) => {
  const h = t.ui.home.logs;
  const reply = telemetryData[HISTOGRAM];
  let containers = 1204;
  // 只要应用日志时 4,000 条、另给容器日志几条；不限定时两类一起数
  backend.on(HISTOGRAM, ({ query }) => (query.get("kind") === "app" ? { ...reply, data: { ...reply.data, total: 4000, containerLogs: containers } } : { ...reply, data: { ...reply.data, total: 4000 + containers } }));
  await app.open(paths.home());
  const card = page.locator(".card.cc", { has: page.getByRole("link", { name: h.title, exact: true }) });
  await expect(card.locator("strong").first()).toContainText("4,000");
  await expect(card.getByText(fill(h.containers, { n: "1,204" }))).toBeVisible();
  containers = 0;
  await page.reload();
  await app.settled();
  await expect(card.locator("strong").first()).toContainText("4,000");
  await expect(card.getByText(h.containers.split("{n}")[0].trim())).toHaveCount(0);
});
