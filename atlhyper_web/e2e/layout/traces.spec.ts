/** 链路瀑布图与日志列表：名字看得全，连着重复的查询合成一行 */
import { paths } from "@/ui/paths";
import { chattyTrace, TRACE_ID } from "../data/telemetry";
import { expect, test } from "../support/test";

const truncated = (els: Element[]) => els.filter((el) => el.scrollWidth > el.clientWidth || el.scrollHeight > el.clientHeight + 1).map((el) => el.textContent);

for (const width of [1440, 400]) {
  test.describe(`${width} 宽`, () => {
    test.use({ viewport: { width, height: 800 } });

    test("段的名字写得全；连着重复的查询合成一行，点开列全、能收起", async ({ page: p, app, backend }) => {
      backend.on("GET /api/v2/observe/traces/{id}", { message: "ok", data: chattyTrace });
      await app.open(paths.trace(TRACE_ID));
      const names = p.locator(".wfl b");
      await expect(names).toHaveCount(5);
      expect(await names.evaluateAll(truncated)).toEqual([]);
      const run = p.locator(".wfl button", { hasText: "× 24" });
      // 一行里画出每一次
      await expect(run.locator("i u")).toHaveCount(24);
      await run.click();
      await expect(names).toHaveCount(28);
      await p.locator(".wfl-fold").click();
      await expect(names).toHaveCount(5);
    });
  });
}

test("日志列表：服务名有地方就写全", async ({ page: p, app }) => {
  await app.open(paths.logs());
  const services = p.locator(".logrow > .mono");
  expect(await services.allInnerTexts()).toContain("recommendation-engine-worker");
  expect(await services.evaluateAll(truncated)).toEqual([]);
});
