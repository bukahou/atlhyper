/** 基础设施的版面：切页签时页签不动，都正常的收成一行，长名单不撑高数字卡 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { infraData } from "../data/infra";
import { expectFits } from "../support/fits";
import { addProbe } from "../support/page-checks";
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

const MACHINES = "GET /api/v2/observe/machines";
type Rows = (typeof infraData)[typeof MACHINES];
const rowsOf = (change: (r: Rows["rows"][number]) => Partial<Rows["rows"][number]>): Rows => ({ ...infraData[MACHINES], rows: infraData[MACHINES].rows.map((r) => ({ ...r, ...change(r) })) });

test("节点与机器一张表：有事的在前，每一样事写在那一行；系统盘之外的盘有事才点名写；不占一屏的说明", async ({ page: p, app, t }) => {
  await app.open(paths.infra());
  const s = t.ui.infra;
  const rows = p.getByRole("table", { name: s.nodes.title }).getByRole("link");
  await expect(rows).toHaveCount(infraData[MACHINES].rows.length);
  expect(await rows.locator(".nm b").allTextContents()).toEqual(infraData[MACHINES].rows.map((r) => r.name));
  await expect(p.getByText(fill(s.nodes.someTroubled, { n: 9, bad: 4 }))).toBeVisible();
  const row = (name: string) => rows.filter({ hasText: name });
  for (const text of [s.nodes.status.memory_tight, s.hardware.parts.disk_await, fill(t.ui.machines.scripts.failed, { n: 1 })]) await expect(row("report-vm")).toContainText(text);
  await expect(row("node-2")).toContainText(fill(s.nic.tags.dropped, { n: 2 }));
  await expect(row("node-2")).toContainText("/data"); // 在涨的数据盘点名写
  await expect(row("node-3")).not.toContainText("/mnt/data"); // 用了七成、没有在涨的不写
  await expect(row("node-3")).toContainText(s.nodes.status.ok);
  // 第一屏就是它：表头在标题与结论下面，不隔着别的卡片
  expect((await p.getByRole("table", { name: s.nodes.title }).boundingBox())!.y).toBeLessThan(420);
});

/** 装了遥测、一台节点都没有读数时后端给的样子：平均与最高为空，有几台照 K8s 的 */
function noNodeReadings(total: number | null, online: number | null) {
  const summary = infraData["GET /api/v2/observe/metrics/summary"];
  return { ...summary, data: { ...summary.data, totalNodes: total, onlineNodes: online, avgCpuPct: null, avgMemPct: null, maxCpuPct: null, maxMemPct: null, maxCpuTemp: null, diskPct: null } };
}

for (const [name, total, online] of [["K8s 知道有几台", 4, 3], ["有几台也不知道", null, null]] as const) {
  test(`没有节点读数、${name}：写「—」，不写 0%，也不写 0 台在线`, async ({ page: p, app, backend, t }) => {
    backend.on("GET /api/v2/observe/metrics/summary", noNodeReadings(total, online));
    backend.on(MACHINES, { rows: [], troubled: 0, hardwareChecks: 0, nodesMissing: false });
    await app.open(paths.infra());
    const s = t.ui.infra;
    for (const label of [s.stats.cpu, s.stats.memory, s.stats.disk]) {
      const stat = p.locator(".card.stat", { hasText: label }).first();
      await expect(stat).toContainText("—");
      await expect(stat).not.toContainText("0%");
    }
    await expect(p.locator(".fleet").getByText(s.nodes.empty)).toBeVisible();
  });
}

test("K8s 里有、却没有读数的节点照列：不在线的说不在线，⛔ 不写成 0%；都没送到时说多半是连不到 Station", async ({ page: p, app, backend, t }) => {
  const summary = noNodeReadings(2, 1);
  const s = t.ui.infra.nodes;
  backend.on("GET /api/v2/observe/metrics/summary", { ...summary, data: { ...summary.data, nodeMetricsOverdue: true } });
  const none = { gauges: { items: [], absent: [] }, tempC: null, nic: null, pods: null, issues: [] };
  const [a, b] = infraData[MACHINES].rows.filter((r) => !r.outside);
  backend.on(MACHINES, { ...infraData[MACHINES], troubled: 1, rows: [{ ...a, ...none, tone: "crit", status: { tone: "crit", code: "offline" } }, { ...b, ...none, tone: "unknown", status: { tone: "unknown", code: "unknown" } }] } as Rows);
  await app.open(paths.infra());
  const rows = p.getByRole("table", { name: s.title }).getByRole("link");
  await expect(rows.nth(0)).toContainText(s.status.offline);
  await expect(rows.nth(1)).toContainText(s.status.unknown);
  await expect(rows.filter({ hasText: "0%" })).toHaveCount(0);
  await expect(p.getByText(s.emptyUnheard)).toBeVisible();
});

