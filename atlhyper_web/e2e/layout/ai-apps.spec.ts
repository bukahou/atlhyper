/** AI 应用：没有调用时只有一句话和最近一次；有调用时先是花了多少、失败几次、慢不慢，再是清单。一次调用照一条链路的样子 */
import { paths } from "@/lib/paths";
import { fill } from "@/lib/format/template";
import { AI_CALL, aiData } from "../data/ai";
import { ago, HOUR } from "../data/time";
import { expectFits } from "../support/fits";
import { addProbe } from "../support/page-checks";
import { expect, test } from "../support/test";

const USES = "GET /api/v2/genai/uses";
const uses = aiData[USES];
const call = paths.aiCall(AI_CALL.traceId, AI_CALL.spanId, AI_CALL.service);

test("有调用时：三张图在清单前面，失败的那张写得出几次；没用过的工具、预算收成一行", async ({ page: p, app, t }) => {
  const a = t.ui.aiApps;
  await app.open(paths.aiApps());
  const titles = await p.locator("main .card").evaluateAll((els) => els.map((el) => el.querySelector(".cc-hd b, h2, .fold-ln b")?.textContent));
  expect(titles).toEqual([a.figures.tokens, a.figures.failed, a.figures.slow, a.uses.title, a.calls.title, a.daily.title, a.tools.title, fill(a.tools.unused, { n: uses.tools.unused.length }), a.budget.title]);
  await expect(p.locator(".card.cc").nth(1).locator("strong")).toHaveText(`${uses.summary.errors}${a.figures.timesUnit}`);
  const unused = p.getByRole("button", { name: fill(a.tools.unused, { n: uses.tools.unused.length }) });
  await expect(p.getByRole("table", { name: a.tools.title }).locator(".tr:not(.th)")).toHaveCount(uses.tools.items.length);
  await unused.click();
  await expect(p.locator("#unused-tools .tr:not(.th)")).toHaveCount(uses.tools.unused.length);
  await expect(p.getByRole("table", { name: a.budget.title })).toHaveCount(0);
  await p.getByRole("button", { name: a.budget.title }).click();
  await expect(p.getByRole("table", { name: a.budget.title })).toBeVisible();
});

test("没有调用时：一句话写明最近一次是什么时候、点得过去，没有一张全是 0 的图和表", async ({ page: p, app, backend, t }) => {
  backend.on(USES, {
    ...uses, items: [], services: [], models: [], errorReasons: [],
    summary: { ...uses.summary, calls: 0, services: 0, uses: 0, errors: 0, heaviest: null, p50Ms: null, p95Ms: null, tokens: { input: 0, cacheRead: 0, cacheCreation: 0, output: 0, reasoning: 0, total: 0 } },
    buckets: uses.buckets.map((b) => ({ ...b, cacheRead: 0, inputNew: 0, output: 0, calls: 0, failed: 0, p95Ms: null })),
    insight: {
      scope: "ai_apps", tone: "unknown", headline: { code: "aiapps.none", params: {} }, detail: [{ code: "aiapps.last", params: { at: ago(5 * HOUR), service: AI_CALL.service, useKey: "order-assistant" } }],
      actions: [{ code: "view_ai_call", target: { kind: "ai_call", ref: `${AI_CALL.service}/${AI_CALL.traceId}/${AI_CALL.spanId}` } }],
    },
  });
  await app.open(paths.aiApps());
  const line = p.locator(".ai-line");
  await expect(line).toContainText(t.ui.insight.codes["aiapps.none"]);
  await expect(line).toContainText(/02-01 0\d:\d\d/);
  await expect(line.getByRole("link")).toHaveAttribute("href", call);
  await expect(p.locator("main .card.cc, main .tbl, main .empty")).toHaveCount(0);
  await expect(p.locator("main .card")).toHaveCount(1); // 只剩收着的预算
});

test("一次调用：点一步在它下面展开这一步，再点收起；最长的一轮标出来", async ({ page: p, app, t }) => {
  const c = t.ui.aiApps.call;
  await app.open(call);
  await expect(p.locator(".trace-step").filter({ hasText: c.steps.longest })).toHaveCount(1);
  const step = p.locator(".trace-step").first();
  await expect(p.locator(".step-detail")).toHaveCount(0);
  await step.getByRole("button").click();
  await expect(step.locator(".step-detail")).toContainText("example-model");
  await step.getByRole("button").first().click();
  await expect(p.locator(".step-detail")).toHaveCount(0);
});

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language });
    test("手机宽度不横着滚", async ({ page: p, app }) => {
      await addProbe(p);
      await p.setViewportSize({ width: 390, height: 844 });
      for (const path of [paths.aiApps(), call]) {
        await app.open(path);
        await expect(p.locator("main .card").first()).toBeVisible();
        await expectFits(p);
        if (path !== call) for (const list of [".uses-list", ".calls-list", ".tool-list"]) expect(await p.locator(`${list} .tblwrap`).evaluate((el) => el.scrollWidth - el.clientWidth), list).toBe(0);
      }
    });
  });
}
