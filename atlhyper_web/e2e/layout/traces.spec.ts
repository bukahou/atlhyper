/** 链路瀑布图与日志列表：名字看得全，连着重复的查询合成一行 */
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { chattyTrace, TRACE_ID } from "../data/telemetry";
import { expect, test } from "../support/test";
import { tops } from "./support";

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

test("没选服务：先列失败的、再列比平时慢的，写出是哪个服务收到的；选了服务照旧按耗时列", async ({ page: p, app, backend, t }) => {
  const s = t.ui.traces;
  await app.open(paths.traces());
  const card = p.locator(".card", { hasText: s.problems.hint });
  const tags = await card.locator(".tr .tag").allInnerTexts();
  expect(tags.slice(0, 3)).toEqual([s.list.error, s.list.error, s.list.error]);
  expect(tags.slice(3)).toEqual(Array(4).fill(s.list.slower));
  await expect(card.locator("a.tr").first()).toContainText("webPOST /checkout");
  expect(backend.callsTo("GET /api/v2/observe/traces").at(-1)!.query.problems).toBe("true");
  // 散点图填满卡片：旁边那张更高时下面不留一大块空白
  const dots = (await p.locator(".cc-fill").boundingBox())!;
  const chart = (await p.locator(".cc-fill .chart").boundingBox())!;
  expect(dots.y + dots.height - (chart.y + chart.height)).toBeLessThan(20);

  await p.getByLabel(s.filters.service).selectOption("checkout");
  await app.settled();
  await expect(p.getByText(s.list.hint)).toBeVisible();
});

test("日志页打开先看得到最多的 3 种错误，点了去那一种", async ({ page: p, app, t }) => {
  await app.open(paths.logs());
  const card = p.locator(".card", { hasText: t.ui.logs.topErrors.title });
  await expect(card.locator("a.tr")).toHaveCount(3);
  const [errors] = await tops(card);
  const [list] = await tops(p.locator(".card", { hasText: t.ui.logs.list.title }).last());
  expect(errors).toBeLessThan(list);
  await card.locator("a.tr").first().click();
  await expect(p).toHaveURL(/\/errors\//);
});