test("刚装好的头一分钟：CPU 写还没有数，不写 0%；内存、磁盘照常", async ({ page: p, app, backend, t }) => {
  const summary = infraData["GET /api/v2/observe/metrics/summary"];
  backend.on("GET /api/v2/observe/metrics/summary", { ...summary, data: { ...summary.data, avgCpuPct: null, maxCpuPct: null, cpuPending: true } });
  backend.on(MACHINES, rowsOf((r) => ({ gauges: { items: r.gauges.items.filter((g) => g.key !== "cpu"), absent: [{ key: "cpu", reason: "pending" }] } })));
  await app.open(paths.infra());
  const s = t.ui.infra;
  const cpu = p.locator(".card.stat", { hasText: s.stats.cpu }).first();
  await expect(cpu).toContainText(s.stats.cpuNotYet);
  await expect(cpu).not.toContainText("0%");
  await expect(p.locator(".fleet").getByText(s.nodes.notYet, { exact: true })).toHaveCount(infraData[MACHINES].rows.length);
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

  test("先一句话说哪个最先不够，再是图与表；没有贴着上限的、没有方案时不出那两块；申请掉多少写在申请那张表上面", async ({ page: p, app, backend, t }) => {
    const s = t.ui.capacity;
    const sizing = infraData["GET /api/v2/capacity/rightsizing"];
    backend.on("GET /api/v2/capacity/forecasts", { ...list, nearLimit: { ...list.nearLimit, total: 0, items: [] } });
    backend.on("GET /api/v2/capacity/rightsizing", { ...sizing, plans: [] });
    await app.open(paths.capacity());
    await expect(p.locator(".cap-req")).toContainText(`${Math.round(list.summary.requestedPct!)}%`);
    await expect(p.locator("main .card.stat")).toHaveCount(0);
    await expect(p.locator("main .card h2")).toHaveText([s.forecasts.title, s.rightsizing.title]);
    const line = (await p.locator(".ai-line").boundingBox())!;
    const chart = (await p.locator(".card.cc").first().boundingBox())!;
    expect(line.y + line.height).toBeLessThanOrEqual(chart.y);
    expect(chart.y + chart.height).toBeLessThan(900);
  });

  test("申请的和实际用的：先列十二个，其余点开；先后照后端给的", async ({ page: p, app, backend, t }) => {
    const sizing = infraData["GET /api/v2/capacity/rightsizing"];
    const items = Array.from({ length: 20 }, (_, i) => ({ ...sizing.items[0], workload: { ...sizing.items[0].workload, name: `svc-${i}` } }));
    backend.on("GET /api/v2/capacity/rightsizing", { ...sizing, items });
    await app.open(paths.capacity());
    const rows = p.getByRole("table", { name: t.ui.capacity.rightsizing.title }).locator(".tr:not(.th)");
    await expect(rows).toHaveCount(12);
    await expect(rows.first()).toContainText("svc-0");
    await p.locator(".cap-size .more-rows").click();
    await expect(rows).toHaveCount(20);
  });

  for (const language of ["zh", "ja", "en"] as const) {
    test.describe(language, () => {
      test.use({ language });
      test("手机宽度不横着滚", async ({ page: p, app }) => {
        await addProbe(p);
        await p.setViewportSize({ width: 390, height: 844 });
        await app.open(paths.capacity());
        await expectFits(p);
        for (const block of [".cap-eta", ".cap-near", ".cap-size"]) expect(await p.locator(`${block} .tblwrap`).evaluate((el) => el.scrollWidth - el.clientWidth), block).toBe(0);
      });
    });
  }

  test("内存一直贴着上限的容器：哪个、还差多少、上限、多久了、还涨不涨；多的写一共几个，没有时整块不出现", async ({ page: p, app, backend, t }) => {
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
    await expect(card).toHaveCount(0);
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
  for (const [tooShort, line] of [[5, s.rightsizing.tooShort], [0, s.rightsizing.noUsage]] as const) {
    backend.on("GET /api/v2/capacity/forecasts", { ...list, summary: { ...list.summary, compared: 0, tooShort } });
    backend.on("GET /api/v2/capacity/rightsizing", { ...sizing, items: [], rest: { fine: 0, noData: 7, tooShort } });
    await app.open(paths.capacity());
    await expect(page.getByText(line.replace("{hours}", hours))).toBeVisible();
  }
});

test("K8s 资源：说明收进「？」；正常的不标绿，认得出是哪个服务的带它的图标，镜像写到看得出是哪一版", async ({ page: p, app }) => {
  await app.open(paths.resources("deployment"));
  const rows = p.locator(".kind-list .tr:not(.th)");
  await expect(rows.first()).toContainText("checkout");
  await expect(rows.first().locator(".nm > .dot")).toHaveClass(/warn/);
  await expect(p.locator(".kind-list .dot.ok, .kind-list .tag.ok")).toHaveCount(0);
  await expect(rows.first().locator(".tile")).toHaveCount(1);
  await expect(rows.first()).toContainText("checkout:3.5.6-abc1234");
  await expect(rows.first().getByTitle(/^registry\.example\.com/)).toHaveCount(1);
  await expect(p.locator("main .ph")).toHaveCount(0);
});

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(`被赶走的 Pod（${language}）`, () => {
    test.use({ language });
    test("写得出缺的是哪样，字再长也不把这一行的列挤歪", async ({ page: p, app, backend, t }) => {
      const list = infraData["GET /api/v2/pods"];
      const gone = { ...list.data[1], name: "catalog-5c8d7f9b4-aaaaa", phase: "Failed", statusLevel: "info" as const, statusReason: "EvictedDisk", ready: "0/1", restarts: 5 };
      backend.on("GET /api/v2/pods", { ...list, data: [...list.data, gone], total: list.data.length + 1 });
      await app.open(paths.resources("pod"));
      const table = p.getByRole("table", { name: t.ui.resources.kinds.pod });
      const row = table.locator(".tr", { hasText: gone.name });
      await expect(row).toContainText(new RegExp(t.ui.infra.node.pods.reasons.EvictedDisk.replace(/[()]/g, "\\$&"), "i"));
      const lefts = await table.locator(".tr").evaluateAll((rows) => rows.map((r) => Math.round(r.children[r.children.length - 2].getBoundingClientRect().left)));
      expect(new Set(lefts).size, `各行「节点」那一列从同一处开始：${lefts}`).toBe(1);
    });
  });
}

test("K8s 资源：2560 宽时左边的分类不跟着变宽，表铺满", async ({ page: p, app }) => {
  await p.setViewportSize({ width: 2560, height: 1200 });
  await app.open(paths.resources("deployment"));
  const kinds = (await p.locator(".kinds").boundingBox())!;
  const table = (await p.locator(".kind-list").boundingBox())!;
  expect(kinds.width).toBeLessThan(260);
  expect(table.width).toBeGreaterThan(1700);
});

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language });
    test("K8s 资源：手机宽度不横着滚，每个值前面写着是什么", async ({ page: p, app, t }) => {
      await addProbe(p);
      await p.setViewportSize({ width: 390, height: 844 });
      for (const kind of ["deployment", "pod", "event"]) {
        await app.open(paths.resources(kind));
        await expect(p.locator(".kind-list .tr:not(.th)").first()).toBeVisible();
        await expectFits(p);
        expect(await p.locator(".kind-list .tblwrap").evaluate((el) => el.scrollWidth - el.clientWidth), kind).toBe(0);
      }
      await app.open(paths.resources("deployment"));
      await expect(p.locator(".kind-list .tr:not(.th)").first().getByText(t.ui.resources.cols.ready, { exact: true })).toBeVisible();
    });
  });
}

