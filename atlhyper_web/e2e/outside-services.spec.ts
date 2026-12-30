/** 跑在外面的机器上的服务：列表、详情写明在哪几台机器上、点得进去；没有 Pod、发布、事件这几块 */
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { addProbe } from "./support/page-checks";
import { expect, test } from "./support/test";
import { appsOf, outsideDetail, outsideService, servicesData } from "./data/services";

const LIST = "GET /api/v2/observe/services";
const ONE = "GET /api/v2/observe/services/{namespace}/{name}";

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 1000 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("服务列表与详情", async ({ page, app, backend, t, consoleErrors }) => {
        const s = t.ui.services;
        const list = servicesData[LIST];
        backend.on(LIST, () => ({ ...list, apps: [{ ...appsOf([outsideService])[0], outside: true }, ...list.apps] }));
        backend.on(ONE, () => outsideDetail);
        await app.open(paths.services());
        const row = page.getByRole("table").first().locator(".tr").filter({ hasText: "ledger" });
        await expect(row).toContainText("ledger");
        await expect(row).toContainText("shop-docker");

        await app.open(paths.service("_outside.shop", "ledger"));
        const head = page.locator(".ph");
        await expect(head.getByRole("link", { name: "shop-docker", exact: true })).toHaveAttribute("href", /infra\/machines\/shop-docker/);
        await expect(head).not.toContainText(s.k8s.none);
        const tabs = page.locator(".tabs");
        await expect(tabs).toContainText(s.detail.tabs.operations);
        for (const gone of [s.detail.tabs.events, s.detail.tabs.config, s.detail.tabs.profiles]) await expect(tabs).not.toContainText(gone);
        await expect(page.getByRole("heading", { name: s.detail.changes, exact: true })).toHaveCount(0);
        expect(await page.evaluate(() => ({ sideways: window.pageProbe.sideways(), cut: window.pageProbe.cut(), overlapping: window.pageProbe.overlapping() }))).toEqual({ sideways: [], cut: [], overlapping: [] });
        expect(consoleErrors).toEqual([]);
      });
    });
  }
}
