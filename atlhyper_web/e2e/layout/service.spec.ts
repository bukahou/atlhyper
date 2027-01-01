/** 服务详情的版面：没有异常时三张图在第一屏，左右两张卡不留大片空白 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { changes, single } from "../data/changes";
import { checkoutDetail, checkoutReleases, servicesData, usageSeries } from "../data/services";
import { ago, DAY, HOUR } from "../data/time";
import type { Page } from "@playwright/test";
import { expect, test } from "../support/test";
import { contentHeights, expectOnFirstScreen, tops } from "./support";

const page = paths.service("shop", "checkout");
const RELEASES = "GET /api/v2/observe/services/{namespace}/{name}/releases";

/** 一张图：标题里有它的那一格 */
const plot = (p: Page, title: string) => p.locator(".plot", { has: p.getByRole("heading", { name: title, exact: true }) });

test("没有异常：不占地方，请求、失败、耗时在第一屏；平时的范围写在图上，另外几项点开看", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services.detail;
  const heap = { metric: "log_error_count", unit: "count" as const, baseline: 2, low: 0, high: 7, learning: false, samples: 400, learnAfter: 100 };
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, abnormal: [], ranges: [...checkoutDetail.ranges, heap] });
  await app.open(page);
  await expect(p.getByText(s.abnormal.title)).toHaveCount(0);
  for (const title of [s.charts.rps, s.charts.error, s.charts.latency]) await expectOnFirstScreen(p, plot(p, title));
  await expect(plot(p, s.charts.rps)).toContainText("平时在 30/秒 – 55/秒");
  await expect(plot(p, s.charts.latency)).toContainText("P99 平时在 240 毫秒 – 305 毫秒");
  await expect(p.locator(".svc-plots .ar-band")).toHaveCount(3);
  // 图上写过的不再说一遍
  await p.getByRole("button", { name: fill(s.abnormal.rangesShow, { n: 1 }) }).click();
  await expect(p.locator(".usual")).toHaveText(`${s.abnormal.metrics.log_error_count}平时在 0 – 7`);
});

test("还在学平时的样子：图上不画横带，写明还在学；没有失败过的图不是红的", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services.detail;
  const learning = { ...checkoutDetail.series.rpsBand!, learning: true, samples: 12 };
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, service: { ...checkoutDetail.service, errorPct: 0 }, series: { ...checkoutDetail.series, rpsBand: learning } });
  await app.open(page);
  await expect(plot(p, s.charts.rps)).toContainText(fill(s.abnormal.learning, { n: 12, of: 100 }));
  await expect(p.locator(".svc-plots .ar-band")).toHaveCount(2);
  await expect(p.locator(".svc-error")).toHaveCount(0);
});

test("有异常：排在三张图前面", async ({ page: p, app, t }) => {
  const s = t.ui.services.detail;
  await app.open(page);
  const [abnormal] = await tops(p.locator(".card", { hasText: s.abnormal.title }));
  const [chart] = await tops(plot(p, s.charts.rps));
  expect(abnormal).toBeLessThan(chart);
  await expect(p.locator(".svc-error")).toHaveCount(1);
});

test("指着一张图：三张一起看那一刻，移开换回整段时间的", async ({ page: p, app, t }) => {
  const c = t.ui.services.detail.charts;
  await app.open(page);
  const rps = plot(p, c.rps);
  await expect(rps.locator("header")).toContainText(c.overall);
  await plot(p, c.latency).locator("svg").hover({ position: { x: 60, y: 60 } });
  await expect(p.locator(".svc-plots .ar-at")).toHaveCount(3);
  await expect(rps.locator("header")).not.toContainText(c.overall);
  await p.mouse.move(2, 2);
  await expect(rps.locator("header")).toContainText(c.overall);
});

test("这段时间没有发布：不占地方", async ({ page: p, app, backend }) => {
  backend.on(RELEASES, { workload: "shop/deployment/checkout", sideMinutes: 30, verdictMinRequests: 100, verdictMinMinutes: 5, releases: [] });
  await app.open(page);
  await expect(p.locator(".svc-rel")).toHaveCount(0);
});