test("每块盘一格：挂在两处的只有一格，快满了的标出来；手机上不横着滚", async ({ page: p, app, t }) => {
  const s = t.ui.infra.node.disks;
  await app.open("/infra/nodes/node-2");
  const tiles = p.locator(".disks .disk");
  await expect(tiles).toHaveCount(5); // 后三格是对不上分区的盘、软 RAID、内存纠错
  await expect(tiles.nth(0)).toContainText(s.outlook.never);
  await expect(tiles.nth(1)).toHaveClass(/warn/);
  await expect(tiles.nth(1)).toContainText(s.roles.data);
  await expect(tiles.nth(1)).toContainText("02-14");
  await app.open("/infra/nodes/node-3");
  await expect(tiles).toHaveCount(2);
  await expect(tiles.nth(1)).toContainText("/mnt/data");
  await expect(tiles.nth(1)).not.toHaveClass(/warn|crit/);
  await tiles.nth(1).locator("summary").click();
  await expect(tiles.nth(1).getByText("/srv/share/data", { exact: false })).toBeVisible();
  const box = (await tiles.nth(1).boundingBox())!;
  const hint = (await tiles.nth(1).locator(".hint > div").boundingBox())!;
  expect(hint.x).toBeGreaterThanOrEqual(0);
  expect(box.width).toBeGreaterThan(200);
});
