/** 基础设施的版面：切页签时页签不动，都正常的收成一行，长名单不撑高数字卡 */
import { paths } from "@/ui/paths";
import { infraData } from "../data/infra";
import { expect, test } from "../support/test";
import { contentHeights, tops } from "./support";

test("切换页签：整排页签的位置不变，标题在页签下面跟着变", async ({ page: p, app, t }) => {
  await app.open(paths.infra());
  const at = await p.locator(".tabs").boundingBox();
  const pages = [paths.capacity(), paths.resources("pod"), paths.resources("deployment"), paths.resources("event"), paths.infra()];
  const titles = [t.ui.capacity.title, t.ui.resources.kinds.pod, t.ui.resources.kinds.deployment, t.ui.resources.kinds.event, t.ui.infra.nodesTitle];
  for (const [i, path] of pages.entries()) {
    await p.locator(`.tabs a[href="${path}"]`).or(p.locator(`.kinds a[href="${path}"]`)).first().click();
    await p.waitForURL(`**${path}`);
    await app.settled();
    expect(await p.locator(".tabs").boundingBox()).toEqual(at);
    await expect(p.getByRole("heading", { level: 1 })).toHaveText(titles[i]);
  }
});

test("硬件都正常：只占一行", async ({ page: p, app, backend }) => {
  const h = infraData["GET /api/v2/observe/metrics/hardware"];
  backend.on("GET /api/v2/observe/metrics/hardware", { ...h, data: { ...h.data, issues: [] } });
  await app.open(paths.infra());
  const card = p.locator(".card", { hasText: "21" }).filter({ has: p.locator(".card-ln") });
  expect((await card.boundingBox())!.height).toBeLessThan(50);
});

test("命名空间很多：先列 12 个，另外的点开", async ({ page: p, app, backend, t }) => {
  const summary = infraData["GET /api/v2/observe/metrics/summary"];
  const namespaces = Array.from({ length: 25 }, (_, i) => ({ name: `team-${i}`, pods: 3, cpuPct: 4, memoryPct: 5 }));
  backend.on("GET /api/v2/observe/metrics/summary", { ...summary, data: { ...summary.data, namespaces } });
  await app.open(paths.infra());
  const card = p.locator(".card", { has: p.getByRole("heading", { name: t.ui.infra.namespaces.title }) });
  await expect(card.getByText(/^team-/)).toHaveCount(12);
  await card.getByRole("button", { name: /13/ }).click();
  await expect(card.getByText(/^team-/)).toHaveCount(25);
});

test.describe("容量", () => {
  const list = infraData["GET /api/v2/capacity/forecasts"];

  test("申请不够的：数字卡只点名两个，四张卡一样高、不被名单撑高", async ({ page: p, app, backend }) => {
    const items = ["orders-database-primary", "recommendation-engine-worker"].map((name) => ({ kind: "Deployment" as const, namespace: "shop", name, label: `shop/${name}` }));
    backend.on("GET /api/v2/capacity/forecasts", { ...list, summary: { ...list.summary, underRequested: { count: 17, items } } });
    await app.open(paths.capacity());
    const cards = p.locator(".card.stat");
    await expect(cards.last()).toContainText("17");
    await expect(cards.last()).toContainText("shop/orders-database-primary");
    for (const c of await cards.all()) expect((await c.boundingBox())!.height).toBeLessThan(140);
  });

  test("多久会用完：说明只写一行，左边的图与右边的表差不多高", async ({ page: p, app, backend }) => {
    const jumps = [{ day: "2027-01-20", deltaPct: 9.3, live: false }, { day: "2027-01-22", deltaPct: -8.1, live: false }];
    const items = Array.from({ length: 9 }, (_, i) => ({ ...list.items[i % list.items.length], ...(i > 0 ? { key: `volume:data/v${i}` } : {}), jumps }));
    backend.on("GET /api/v2/capacity/forecasts", { ...list, items });
    await app.open(paths.capacity());
    const chart = p.locator(".card.cc").first();
    const table = p.locator(".card", { has: p.locator(".fc-eta") });
    const [a, b] = await contentHeights([chart, table]);
    expect(Math.abs(a - b), `${a} 与 ${b}`).toBeLessThan(120);
    expect((await tops(table.locator(".tr"))).length).toBe(6);
  });
});