test("先后：现在好不好、谁调它与它调谁、接口、最近的变更，Pod、代码来源、接入体检在最后", async ({ page: p, app, t }) => {
  const s = t.ui.services.detail;
  await app.open(page);
  const heading = (name: string) => p.getByRole("heading", { name, exact: true });
  const at: number[] = [];
  for (const item of [p.locator(".svc-plots").first(), heading(s.calls.title), heading(s.changes), p.locator(".plot", { hasText: t.ui.podSeries.cpu }), p.getByRole("button", { name: t.ui.codeSources.card.title }), p.getByRole("button", { name: t.ui.conformance.title })]) at.push(...(await tops(item)));
  expect(at).toEqual([...at].sort((a, b) => a - b));
  const [calls] = await tops(heading(s.calls.title));
  const [operations] = await tops(heading(s.operations.title));
  expect(calls).toBe(operations);
});

test("认不出工作负载、没有调用关系：这几块不出现，不写「没有」", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services.detail;
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, workload: null, callers: [], callees: [], entryHosts: [], failingOperations: [] });
  await app.open(page);
  await expect(p.getByRole("table", { name: s.operations.slowest })).toBeVisible();
  const slowest = p.getByRole("table", { name: s.operations.slowest }).locator(".tr:not(.hd)");
  await expect(slowest.last()).toContainText(fill(s.operations.few, { n: 1 })); // 只请求过一次的排在后面、写明只有几次
  for (const title of [s.calls.title, s.changes]) await expect(p.getByRole("heading", { name: title, exact: true })).toHaveCount(0);
  await expect(p.getByText(t.ui.podSeries.cpu)).toHaveCount(0);
  await expect(p.getByText(s.operations.failing)).toHaveCount(0);
});

test("点一个接口：到链路页，只留下它并且开着", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, failingOperations: [{ ...checkoutDetail.failingOperations[0], name: "POST /api/v1/orders/{orderId}/payments" }] });
  await app.open(page);
  await p.getByRole("table", { name: t.ui.services.detail.operations.failing }).getByRole("link").first().click();
  const rows = p.locator(".op-table .tr-btn");
  await expect(rows).toHaveCount(1);
  await expect(rows).toHaveAttribute("aria-expanded", "true");
  await rows.click();
  await expect(rows).toHaveAttribute("aria-expanded", "false");
});

test("调用的服务很多：先列几个，另外的点开；左右两张卡差不多高", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services.detail;
  const callee = checkoutDetail.callees[1];
  const operation = checkoutDetail.operations[1];
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", {
    ...checkoutDetail,
    callees: Array.from({ length: 14 }, (_, i) => ({ ...callee, name: `backend-${i}` })),
    operations: Array.from({ length: 30 }, (_, i) => ({ ...operation, name: `GET /api/v1/items/${i}` })),
  });
  const row = single(changes[1]);
  backend.on("GET /api/v2/changes", ({ query }) => {
    const rows = Array.from({ length: Number(query.get("limit")) }, (_, i) => ({ ...row, id: `chg-${i}` }));
    return { window: { minutes: 60, from: row.at, to: row.at }, filters: { kinds: [], origins: [] }, rows, total: 300, nextOffset: null };
  });
  await app.open(page);
  const card = (title: string) => p.locator(".card", { has: p.getByRole("heading", { name: title, exact: true }) });
  for (const pair of [[card(s.calls.title), card(s.operations.title)], [card(s.slow.title), card(s.changes)]]) {
    const [a, b] = await contentHeights(pair);
    expect(Math.abs(a - b), `${a} 与 ${b}`).toBeLessThan(160);
  }
  await card(s.calls.title).getByRole("button", { name: /9/ }).click();
  await expect(p.getByText("backend-13")).toBeVisible();
});

/** 一周里发布了 31 次，最新的在前 */
const manyReleases = {
  ...checkoutReleases,
  releases: Array.from({ length: 31 }, (_, i) => {
    const at = ago(5 * HOUR + i * 5.3 * HOUR);
    const base = checkoutReleases.releases[0];
    return { ...base, at, change: { ...base.change, id: `r${i}`, at } };
  }),
};

