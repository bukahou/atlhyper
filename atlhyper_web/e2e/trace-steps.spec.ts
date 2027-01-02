/** 一条链路：每一步是谁做的看颜色与图标，红的只给出错，两边各记一段的合成一行、点开看得到两边 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { browseTrace, manyApps } from "./data/identity";
import { TRACE_ID } from "./data/telemetry";
import { all } from "./support/many";
import { expect, test } from "./support/test";

test.beforeEach(({ backend }) => {
  all(backend, manyApps);
  backend.on("GET /api/v2/observe/traces/{id}", { message: "ok", data: browseTrace });
});

test("成功的链路：一处红的都没有，最慢的标黄；条的颜色跟着服务", async ({ page, app, t }) => {
  const d = t.ui.traces.detail;
  await app.open(paths.trace(TRACE_ID));
  const steps = page.locator(".trace-step");
  await expect(steps).toHaveCount(22); // 40 段
  await expect(page.locator("main").locator(".tag.crit, .dot.crit, .trace-step.failed, .mtile.crit")).toHaveCount(1); // 只有日志里那条错误的圆点
  await expect(steps.filter({ hasText: d.slowest })).toHaveCount(1);
  await expect(steps.filter({ hasText: d.slowest })).toContainText("select drama");
  const hue = async (name: string) => (await steps.filter({ hasText: name }).first().locator(".step-track").getAttribute("class"))?.match(/hue\d/)?.[0];
  const tile = async (name: string) => (await steps.filter({ hasText: name }).first().locator(".tile").getAttribute("class"))?.match(/hue\d/)?.[0];
  expect(await hue("MusicService")).toBe(await tile("MusicService"));
  expect(await hue("select music_album")).toBe(await hue("MusicService")); // 查数据库用发起它的那个服务的颜色
  expect(await hue("MusicService")).not.toBe(await hue("LibraryService"));
});

test("点一行，当场看到两边各自花了多久；同一种小调用点开看每一次", async ({ page, app, t }) => {
  const d = t.ui.traces.detail;
  await app.open(paths.trace(TRACE_ID));
  const step = page.locator(".trace-step", { hasText: "UserService/GetPermissions" });
  await step.getByRole("button").click();
  await expect(step.locator(".two-sides")).toContainText(fill(d.waited, { ms: "11 毫秒" }));
  await expect(step.locator(".two-sides")).toContainText(fill(d.worked, { ms: "10 毫秒" }));
  await step.getByRole("button").first().click();
  await expect(step.locator(".two-sides")).toHaveCount(0);
  await page.locator(".trace-step", { hasText: "×3" }).getByRole("button").click();
  await expect(page.locator(".trace-step")).toHaveCount(25);
});

test("经过了谁、时间花在哪都在第一屏", async ({ page, app, t }) => {
  const d = t.ui.traces.detail;
  await app.open(paths.trace(TRACE_ID));
  for (const title of [d.path, d.time]) await expect(page.getByRole("heading", { name: title })).toBeInViewport();
  // 停在哪一块上，写它被调用几次、一共等了多久
  await expect(page.locator(".mtile", { hasText: /redis/i })).toHaveAttribute("title", new RegExp(fill(d.pathCalls, { n: 3, ms: "5 毫秒" })));
  await expect(page.locator(".trace-top .mtile")).toHaveCount(9);
  await expect(page.locator(".trace-top .mtile.warn")).toContainText("MySQL");
  await expect(page.locator(".time-legend")).toContainText("media 78%");
});

test("出错的链路：先说错在哪，那一步已经展开", async ({ page, app, backend }) => {
  const failed = "s16";
  const spans = browseTrace.spans.map((s) => (s.spanId === failed ? { ...s, statusCode: "Error", error: { type: "Timeout", message: "context deadline exceeded" } } : s));
  const steps = browseTrace.flow.steps.map((s) => (s.id === failed ? { ...s, failed: true } : s));
  backend.on("GET /api/v2/observe/traces/{id}", { message: "ok", data: { ...browseTrace, spans, hasError: true, focusSpanId: failed, flow: { ...browseTrace.flow, steps, runs: [] } } });
  await app.open(paths.trace(TRACE_ID));
  await expect(page.locator(".trace-step.failed")).toHaveCount(1);
  await expect(page.locator(".trace-step.failed .step-detail")).toContainText("context deadline exceeded");
  await expect(page.locator(".mlink.crit")).toHaveCount(0);
});

test("几千步的：先画一部分，最慢的那一步一定在里面", async ({ page, app, backend, t }) => {
  const base = browseTrace.flow.steps[1];
  const many = Array.from({ length: 3000 }, (_, i) => ({ ...base, id: `m${i}`, text: `step ${i}`, offsetMs: i * 0.05, durationMs: 0.05, slowest: i === 240 }));
  backend.on("GET /api/v2/observe/traces/{id}", { message: "ok", data: { ...browseTrace, flow: { ...browseTrace.flow, steps: [browseTrace.flow.steps[0], ...many], runs: [] } } });
  await app.open(paths.trace(TRACE_ID));
  await expect(page.locator(".trace-step").filter({ hasText: t.ui.traces.detail.slowest })).toBeVisible();
  expect(await page.locator(".trace-step").count()).toBeLessThan(400);
  await page.getByRole("button", { name: fill(t.ui.states.moreRows, { n: 3001 - 242 }) }).click();
  await expect(page.locator(".trace-step")).toHaveCount(3001);
});
