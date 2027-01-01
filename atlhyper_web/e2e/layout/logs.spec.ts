/** 日志页的先后：搜索在最上面，日志从第一屏就开始；级别的条数就是筛选；细柱图拖一段只看那一段 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { containerLogs, logs, telemetryData } from "../data/telemetry";
import { machines } from "../data/machines";
import { ago, DAY } from "../data/time";
import { expect, test } from "../support/test";

const LIST = "POST /api/v2/observe/logs/query" as const;
const HISTOGRAM = "GET /api/v2/observe/logs/histogram" as const;
const ERRORS = "GET /api/v2/errors" as const;

test("第一屏里先是搜索，再是级别、细柱图，日志在一屏的上半截就开始；手机上也是这个先后、不横着滚", async ({ page: p, app, t }) => {
  await app.open(paths.logs());
  const s = t.ui.logs;
  for (const width of [1440, 390]) {
    await p.setViewportSize({ width, height: 900 });
    const y = async (what: string) => (await p.locator(what).first().boundingBox())!.y;
    const [search, levels, strip, first] = [await y(".log-head input"), await y(".log-levels .chip"), await y(".strip"), await y(".loglist .logrow")];
    expect(search).toBeLessThan(levels);
    expect(levels).toBeLessThan(strip);
    expect(strip).toBeLessThan(first);
    expect(first, `${width}：第一条日志`).toBeLessThan(width === 1440 ? 400 : 700);
    await expect.poll(() => p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  }
  await expect(p.getByLabel(s.search)).toBeEnabled();
});

test("每行写方法、状态、用了多久，出错的状态标红；字段里没有这些的照样显示正文", async ({ page: p, app, backend }) => {
  const reply = telemetryData[LIST];
  const failed = { ...logs[0], body: "request completed", request: { method: "GET", path: "/orders", status: 504, failed: true, durationMs: 5002 } };
  backend.on(LIST, { ...reply, data: { ...reply.data, logs: [failed, ...logs] } });
  await app.open(paths.logs());
  const rows = p.locator(".loglist .logrow");
  await expect(rows.nth(0)).toContainText("request completed /orders");
  await expect(rows.nth(0).locator(".req.crit")).toHaveText("GET 504");
  await expect(rows.nth(0).locator(".took")).toHaveText("5 秒");
  await expect(rows.filter({ hasText: "/products/42" }).locator(".req")).toHaveText("GET 200");
  const plain = rows.filter({ hasText: "cache refreshed" });
  await expect(plain).toHaveCount(1);
  await expect(plain.locator(".req")).toHaveText("");

  // 一条带着请求的都没有：不留两列空的
  backend.on(LIST, { ...reply, data: { ...reply.data, logs: logs.map((x) => ({ ...x, request: undefined })) } });
  await app.open(paths.logs());
  await expect(rows).toHaveCount(logs.length);
  await expect(p.locator(".loglist .req").first()).toBeHidden();
});

test("级别的条数点了就筛，再点就放开；没有的级别不列", async ({ page: p, app, backend, t }) => {
  const s = t.ui.logs;
  const reply = telemetryData[HISTOGRAM];
  backend.on(HISTOGRAM, { ...reply, data: { ...reply.data, levels: { ...reply.data.levels, other: 0 } } });
  await app.open(paths.logs());
  const chips = p.getByRole("group", { name: s.filters.level });
  await expect(chips.getByRole("button", { name: new RegExp(`^${s.levels.other}`) })).toHaveCount(0);
  const error = chips.getByRole("button", { name: new RegExp(`^${s.levels.error}`) });
  await error.click();
  await expect(error).toHaveAttribute("aria-pressed", "true");
  await app.settled();
  expect((backend.callsTo(LIST).at(-1)!.body as { level: string }).level).toBe("ERROR");
  expect(backend.callsTo(HISTOGRAM).at(-1)!.query.level).toBe("ERROR");
  await error.click();
  await expect(error).toHaveAttribute("aria-pressed", "false");
  await expect(chips.getByRole("button", { name: new RegExp(`^${s.levelAll}`) })).toHaveAttribute("aria-pressed", "true");
});

test("按来源筛：容器输出有几条、点了只看它；列表与柱图同一个条件", async ({ page: p, app, backend, t }) => {
  const s = t.ui.logs;
  await app.open(paths.logs());
  const container = p.locator(".facets").getByRole("button", { name: new RegExp(`^${s.sources.container}`) });
  await expect(container).toContainText(containerLogs.toLocaleString("en-US"));
  await container.click();
  await app.settled();
  expect((backend.callsTo(LIST).at(-1)!.body as { kind: string }).kind).toBe("container");
  expect(backend.callsTo(HISTOGRAM).at(-1)!.query.kind).toBe("container");
});

test("细柱图：有错的格子标红；拖一段就只看那一段，只点一下不变", async ({ page: p, app, t }) => {
  await app.open(paths.logs());
  const strip = p.locator(".strip");
  await expect(strip.locator("em").first()).toBeVisible();
  const box = (await strip.boundingBox())!;
  const at = (share: number) => [box.x + box.width * share, box.y + box.height / 2] as const;
  await p.mouse.click(...at(0.5));
  await expect(p).not.toHaveURL(/from=/);
  await p.mouse.move(...at(0.25));
  await p.mouse.down();
  await p.mouse.move(...at(0.5), { steps: 4 });
  await p.mouse.up();
  await expect(p).toHaveURL(/[?&]from=.*&to=/);
  await expect(p.locator(".log-head input")).toHaveAttribute("placeholder", t.ui.logs.search);
});

test("出现最多的错误只有一行，点了去那一种；没有错误时不出现，没取到时说没取到", async ({ page: p, app, backend, t }) => {
  const s = t.ui.logs.topErrors;
  await app.open(paths.logs());
  await expect(p.locator(".log-top")).toHaveCount(1);
  await expect(p.locator(".log-top")).toContainText(s.title);
  await p.locator(".log-top a").first().click();
  await expect(p).toHaveURL(/\/errors\//);

  backend.on(ERRORS, async (req) => {
    const { errorsData } = await import("../data/errors");
    const reply = errorsData[ERRORS];
    const list = typeof reply === "function" ? await (reply as (r: typeof req) => unknown)(req) : reply;
    return { ...(list as object), items: [], summary: { ...(list as { summary: object }).summary, kinds: 0 } } as never;
  });
  await app.open(paths.logs());
  await expect(p.locator(".loglist .logrow").first()).toBeVisible();
  await expect(p.locator(".log-top")).toHaveCount(0);
  expect(fill(s.all, { n: 0 })).not.toBe("");
});

for (const width of [1440, 390]) {
  test(`每个字宽一点的机器上，时间、方法与状态、耗时也不截掉一截（${width}）`, async ({ page: p, app, backend }) => {
    test.slow();
    await p.setViewportSize({ width, height: 900 });
    const list = telemetryData[LIST];
    const asked = { method: "DELETE", path: "/orders", status: 504, failed: true, durationMs: 5002 };
    const days = { from: ago(2 * DAY), to: ago(0) };
    const machine = paths.machineLogs(machines[0].name);
    for (const request of [asked, undefined]) {
      backend.on(LIST, { ...list, data: { ...list.data, logs: logs.map((x) => ({ ...x, request })) } });
      for (const path of [paths.logs(), paths.logs(undefined, days), machine, `${machine}&${new URLSearchParams(days)}`]) {
        await app.open(path);
        await expect(p.locator(".logrow").first()).toBeVisible();
        // 有的机器上等宽字的每个字取整到整像素，比这里宽半个
        await p.evaluate(() => {
          const wider = new CSSStyleSheet();
          wider.replaceSync(".logrow *{letter-spacing:.5px!important}");
          document.adoptedStyleSheets = [wider];
        });
        const short = () => p.locator(".logrow :is(.num,.req,.took,.tag)").evaluateAll((all) => all.filter((x) => x.clientWidth > 0 && x.scrollWidth > x.clientWidth).map((x) => `${x.className} ${x.textContent}`));
        await expect.configure({ soft: true }).poll(short, { message: `${request ? "带着请求的" : "没有请求的"} ${path}` }).toEqual([]);
      }
    }
  });
}