test("一周发布了 31 次：时刻先列 5 个，其余收着；图上挤在一起的合成几条", async ({ page: p, app, backend, t }) => {
  backend.on(RELEASES, manyReleases);
  await app.open(page);
  await p.getByRole("button", { name: t.ui.shell.ranges["7d"] }).click();
  await app.settled();
  const card = p.locator(".svc-rel");
  await expect(card.locator(".chip")).toHaveCount(5);
  await expect(card.locator(".chip.on")).toHaveCount(0); // 点了才在图下面打开
  const chart = plot(p, t.ui.services.detail.charts.latency);
  const lines = await chart.locator(".rel").count();
  expect(lines).toBeGreaterThan(1);
  expect(lines).toBeLessThanOrEqual(14);
  // 点图上最早的那一条：收着的那一次也列出来，标成选中
  await chart.locator(".rel .rh").first().click();
  await expect(card.locator(".chip")).toHaveCount(6);
  await expect(card.locator(".chip.on")).toHaveCount(1);
  await expect(card.getByRole("table")).toBeVisible();
  await card.locator(".more-rows").click();
  await expect(card.locator(".chip")).toHaveCount(31);
});

test("顶上那句说发布后变慢了：标题旁不标「正常」；图头与那句是同一个数", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services;
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, abnormal: [], service: { ...checkoutDetail.service, p95Ms: 75, status: { tone: "ok", code: "ok" } } });
  backend.on("GET /api/v2/insights/service", {
    scope: "service", tone: "warn", actions: [], detail: [],
    headline: { code: "service.release_slower", params: { at: ago(DAY), minutes: 30, metric: "P95", beforeMs: 52, afterMs: 193, span: 3600 } },
  });
  await app.open(page);
  await expect(p.locator(".ai-line, .ai").first()).toContainText("52 毫秒");
  await expect(p.getByRole("heading", { level: 1 }).getByText(s.status.ok, { exact: true })).toHaveCount(0);
  await expect(plot(p, s.detail.charts.latency).locator("header")).toHaveText(`${s.detail.charts.latency}75 毫秒${s.detail.charts.overall}`);
});

test("最慢的请求：选 7 天、时间带日期时，最右边的成功 / 出错也露在外面", async ({ page: p, app, t }) => {
  await app.open(page);
  await p.getByRole("button", { name: "7 天", exact: true }).click();
  const table = p.getByRole("table", { name: t.ui.traces.list.title });
  await expect(table.getByRole("link").first()).toContainText("02-01");
  expect(await table.evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0);
  const card = (await p.locator(".card", { has: table }).boundingBox())!;
  const last = (await table.getByRole("link").first().locator(":scope > span").last().boundingBox())!;
  expect(card.x + card.width - last.x - last.width, "右边留着卡片的边距").toBeGreaterThan(8);
});

test("Pod CPU 图下面写着哪个容器被限流、占多少、哪个 Pod 最多；没被限的不占一行", async ({ page: p, app, backend, t }) => {
  await app.open(page);
  const texts = t.ui.podSeries;
  const card = p.locator(".plot", { hasText: texts.cpu });
  await expect(card.locator(".t-warn")).toHaveText(`${fill(texts.throttleHigh, { name: "app", pct: 26.4 })}${fill(texts.throttleWorst, { pod: "checkout-7d9f8b6c5-x2k4j", pct: 41.2 })}`);
  await expect(card).not.toContainText("envoy");

  // 旧版 Station 不带这一项：图照旧，一个字都不多写
  backend.on("GET /api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series", ({ query }) => ({ ...usageSeries(query.get("metric") ?? ""), throttling: null }));
  await app.open(page);
  await expect(card.locator("svg").first()).toBeVisible();
  await expect(card.locator(".plot-say")).toHaveCount(0);
});

