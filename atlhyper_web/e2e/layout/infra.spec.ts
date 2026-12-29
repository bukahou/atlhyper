/** 基础设施的版面：切页签时页签不动，都正常的收成一行，长名单不撑高数字卡 */
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { infraData } from "../data/infra";
import { expect, test } from "../support/test";
import { contentHeights, tops } from "./support";

test("切换页签：整排页签的位置不变，标题在页签下面跟着变", async ({ page: p, app, t }) => {
  await app.open(paths.infra());
  const at = await p.locator(".tabs").boundingBox();
  const pages = [paths.capacity(), paths.resources("pod"), paths.resources("deployment"), paths.resources("event"), paths.infra()];
  const titles = [t.ui.capacity.title, t.ui.resources.kinds.pod, t.ui.resources.kinds.deployment, t.ui.resources.kinds.event, t.ui.infra.nodesTitle];
  for (const [i, path] of pages.entries()) {
    await p.locator(`.tabs a[href="${path}"]`).or(p.locator(`.kinds a[href="${path}"]`)).first().click();
    await p.waitForURL(`**${path}`);
    await app.settled();
    expect(await p.locator(".tabs").boundingBox()).toEqual(at);
    await expect(p.getByRole("heading", { level: 1 })).toHaveText(titles[i]);
  }
});

test("硬件都正常：只占一行", async ({ page: p, app, backend }) => {
  const h = infraData["GET /api/v2/observe/metrics/hardware"];
  backend.on("GET /api/v2/observe/metrics/hardware", { ...h, data: { ...h.data, issues: [] } });
  await app.open(paths.infra());
  const card = p.locator(".card", { hasText: "21" }).filter({ has: p.locator(".card-ln") });
  expect((await card.boundingBox())!.height).toBeLessThan(50);
});

/** 装了遥测、一台节点都没有读数时后端给的样子：平均与最高为空，有几台照 K8s 的 */
function noNodeReadings(total: number | null, online: number | null) {
  const summary = infraData["GET /api/v2/observe/metrics/summary"];
  return { ...summary, data: { ...summary.data, totalNodes: total, onlineNodes: online, avgCpuPct: null, avgMemPct: null, maxCpuPct: null, maxMemPct: null, maxCpuTemp: null, diskPct: null } };
}

for (const [name, total, online] of [["K8s 知道有几台", 4, 3], ["有几台也不知道", null, null]] as const) {
  test(`没有节点读数、${name}：写「—」，不写 0%，也不写 0 台在线`, async ({ page: p, app, backend, t }) => {
    const nodes = infraData["GET /api/v2/observe/metrics/nodes"];
    backend.on("GET /api/v2/observe/metrics/summary", noNodeReadings(total, online));
    backend.on("GET /api/v2/observe/metrics/nodes", { ...nodes, data: [] });
    await app.open(paths.infra());
    const s = t.ui.infra;
    for (const label of [s.stats.cpu, s.stats.memory, s.stats.disk]) {
      const stat = p.locator(".card.stat", { hasText: label }).first();
      await expect(stat).toContainText("—");
      await expect(stat).not.toContainText("0%");
    }
    const card = p.locator(".card", { has: p.getByRole("heading", { name: s.nodes.title, exact: true }) }).first();
    await expect(card.getByText(s.nodes.empty)).toBeVisible();
    const counted = card.getByText(/在线/);
    if (total === null) await expect(counted).toHaveCount(0);
    else await expect(counted).toHaveText(fill(s.nodes.someOffline, { total, online: online! }));
  });
}

test("各台节点上装着 Agent、却一直没送到：节点表空着的地方说多半是连不到 Station", async ({ page: p, app, backend, t }) => {
  const summary = noNodeReadings(4, 4);
  backend.on("GET /api/v2/observe/metrics/summary", { ...summary, data: { ...summary.data, nodeMetricsOverdue: true } });
  backend.on("GET /api/v2/observe/metrics/nodes", { ...infraData["GET /api/v2/observe/metrics/nodes"], data: [] });
  await app.open(paths.infra());
  await expect(p.getByText(t.ui.infra.nodes.emptyUnheard)).toBeVisible();
});

