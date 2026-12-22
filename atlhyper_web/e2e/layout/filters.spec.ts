/** 筛选：每组写明管什么；窄屏收成一行，点开再选，已选的看得见 */
import { paths } from "@/ui/paths";
import { servicesData } from "../data/services";
import { expect, test } from "../support/test";

const WITH_FILTERS = [paths.services(), paths.errors(), paths.traces(), paths.incidents(), paths.changes(), paths.aiApps(), paths.resources("pod"), paths.settings("audit"), paths.notify("sent")];

test("每一组前面都写着它管什么，一组里只有一项选中", async ({ page: p, app }) => {
  for (const path of WITH_FILTERS) {
    await app.open(path);
    const groups = p.locator(".fbar .fgroup");
    expect(await groups.count(), path).toBeGreaterThan(0);
    for (const g of await groups.all()) {
      await expect(g.locator("> span"), path).not.toBeEmpty();
      const chips = g.getByRole("button");
      if ((await chips.count()) > 0) await expect(g.locator('[aria-pressed="true"]'), path).toHaveCount(1);
    }
  }
});

test("同一件事在哪一页都是同一种控件", async ({ page: p, app, backend, t }) => {
  const services = servicesData["GET /api/v2/observe/services"];
  backend.on("GET /api/v2/observe/services", { ...services, facets: { ...services.facets, environments: [{ name: "prod", count: 5 }, { name: "staging", count: 1 }] } });
  const kinds: Record<string, Set<string>> = {};
  for (const path of WITH_FILTERS) {
    await app.open(path);
    for (const g of await p.locator(".fbar .fgroup").all()) {
      const label = (await g.locator("> span").innerText()).trim();
      (kinds[label] ??= new Set()).add((await g.locator("select").count()) > 0 ? "select" : "chips");
    }
  }
  expect(Object.keys(kinds)).toEqual(expect.arrayContaining([t.ui.services.cols.namespace, t.ui.services.env.switchLabel, t.ui.errors.service]));
  for (const [label, used] of Object.entries(kinds)) expect([...used], label).toHaveLength(1);
});

test.describe("400 宽", () => {
  test.use({ viewport: { width: 400, height: 800 } });

  test("平时只有一行；点开选了之后，选中的写在按钮旁边，点一下去掉", async ({ page: p, app, t }) => {
    const s = t.ui.errors;
    await app.open(paths.errors());
    const bar = p.locator(".fbar");
    expect((await bar.boundingBox())!.height).toBeLessThan(40);
    await bar.getByRole("button", { name: t.ui.states.filter }).click();
    await bar.getByRole("group", { name: t.ui.states.statusLabel }).getByRole("button", { name: s.states.new }).click();
    await bar.getByRole("button", { name: t.ui.states.filter, exact: true }).click();
    const chosen = bar.getByRole("button", { name: `${t.ui.states.statusLabel}：${s.states.new}` });
    await expect(chosen).toBeVisible();
    await chosen.click();
    await expect(chosen).toHaveCount(0);
  });

  test("第一屏先看到结论：那句结论排在筛选前面，分区导航只占一行", async ({ page: p, app }) => {
    for (const path of [paths.services(), paths.errors(), paths.traces(), paths.aiApps(), paths.incidents()]) {
      await app.open(path);
      const line = (await p.locator(".ai-line").first().boundingBox())!;
      const bar = (await p.locator(".fbar").boundingBox())!;
      expect(line.y + line.height, path).toBeLessThanOrEqual(bar.y);
      expect(line.y + line.height, path).toBeLessThan(800);
    }
    for (const path of [paths.resources("deployment"), paths.settings("audit")]) {
      await app.open(path);
      expect((await p.locator(".kinds").boundingBox())!.height, path).toBeLessThan(60);
    }
  });
});