test("Pod 的 CPU、内存与上面三张一样：指着一张，两张都换成那一刻的；上限是一条虚线，写在标题下面", async ({ page: p, app, t }) => {
  await app.open(page);
  const plots = p.locator(".plot").filter({ hasText: /Pod/ });
  await expect(plots).toHaveCount(2);
  for (const plot of await plots.all()) await expect(plot.locator("line.th")).toHaveCount(1);
  await expect(plots.first()).toContainText(fill(t.ui.podSeries.limit, { value: fill(t.ui.podSeries.cores, { n: 1 }) }));
  const now = await plots.locator("header strong").allTextContents();
  await plots.first().locator("svg").hover({ position: { x: 90, y: 60 } });
  await expect(plots.locator(".ar-at")).toHaveCount(2);
  expect(await plots.locator("header strong").allTextContents()).not.toEqual(now);
});

test("运行时：几张图同一个样子，Go 没有回收停顿时不占一格，写一句", async ({ page: p, app, backend, t }) => {
  const RUNTIME = "GET /api/v2/observe/runtime/{namespace}/{service}";
  const c = t.ui.services.runtime.charts;
  await app.open(paths.service("shop", "checkout", "runtime"));
  await expect(p.locator(".plot")).toHaveCount(4);
  const answer = servicesData[RUNTIME];
  backend.on(RUNTIME, { ...answer, gcPauseP99Ms: null, gcPauseSeries: [] });
  await app.open(paths.service("shop", "checkout", "runtime"));
  await expect(p.locator(".plot")).toHaveCount(3);
  await expect(p.getByText(c.gcNone)).toBeVisible();
});

test("配置页签：sidecar 的镜像与资源列出来、标明是 sidecar", async ({ page: p, app, t }) => {
  const c = t.ui.services.detail.config;
  await app.open(paths.service("shop", "checkout", "config"));
  const card = p.locator(".card", { has: p.getByRole("heading", { name: c.title, exact: true }) });
  const name = fill(t.ui.resources.detail.sidecarName, { name: "tls-proxy" });
  await expect(card.getByText(`${c.image} · ${name}`)).toBeVisible();
  await expect(card.getByText("registry.example.com/platform/tls-proxy:1.8.2")).toBeVisible();
  await expect(card.getByText(`${c.memory} · ${name}`)).toBeVisible();
  await expect(card.getByText(`${c.image} · checkout`)).toBeVisible();
});

test("换镜像：选到 sidecar 时说还不能在这里换，提交不了；换回主容器照常", async ({ page: p, app, backend, t }) => {
  const o = t.ui.ops;
  backend.on("GET /api/v2/ops/preview", {
    kind: "deployment", action: "image", facts: [], warnings: [], argo: null, impact: null,
    containers: [{ name: "checkout", image: "checkout:3.5.6", sidecar: false }, { name: "tls-proxy", image: "tls-proxy:1.8.2", sidecar: true }],
  });
  await app.open(paths.service("shop", "checkout", "config"));
  await p.getByRole("button", { name: o.actions.image }).click();
  const dialog = p.getByRole("dialog");
  const confirm = dialog.getByRole("button", { name: o.confirm.image });
  await dialog.getByLabel(o.fields.image).fill("checkout:3.5.7");
  await expect(confirm).toBeEnabled();
  await dialog.getByLabel(o.fields.container).selectOption("tls-proxy");
  await expect(dialog.getByText(fill(o.fields.sidecarLocked, { container: "tls-proxy" }))).toBeVisible();
  await expect(confirm).toBeDisabled();
  await dialog.getByLabel(o.fields.container).selectOption("checkout");
  await expect(confirm).toBeEnabled();
});

test("手机上：选中的页签整个看得见，条数后到、页签变宽了也一样", async ({ page: p, app, t }) => {
  await p.setViewportSize({ width: 390, height: 844 });
  for (const tab of ["runtime", "config"] as const) {
    await app.open(paths.service("shop", "checkout", tab));
    const strip = (await p.getByRole("tablist").first().boundingBox())!;
    const on = (await p.getByRole("tab", { name: t.ui.services.detail.tabs[tab], exact: true }).boundingBox())!;
    expect(on.x, tab).toBeGreaterThanOrEqual(strip.x - 1);
    expect(on.x + on.width, tab).toBeLessThanOrEqual(strip.x + strip.width + 1);
  }
});