test("刚装好的头一分钟：CPU 写还没有数，不写 0%；内存、磁盘照常", async ({ page: p, app, backend, t }) => {
  const summary = infraData["GET /api/v2/observe/metrics/summary"];
  const nodes = infraData["GET /api/v2/observe/metrics/nodes"];
  backend.on("GET /api/v2/observe/metrics/summary", { ...summary, data: { ...summary.data, avgCpuPct: null, maxCpuPct: null, cpuPending: true } });
  backend.on("GET /api/v2/observe/metrics/nodes", { ...nodes, data: nodes.data.map((n) => ({ ...n, cpu: { ...n.cpu, usagePct: 0 }, pending: ["cpu", "disks", "networks"] })) });
  await app.open(paths.infra());
  const s = t.ui.infra;
  const cpu = p.locator(".card.stat", { hasText: s.stats.cpu }).first();
  await expect(cpu).toContainText(s.stats.cpuNotYet);
  await expect(cpu).not.toContainText("0%");
  const card = p.locator(".card", { has: p.getByRole("heading", { name: s.nodes.title, exact: true }) }).first();
  await expect(card.getByText(s.nodes.notYet, { exact: true })).toHaveCount(nodes.data.length);
  await app.open(paths.home());
  await expect(p.locator(".node-grid").getByText(s.nodes.notYet, { exact: true }).first()).toBeVisible();
});

test("命名空间很多：先列 12 个，另外的点开", async ({ page: p, app, backend, t }) => {
  const summary = infraData["GET /api/v2/observe/metrics/summary"];
  const namespaces = Array.from({ length: 25 }, (_, i) => ({ name: `team-${i}`, pods: 3, cpuPct: 4, memoryPct: 5 }));
  backend.on("GET /api/v2/observe/metrics/summary", { ...summary, data: { ...summary.data, namespaces } });
  await app.open(paths.infra());
  const card = p.locator(".card", { has: p.getByRole("heading", { name: t.ui.infra.namespaces.title }) });
  await expect(card.getByText(/^team-/)).toHaveCount(12);
  await card.getByRole("button", { name: /13/ }).click();
  await expect(card.getByText(/^team-/)).toHaveCount(25);
});

