/** 服务详情的版面：没有异常时三张图在第一屏，左右两张卡不留大片空白 */
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { changes, single } from "../data/changes";
import { checkoutDetail, checkoutReleases, usageSeries } from "../data/services";
import { ago, DAY, HOUR } from "../data/time";
import { expect, test } from "../support/test";
import { contentHeights, expectOnFirstScreen, tops } from "./support";

const page = paths.service("shop", "checkout");
const RELEASES = "GET /api/v2/observe/services/{namespace}/{name}/releases";

test("没有异常：收成一行，请求量、错误率、延迟在第一屏；点开看平时的范围", async ({ page: p, app, backend, t }) => {
  const s = t.ui.services.detail;
  backend.on("GET /api/v2/observe/services/{namespace}/{name}", { ...checkoutDetail, abnormal: [] });
  await app.open(page);
  for (const title of [s.charts.rps, s.charts.error, s.charts.latency]) await expectOnFirstScreen(p, p.locator(".card.cc", { hasText: title }).first());
  const line = p.locator(".card", { hasText: s.abnormal.none });
  expect((await line.boundingBox())!.height).toBeLessThan(50);
  await line.getByRole("button").click();
  await expect(line.getByText("240 毫秒 – 305 毫秒")).toBeVisible();
});

test("有异常：排在三张图前面", async ({ page: p, app, t }) => {
  const s = t.ui.services.detail;
  await app.open(page);
  const [abnormal] = await tops(p.locator(".card", { hasText: s.abnormal.title }));
  const [chart] = await tops(p.locator(".card.cc", { hasText: s.charts.rps }));
  expect(abnormal).toBeLessThan(chart);
});

test("这段时间没有发布：写一行，不占一张卡", async ({ page: p, app, backend, t }) => {
  const r = t.ui.services.detail.releases;
  backend.on(RELEASES, { workload: "shop/deployment/checkout", sideMinutes: 30, verdictMinRequests: 100, verdictMinMinutes: 5, releases: [] });
  await app.open(page);
  await expect(p.getByText(r.none)).toBeVisible();
  await expect(p.locator(".card", { hasText: r.none })).toHaveCount(0);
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
  const r = t.ui.services.detail.releases;
  backend.on(RELEASES, manyReleases);
  await app.open(page);
  await p.getByRole("button", { name: t.ui.shell.ranges["7d"] }).click();
  await app.settled();
  const card = p.locator(".card", { hasText: r.title });
  await expect(card.locator(".chip")).toHaveCount(5);
  const chart = p.locator(".card.cc", { hasText: t.ui.services.detail.charts.latency });
  const lines = await chart.locator(".rel").count();
  expect(lines).toBeGreaterThan(1);
  expect(lines).toBeLessThanOrEqual(14);
  // 点图上最早的那一条：收着的那一次也列出来，标成选中
  await chart.locator(".rel .rh").first().click();
  await expect(card.locator(".chip")).toHaveCount(6);
  await expect(card.locator(".chip.on")).toHaveCount(1);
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
  await expect(p.locator(".card.cc", { hasText: s.detail.charts.latency }).locator(".cc-hd strong")).toHaveText(`75 毫秒${s.detail.charts.overall}`);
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
  const card = p.locator(".card", { hasText: texts.cpu }).first();
  await expect(card.locator(".t-warn")).toHaveText(`${fill(texts.throttleHigh, { name: "app", pct: 26.4 })}${fill(texts.throttleWorst, { pod: "checkout-7d9f8b6c5-x2k4j", pct: 41.2 })}`);
  await expect(card).not.toContainText("envoy");

  // 旧版 Station 不带这一项：图照旧，一个字都不多写
  backend.on("GET /api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series", ({ query }) => ({ ...usageSeries(query.get("metric") ?? ""), throttling: null }));
  await app.open(page);
  await expect(card.locator("svg").first()).toBeVisible();
  await expect(card.locator("p.sm")).toHaveCount(0);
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
