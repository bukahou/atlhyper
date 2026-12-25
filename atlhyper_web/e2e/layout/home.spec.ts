/** 总览的版面：说有异常就写出是哪几个；并排的两张卡差不多高 */
import { paths } from "@/ui/paths";
import { calmBrief } from "../data/insights";
import { services, servicesData } from "../data/services";
import { sloData } from "../data/slo";
import { expect, test } from "../support/test";
import { contentHeights } from "./support";


test("五种说法分开：读不到、失联、监控断了时页面上没有「没有出事」", async ({ page: p, app, backend, t }) => {
  const at = calmBrief.generatedAt;
  const said = t.ui.insight.codes["brief.calm"];
  const states = [
    ["all_clear", "brief.calm", "ok"],
    ["learning", "brief.calm_learning", "ok"],
    ["unknown", "brief.incidents_unknown", "warn"],
    ["lost", "brief.lost", "warn"],
    ["blind", "brief.blind", "warn"],
  ] as const;
  for (const [pill, code, tone] of states) {
    backend.on("GET /api/v2/overview/brief", { ...calmBrief, pill, tone, title: { code, params: { at } }, body: [] });
    await app.open(paths.home());
    await expect(p.locator(".g-calm h1")).toContainText(t.ui.insight.codes[code].split("{at}")[0].trim());
    await expect(p.getByText(said), pill).toHaveCount(pill === "all_clear" ? 1 : 0);
  }
});

test("四个数与曲线：写出发布与冲高的那一处；1440 与手机宽都不横着滚", async ({ page: p, app, backend }) => {
  backend.on("GET /api/v2/overview/brief", calmBrief);
  await app.open(paths.home());
  await expect(p.locator(".g-nums")).toContainText("内存 42%");
  await expect(p.locator(".g-calm .chart")).toContainText("冲到 320 毫秒，3 分钟后回来");
  await expect(p.locator(".g-calm .chart")).toContainText("发布 shop");
  for (const width of [1440, 390]) {
    await p.setViewportSize({ width, height: 900 });
    expect(await p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  }
});

test("主控刚启动：有现在的数、曲线还没有点时写曲线在攒，不说没有数据；真没有数据时照说", async ({ page: p, app, backend, t }) => {
  const p95 = (value: number | null) => ({ ...calmBrief, calm: { kpis: calmBrief.calm.kpis.map((k) => (k.key === "p95" ? { ...k, value } : k)), curve: { ...calmBrief.calm.curve, minutes: [], p95Ms: [], usual: null, peak: null, releases: [] } } });
  backend.on("GET /api/v2/overview/brief", p95(83));
  await app.open(paths.home());
  await expect(p.getByText(t.ui.home.p95.filling)).toBeVisible();

  backend.on("GET /api/v2/overview/brief", p95(null));
  await app.open(paths.home());
  await expect(p.getByText(t.ui.home.p95.empty.replace("{window}", ""), { exact: false })).toBeVisible();
  await expect(p.getByText(t.ui.home.p95.filling)).toHaveCount(0);
});

test("服务与对外入口两张卡：各列几个，差不多高", async ({ page: p, app, backend, t }) => {
  const list = sloData["GET /api/v2/slo/domains/v2"];
  backend.on("GET /api/v2/slo/domains/v2", { ...list, domains: Array.from({ length: 17 }, (_, i) => ({ ...list.domains[i % 3], domain: `site-${i}.example.com` })) });
  const rows = Array.from({ length: 9 }, (_, i) => ({ ...services[0], name: `service-${i}` }));
  backend.on("GET /api/v2/observe/services", { ...servicesData["GET /api/v2/observe/services"], items: rows });
  backend.on("GET /api/v2/overview/brief", calmBrief);
  await app.open(paths.home());
  const card = (title: string) => p.locator(".card", { has: p.getByRole("heading", { name: new RegExp(`^${title}`) }) });
  const [a, b] = await contentHeights([card(t.ui.home.services.title), card(t.ui.home.ingress.title)]);
  expect(Math.abs(a - b), `${a} 与 ${b}`).toBeLessThan(80);
});
