/** 入口的耗时只分很少几档：P95 写成「约」，选中它时说明是估的、怎么分得细一些；别的入口不带 */
import { paths } from "@/lib/paths";
import { HOST, sloData } from "./data/slo";
import { expect, test } from "./support/test";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";

const view = sloData["GET /api/v2/slo/domains/v2"];
const OTHER = "api.example.com";
const guess = <M extends { p95Estimated: boolean } | null | undefined>(m: M): M => (m ? { ...m, p95Estimated: true } : m);
const estimated = { ...view, domains: view.domains.map((d) => (d.domain === HOST ? { ...d, summary: guess(d.summary), targetSummary: guess(d.targetSummary) } : d)) };

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language });
    test("估的那个入口写约、有说明与链接，别的入口照旧；400 宽放得下", async ({ page, app, t, backend }) => {
      await addProbe(page);
      backend.on("GET /api/v2/slo/domains/v2", estimated);
      const about = t.ui.slo.estimated.value.replace("{ms}", "").trim();
      await app.open(paths.slo(HOST));
      const row = (host: string) => page.getByRole("table", { name: t.ui.slo.table.title }).getByRole("button").filter({ hasText: host });
      await expect(row(HOST)).toContainText(about);
      await expect(row(OTHER)).not.toContainText(about);
      await expect(page.getByText(t.ui.slo.estimated.note)).toBeVisible();
      await expect(page.getByRole("link", { name: t.ui.slo.estimated.how })).toHaveAttribute("href", /README.*#/);
      await page.setViewportSize({ width: 400, height: 860 });
      await expectFits(page);
      await app.open(paths.slo(OTHER));
      await expect(page.getByText(t.ui.slo.estimated.note)).toHaveCount(0);
    });
  });
}
