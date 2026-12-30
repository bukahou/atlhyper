/** 设置的版面 */
import type { Page } from "@playwright/test";
import { LANGUAGES, LANGUAGE_NAMES } from "@/i18n/language-preference";
import { paths } from "@/ui/paths";
import { settingsData } from "../data/settings";
import { expect, test } from "../support/test";

test("入口路径的域名一个一格、排成列，不连成一段", async ({ page: p, app, backend }) => {
  const KEY = "GET /api/v2/admin/clusters/{clusterId}/entry-path";
  const base = settingsData[KEY]({ params: { clusterId: "demo" }, query: new URLSearchParams(), body: undefined }).data;
  const hosts = Array.from({ length: 17 }, (_, i) => `site-${i}.example.com`);
  backend.on(KEY, { message: "ok", data: { ...base, derived: { ...base.derived, gateways: base.derived.gateways.slice(0, 1).map((g) => ({ ...g, hosts })) } } });
  await app.open(paths.settings("clusters"));
  const items = p.locator(".hosts li").filter({ hasText: "site-" });
  await expect(items).toHaveCount(17);
  const lefts = new Set(await items.evaluateAll((els) => els.map((el) => el.getBoundingClientRect().left)));
  expect(lefts.size).toBeGreaterThan(1);
});

/** 手机上一行分几行写的几页 */
const STACKED = [paths.notify(), paths.notify("recv"), paths.notify("rule"), paths.notify("cond"), paths.notify("silence")];

/** 表格里每一行最右边的那一格都在卡片里：不用横着滚就看得到、点得到 */
const cutOffRight = (page: Page) =>
  page.locator("main .tblwrap").evaluateAll((wraps) =>
    wraps.filter((w) => w.scrollWidth > w.clientWidth + 1).map((w) => `${w.querySelector("[role=table]")?.getAttribute("aria-label")}：差 ${w.scrollWidth - w.clientWidth}px`),
  );

for (const language of LANGUAGES) {
  test.describe(`${LANGUAGE_NAMES[language]}，1440 宽`, () => {
    test.use({ language });

    test("接收人、路由规则、告警条件、代码来源、成员：操作按钮不用横着滚就看得到", async ({ page, app }) => {
      for (const path of [paths.notify("recv"), paths.notify("rule"), paths.notify("cond"), paths.codeSettings(), paths.settings("members"), paths.settings("audit")]) {
        await app.open(path);
        expect(await cutOffRight(page), path).toEqual([]);
      }
    });

    test("总览、服务详情、AI 应用、Pod 清单：最右边一列没有被切掉", async ({ page, app }) => {
      for (const path of [paths.home(), paths.service("shop", "checkout"), paths.aiApps(), paths.resources("pod")]) {
        await app.open(path);
        expect(await cutOffRight(page), path).toEqual([]);
      }
    });

    test("卡片标题不被旁边的说明挤成几行", async ({ page, app }) => {
      await app.open(paths.settings("ai"));
      const tall = await page.locator("main .card-hd h2").evaluateAll((hs) => hs.filter((h) => h.getBoundingClientRect().height > 24).map((h) => h.textContent));
      expect(tall).toEqual([]);
    });
  });
}

for (const language of LANGUAGES) {
  test.describe(`${LANGUAGE_NAMES[language]}，手机`, () => {
    test.use({ language, viewport: { width: 390, height: 844 } });

    test("设置各页的表不横着滚：一行分几行写，每个值前面写着是什么，按钮都在屏幕里", async ({ page, app, t }) => {
      for (const path of STACKED) {
        await app.open(path);
        expect(await cutOffRight(page), path).toEqual([]);
        const outside = await page.locator("main .tbl .tr:not(.th) :is(button, a, select)").evaluateAll((els) => els.filter((el) => el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().right > window.innerWidth).map((el) => el.textContent));
        expect(outside, path).toEqual([]);
      }
      await app.open(paths.notify("recv"));
      await expect(page.getByRole("table", { name: t.ui.notify.receivers }).locator(".tr:not(.th)").first().getByText(t.ui.notify.lastDelivery, { exact: true })).toBeVisible();
    });
  });
}