test.describe("容量", () => {
  const list = infraData["GET /api/v2/capacity/forecasts"];

  test("申请不够的：数字卡只点名两个，四张卡一样高、不被名单撑高", async ({ page: p, app, backend }) => {
    const items = ["orders-database-primary", "recommendation-engine-worker"].map((name) => ({ kind: "Deployment" as const, namespace: "shop", name, label: `shop/${name}` }));
    backend.on("GET /api/v2/capacity/forecasts", { ...list, summary: { ...list.summary, underRequested: { count: 17, items } } });
    await app.open(paths.capacity());
    const cards = p.locator(".card.stat");
    await expect(cards.last()).toContainText("17");
    await expect(cards.last()).toContainText("shop/orders-database-primary");
    for (const c of await cards.all()) expect((await c.boundingBox())!.height).toBeLessThan(140);
  });

  test("内存一直贴着上限的容器：哪个、还差多少、上限、多久了、还涨不涨；多的写一共几个，没有的写没有", async ({ page: p, app, backend, t }) => {
    const s = t.ui.capacity.nearLimit;
    const [one] = list.nearLimit.items;
    const items = Array.from({ length: 10 }, (_, i) => (i === 0 ? { ...one, name: "recommendation-engine-worker", type: "deployment", pods: 3, rising: true } : { ...one, name: `orders-${i}` }));
    backend.on("GET /api/v2/capacity/forecasts", { ...list, nearLimit: { ...list.nearLimit, total: 14, items } });
    await app.open(paths.capacity());
    const card = p.locator(".card", { has: p.getByRole("heading", { name: s.title }) });
    const row = card.locator(".tr", { hasText: "recommendation-engine-worker" });
    for (const text of ["97%", "31 MiB", "1 GiB", "17 小时", s.rising, "3 个 Pod"]) await expect(row).toContainText(text);
    await expect(row.getByRole("link")).toHaveAttribute("href", paths.resources("deployment", { namespace: one.namespace, name: "recommendation-engine-worker" }));
    await expect(card).toContainText("14");
    await expect(card.getByText(s.flat, { exact: true })).toHaveCount(9);

    backend.on("GET /api/v2/capacity/forecasts", { ...list, nearLimit: { ...list.nearLimit, total: 0, items: [] } });
    await app.open(paths.capacity());
    await expect(card).toContainText(s.none);
  });

  test("多久会用完：说明只写一行，左边的图与右边的表差不多高", async ({ page: p, app, backend }) => {
    const jumps = [{ day: "2027-01-20", deltaPct: 9.3, live: false }, { day: "2027-01-22", deltaPct: -8.1, live: false }];
    const items = Array.from({ length: 9 }, (_, i) => ({ ...list.items[i % list.items.length], ...(i > 0 ? { key: `volume:data/v${i}` } : {}), jumps }));
    backend.on("GET /api/v2/capacity/forecasts", { ...list, items });
    await app.open(paths.capacity());
    const chart = p.locator(".card.cc").first();
    const table = p.locator(".card", { has: p.locator(".fc-eta") });
    const [a, b] = await contentHeights([chart, table]);
    expect(Math.abs(a - b), `${a} 与 ${b}`).toBeLessThan(120);
    expect((await tops(table.locator(".tr"))).length).toBe(6);
  });
});

test("申请的和实际用的：因为经常被限流才建议调高 CPU 上限的，写明被限了多少", async ({ page: p, app, t }) => {
  const r = t.ui.capacity.rightsizing;
  await app.open(paths.capacity());
  const row = p.getByRole("row", { name: /pricing/ });
  await expect(row).toContainText(fill(r.advice.raise_limit_throttled, { resource: r.resources.cpu, pct: 38.5, container: "api", to: fill(r.cores, { n: 0.75 }) }));
});

test("申请的和实际用的：带 sidecar 的在建议下面写它的申请与用量，没有 sidecar 的不写", async ({ page: p, app, t }) => {
  const r = t.ui.capacity.rightsizing;
  await app.open(paths.capacity());
  const table = p.getByRole("table", { name: r.title });
  await expect(table.getByText(/^sidecar /)).toHaveCount(1);
  await expect(table.getByText(/^sidecar exporter：CPU /)).toContainText(fill(r.barNoRequest, { p95: "64 MiB" }));
});

test("容量页：刚装好、实际用量还不满一天的，照实写在采了、还不够久；一点都没有的另写", async ({ page, app, backend, t }) => {
  const s = t.ui.capacity;
  const list = infraData["GET /api/v2/capacity/forecasts"];
  const sizing = infraData["GET /api/v2/capacity/rightsizing"];
  const hours = String(list.params.minUsageHours);
  for (const [tooShort, note, line] of [[5, s.stats.tooShortNote, s.rightsizing.tooShort], [0, s.stats.notComparableNote, s.rightsizing.noUsage]] as const) {
    backend.on("GET /api/v2/capacity/forecasts", { ...list, summary: { ...list.summary, compared: 0, tooShort } });
    backend.on("GET /api/v2/capacity/rightsizing", { ...sizing, items: [], rest: { fine: 0, noData: 7, tooShort } });
    await app.open(paths.capacity());
    await expect(page.getByText(note.replace("{hours}", hours), { exact: true })).toHaveCount(2);
    await expect(page.getByText(line.replace("{hours}", hours))).toBeVisible();
  }
});
