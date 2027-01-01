/** 链路瀑布图与日志列表：名字看得全，连着重复的查询合成一行；链路页的接口清单与点开的一行 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { chattyTrace, telemetryData, TRACE_ID } from "../data/telemetry";
import { expect, test } from "../support/test";

const truncated = (els: Element[]) => els.filter((el) => el.scrollWidth > el.clientWidth || el.scrollHeight > el.clientHeight + 1).map((el) => el.textContent);

for (const width of [1440, 400]) {
  test.describe(`${width} 宽`, () => {
    test.use({ viewport: { width, height: 800 } });

    test("服务名写得全；连着重复的查询收成一行，点开列全、能收起", async ({ page: p, app, backend, t }) => {
      backend.on("GET /api/v2/observe/traces/{id}", { message: "ok", data: chattyTrace });
      await app.open(paths.trace(TRACE_ID));
      const steps = p.locator(".trace-step");
      await expect(steps).toHaveCount(5);
      expect(await steps.locator("b").evaluateAll(truncated)).toEqual([]);
      const run = steps.filter({ hasText: "×24" }).getByRole("button");
      // 一行里画出每一次
      await expect(run.locator(".step-track u")).toHaveCount(24);
      await run.click();
      await expect(steps).toHaveCount(29);
      await steps.getByRole("button", { name: fill(t.ui.traces.detail.runHide, { n: 24 }) }).click();
      await expect(steps).toHaveCount(5);
    });
  });
}

test("日志列表：服务名有地方就写全", async ({ page: p, app }) => {
  await app.open(paths.logs());
  const services = p.locator(".logrow .svc-name");
  expect(await services.allInnerTexts()).toContain("recommendation-engine-worker");
  expect(await services.evaluateAll(truncated)).toEqual([]);
});

const LIST = "GET /api/v2/observe/traces/operations" as const;
const LATENCY = "GET /api/v2/observe/traces/operations/latency" as const;
const REQUESTS = "GET /api/v2/observe/traces/operations/requests" as const;

test.describe("接口清单", () => {
  test("占用时间最多的在前，写着几次、一般、慢的、失败；手机上不横着滚也看得到慢的与失败的", async ({ page: p, app, t }) => {
    await app.open(paths.traces());
    const rows = p.locator(".op-table .tr-btn");
    await expect(rows).toHaveCount(9);
    await expect(rows.first()).toContainText("POST /api/v1/orders/{orderId}/payments");
    await expect(rows.first().locator(".num")).toHaveText(["107", "203 毫秒", "1.24 秒", "3.74%"]);
    await expect(rows.first().locator(".num.t-warn")).toHaveText("1.24 秒");
    await expect(rows.first().locator(".num.t-crit")).toHaveText("3.74%");
    const bars = await rows.locator(".meter u").evaluateAll((all) => all.map((x) => x.getBoundingClientRect().width));
    expect([...bars].sort((a, b) => b - a)).toEqual(bars);
    await p.setViewportSize({ width: 390, height: 800 });
    await expect.poll(() => p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    for (const cell of await rows.first().locator(".num.t-warn, .num.t-crit").all()) {
      const box = (await cell.boundingBox())!;
      expect(box.x + box.width).toBeLessThanOrEqual(390);
    }
    await expect(p.getByLabel(t.ui.traces.search)).toBeVisible();
  });

  test("条数与服务都能点着筛，搜接口名与服务名；换一列排由后端排", async ({ page: p, app, backend, t }) => {
    const s = t.ui.traces;
    await app.open(paths.traces());
    const rows = p.locator(".op-table .tr-btn");
    const only = p.getByRole("group", { name: s.only.label });
    await only.getByRole("button", { name: new RegExp(`^${s.only.failed}`) }).click();
    await expect(rows).toHaveCount(1);
    await only.getByRole("button", { name: new RegExp(`^${s.only.all}`) }).click();
    await p.getByLabel(s.search).fill("products get");
    await expect(rows).toHaveCount(2);
    await p.getByLabel(s.search).fill("nothing like this");
    await expect(rows).toHaveCount(0);
    await p.getByRole("button", { name: t.ui.states.clearFilters }).click();
    await expect(rows).toHaveCount(9);
    const services = p.getByRole("group", { name: s.service.label });
    await services.getByRole("button").first().click();
    await expect(rows).toHaveCount(1);
    await services.getByRole("button").first().click();
    // 放不下的服务收在下拉里，选了一样筛
    await services.getByRole("combobox").selectOption({ label: "cart" });
    await expect(rows).toHaveCount(1);
    await expect(rows.first()).toContainText("GET /cart");
    await p.getByRole("button", { name: s.operations.p95 }).click();
    await app.settled();
    expect(backend.callsTo(LIST).at(-1)!.query.sort).toBe("p95");
  });

  test("没有失败的、没有慢的时那两个点不了；一个接口都没有时说清楚", async ({ page: p, app, backend, t }) => {
    const s = t.ui.traces;
    const reply = telemetryData[LIST];
    backend.on(LIST, { ...reply, failed: 0, slow: 0 });
    await app.open(paths.traces());
    const only = p.getByRole("group", { name: s.only.label });
    for (const name of [s.only.failed, s.only.slow]) await expect(only.getByRole("button", { name: new RegExp(`^${name}`) })).toBeDisabled();
    backend.on(LIST, { ...reply, operations: [], services: [], total: 0, failed: 0, slow: 0 });
    await app.open(paths.traces());
    await expect(p.getByText(s.operations.empty)).toBeVisible();
  });

  test("点开一行才去查它：分布里慢的标黄，点一根柱子只看那一段，点一次进那条链路", async ({ page: p, app, backend, t }) => {
    const s = t.ui.traces.spread;
    await app.open(paths.traces());
    expect(backend.callsTo(LATENCY)).toHaveLength(0);
    await p.locator(".op-table .tr-btn").first().click();
    const panel = p.locator(".op-open");
    await expect(panel.getByRole("heading", { name: s.slowest })).toBeVisible();
    await expect(panel.getByRole("heading", { name: s.failed })).toBeVisible();
    expect(backend.callsTo(REQUESTS).at(-1)!.query).toMatchObject({ service: "checkout", namespace: "shop", env: "prod", operation: "POST /api/v1/orders/{orderId}/payments" });
    const bars = panel.locator(".spread button");
    const slow = await bars.evaluateAll((all) => all.map((x) => x.classList.contains("slow")));
    expect(slow.indexOf(true)).toBeGreaterThan(0);
    expect(slow.slice(slow.indexOf(true)).every(Boolean)).toBe(true);
    await expect(panel.locator(".op-requests .tag").first()).toHaveText(s.slow);
    await expect(panel.locator(".op-requests .tag.crit").first()).toHaveText(fill(s.failStatus, { status: "504" }));

    await bars.last().click();
    await expect(bars.last()).toHaveAttribute("aria-pressed", "true");
    await expect(panel.getByRole("heading", { name: s.failed })).toHaveCount(0);
    const asked = backend.callsTo(REQUESTS).at(-1)!.query;
    expect(Number(asked.max_ms)).toBeGreaterThan(5002);
    expect(Number(asked.min_ms)).toBeLessThan(5002);
    await panel.getByRole("button", { name: s.clear }).click();
    await expect(panel.getByRole("heading", { name: s.failed })).toBeVisible();

    // 差在哪要点了才查
    const CORRELATIONS = "GET /api/v2/observe/traces/correlations" as const;
    expect(backend.callsTo(CORRELATIONS)).toHaveLength(0);
    await panel.getByRole("button", { name: t.ui.traces.compare.open }).click();
    await expect(panel.getByText("k8s.pod.name = checkout-7d9f8b6c5-x2k4j")).toBeVisible();
    expect(backend.callsTo(CORRELATIONS).at(-1)!.query).toMatchObject({ operation: "POST /api/v1/orders/{orderId}/payments", mode: "latency" });

    await panel.locator(".op-requests a").first().click();
    await expect(p).toHaveURL(new RegExp(`/traces/${TRACE_ID}`));
  });

  test("搜索框里写一条链路的编号，回车打开它", async ({ page: p, app, t }) => {
    await app.open(paths.traces());
    await p.getByLabel(t.ui.traces.search).fill(TRACE_ID.toUpperCase());
    await expect(p.getByRole("link", { name: t.ui.traces.openTrace })).toBeVisible();
    await p.getByLabel(t.ui.traces.search).press("Enter");
    await expect(p).toHaveURL(new RegExp(`/traces/${TRACE_ID}`));
  });

  test.describe("没有看链路的权限", () => {
    test.use({ viewer: "guest" });
    test("清单与分布照样看得到，一次次的请求写明要什么权限、不去查", async ({ page: p, app, backend, t }) => {
      await app.open(paths.traces());
      await p.locator(".op-table .tr-btn").first().click();
      await expect(p.locator(".op-open .spread button").first()).toBeVisible();
      await expect(p.locator(".op-open .op-requests")).toHaveCount(0);
      await expect(p.locator(".op-open").getByRole("button", { name: t.ui.traces.compare.open })).toHaveCount(0);
      expect(backend.callsTo(REQUESTS)).toHaveLength(0);
    });
  });
});
