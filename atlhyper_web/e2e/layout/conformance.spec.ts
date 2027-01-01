/** 接入体检的一览：有缺的服务一个一行、直接写缺什么；都报齐的收成一行；点一样只看缺它的 */
import { paths } from "@/lib/paths";
import { fill } from "@/lib/format/template";
import { servicesData } from "../data/services";
import { expectFits } from "../support/fits";
import { addProbe } from "../support/page-checks";
import { expect, test } from "../support/test";

const KEY = "GET /api/v2/observe/conformance";
const view = servicesData[KEY];

test("有缺的在前、写缺什么；都报齐的收成一行，点开列出来", async ({ page: p, app, t }) => {
  const c = t.ui.conformance;
  await app.open(paths.serviceConformance());
  const gaps = p.locator(".card").filter({ has: p.getByRole("heading", { name: fill(c.list.gaps, { n: view.rows.length }) }) });
  const rows = gaps.locator("a.tr");
  await expect(rows).toHaveCount(view.rows.length);
  await expect(rows.first()).toContainText(fill(c.list.missing, { names: view.rows[0].missing.map((k) => c.keys[k]).join(c.sep) }));
  await expect(rows.first()).toContainText(fill(c.list.legacy, { names: view.rows[0].legacy.map((k) => c.keys[k]).join(c.sep) }));
  await expect(rows.first()).toHaveAttribute("href", /#conformance$/);

  const all = p.getByRole("button", { name: fill(c.list.complete, { n: view.complete.length }) });
  await expect(p.locator("#complete a.tr")).toHaveCount(0);
  await all.click();
  await expect(p.locator("#complete a.tr")).toHaveCount(view.complete.length);
});

test("点一样只看缺它的、只有旧名的；再点全部回来", async ({ page: p, app, t }) => {
  const c = t.ui.conformance;
  await app.open(paths.serviceConformance());
  const rows = p.locator(".conf-list a.tr");
  const chip = p.locator(".conf-keys").getByRole("button", { name: c.keys["deployment.environment.name"] });
  await expect(chip).toContainText(fill(c.list.keyLegacy, { n: 1 }));
  await chip.click();
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText("checkout");
  await p.locator(".conf-keys").getByRole("button", { name: c.list.all, exact: true }).click();
  await expect(rows).toHaveCount(view.rows.length);
});

test("全都报齐时没有「没报齐」那一块；没有结果时只写为什么", async ({ page: p, app, backend, t }) => {
  const c = t.ui.conformance;
  backend.on(KEY, { ...view, rows: [], keys: [] });
  await app.open(paths.serviceConformance());
  await expect(p.locator("main .card")).toHaveCount(1);
  await expect(p.locator("#complete .fold-ln")).toBeVisible();

  backend.on(KEY, { ...view, status: "unsupported", rows: [], complete: [], keys: [] });
  await app.open(paths.serviceConformance());
  await expect(p.locator("main .card")).toHaveCount(1);
  await expect(p.getByText(c.status.unsupported)).toBeVisible();
});

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language });
    test("手机宽度不横着滚", async ({ page: p, app }) => {
      await addProbe(p);
      await p.setViewportSize({ width: 390, height: 844 });
      await app.open(paths.serviceConformance());
      await expect(p.locator(".conf-list a.tr").first()).toBeVisible();
      await expectFits(p);
      expect(await p.locator(".conf-list .tblwrap").first().evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0);
    });
  });
}
