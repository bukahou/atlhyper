/** 服务表的状态在最前面、1440 宽不用横着滚；总览的事件卡把失联关闭的写成失联关闭，不写「持续多久后恢复」 */
import { LANGUAGES } from "@/i18n/language-preference";
import { paths } from "@/ui/paths";
import { incidentsData, resolvedIncidents } from "../data/incidents";
import { expect, test } from "../support/test";

for (const language of LANGUAGES) {
  test.describe(language, () => {
    test.use({ language });

    test("服务表先写状态，整张表都露在外面", async ({ page, app, t }) => {
      for (const path of [paths.services(), paths.home()]) {
        await app.open(path);
        const table = page.getByRole("table", { name: t.ui.services.tableTitle });
        const row = table.getByRole("link").first();
        await expect(row.locator(":scope > span").first()).toHaveText(t.ui.services.status.slow);
        expect(await table.evaluate((el) => el.scrollWidth - el.clientWidth), path).toBe(0);
      }
    });

    test("失联关闭的不说成恢复了", async ({ page, app, backend, t }) => {
      const KEY = "GET /api/v2/aiops/incidents";
      const lost = resolvedIncidents.filter((x) => x.endUnknown);
      expect(lost.length).toBeGreaterThan(0);
      const reply = incidentsData[KEY];
      backend.on(KEY, { ...(typeof reply === "function" ? await reply({ params: {}, query: new URLSearchParams(), body: undefined } as never) : reply), data: lost } as never);
      await app.open(paths.home());
      const card = page.locator("section").filter({ has: page.getByRole("heading", { name: t.ui.home.incidents.title }) });
      await expect(card.getByRole("link", { name: "node-3" })).toContainText(t.ui.incidents.stateLost);
      await expect(card).not.toContainText(t.ui.incidents.table.endUnknown);
    });
  });
}
