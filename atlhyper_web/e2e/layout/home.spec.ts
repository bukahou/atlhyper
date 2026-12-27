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
    // 图按量出来的宽度重画，换宽度后等它画完
    await expect.poll(() => p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  }
});

test("值得看一眼：写出是哪几个对象、怎么了，点得过去；没有、没取到、数据断了各写各的", async ({ page: p, app, backend, t }) => {
  const h = t.ui.home.watch;
  const signal = (name: string) => ({ code: "watch.anomaly" as const, params: { signal: name } });
  const at = (watch: Partial<typeof calmBrief.calm.watch>) => ({ ...calmBrief, calm: { ...calmBrief.calm, watch: { ...calmBrief.calm.watch, ...watch } } });
  const items: typeof calmBrief.calm.watch.items = [
    { type: "service", namespace: "shop", name: "checkout", host: "", notes: [signal("apm_latency")] },
    { type: "ingress", namespace: "shop", name: "web-80", host: "shop.example.com", notes: [signal("apm_errors"), { code: "watch.slo_below" as const, params: { availability: 95.6, target: 99, span: 7 * 86400 } }] },
    { type: "node", namespace: "", name: "node-2", host: "", notes: [{ code: "watch.node_usage" as const, params: { nodeMetric: "psi_io", nowPct: 35, usualPct: 2 } }] },
  ];
  const card = p.locator(".g-watch");
  backend.on("GET /api/v2/overview/brief", at({ items, more: 2 }));
  await app.open(paths.home());
  await expect(card).toContainText("链路延迟升高，还没到报警的程度");
  await expect(card).toContainText("可用 95.6%，目标 99%");
  await expect(card).toContainText("有任务在等磁盘的时间占 35%，平时 2% 左右，还没到报警的程度");
  await expect(card).toContainText("另外还有 2 件");
  await expect(card.getByText(h.none)).toHaveCount(0);
  const hrefs = await card.locator("a").evaluateAll((links) => links.map((a) => a.getAttribute("href")));
  expect(hrefs).toEqual([paths.service("shop", "checkout"), paths.slo("shop.example.com"), paths.node("node-2")]);

  // 内存一直贴着上限的容器：工作负载能点到它的资源页，写得出哪个容器、多久了、上限多少、还差多少
  const memory = { container: "app", usedPct: 97, forSeconds: 17 * 3600, limitBytes: 2 ** 30, leftBytes: 31 * 2 ** 20 };
  backend.on("GET /api/v2/overview/brief", at({ items: [{ type: "deployment", namespace: "shop", name: "orders", host: "", notes: [{ code: "watch.memory_near" as const, params: memory }, { code: "watch.memory_near_more" as const, params: { count: 4 } }] }] }));
  await app.open(paths.home());
  await expect(card).toContainText("容器 app 的内存一直在上限的 97% 左右，已经 17 小时以上：上限 1 GiB，还差 31 MiB，没有再涨");
  await expect(card).toContainText("一共 4 个");
  await expect(card.getByRole("link", { name: "shop/orders" })).toHaveAttribute("href", paths.resources("deployment", { namespace: "shop", name: "orders" }));

  backend.on("GET /api/v2/overview/brief", at({}));
  await app.open(paths.home());
  await expect(card.getByText(h.none)).toBeVisible();

  backend.on("GET /api/v2/overview/brief", at({ missing: ["risk"] }));
  await app.open(paths.home());
  await expect(card).toContainText("异常信号没取到");
  await expect(card.getByRole("button", { name: t.ui.common.retry })).toBeVisible();
  await expect(card.getByText(h.none)).toHaveCount(0);

  backend.on("GET /api/v2/overview/brief", at({ outdated: true }));
  await app.open(paths.home());
  await expect(card.getByText(h.outdated)).toBeVisible();
  await expect(card.getByText(h.none)).toHaveCount(0);
});

test("主控刚启动：有现在的数、曲线还没有点时写曲线在攒，不说没有数据；真没有数据时照说", async ({ page: p, app, backend, t }) => {
  const p95 = (value: number | null) => ({ ...calmBrief, calm: { ...calmBrief.calm, kpis: calmBrief.calm.kpis.map((k) => (k.key === "p95" ? { ...k, value } : k)), curve: { ...calmBrief.calm.curve, minutes: [], p95Ms: [], usual: null, peak: null, releases: [] } } }) as unknown as typeof calmBrief;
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
