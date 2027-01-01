/** 依赖图的版面：字不缩小、写得看懂、块不互相盖住；二十多个服务的应用照样看得清 */
import { paths } from "@/lib/paths";
import { manyApps } from "../data/identity";
import { graph } from "../data/services";
import { all } from "../support/many";
import { expect, test } from "../support/test";
import { expectOnFirstScreen } from "./support";

const MAP = "GET /api/v2/observe/services/map";

test("五列的、二十四个服务的：字不小于 12 像素，名字写得全，块不互相盖住，选中的那一块在第一屏里", async ({ page: p, app, backend, t }) => {
  all(backend, manyApps);
  await app.open(paths.serviceMap());
  await p.getByRole("group", { name: t.ui.identity.pick }).getByRole("button", { name: t.ui.identity.all }).click();
  const tiles = p.locator(".mtile");
  await expect(tiles.first()).toBeVisible();
  const text = tiles.locator("b, small");
  expect(Math.min(...(await text.evaluateAll((els) => els.map((el) => parseFloat(getComputedStyle(el).fontSize)))))).toBeGreaterThanOrEqual(12);
  // 服务的名字与它的数写得全（域名、库名长，可以折行、截短，停上去看全）
  const cut = await p.locator(".mtile:has(.tile:not(.other)) :is(b, small)").evaluateAll((els) => els.filter((el) => el.scrollWidth > el.clientWidth + 1).map((el) => el.textContent));
  expect(cut).toEqual([]);
  for (const box of await p.locator(".mbox-in").all()) {
    const rects = await box.locator(".mtile").evaluateAll((els) => els.map((el) => { const r = el.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom }; }));
    const hits = rects.flatMap((a, i) => rects.slice(i + 1).filter((b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom));
    expect(hits).toEqual([]);
  }
  // 五列的在 1440 宽里放得下，不用左右滚
  const five = p.locator(".mbox", { hasText: "auth" }).locator(".mbox-scroll");
  expect(await five.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  await expectOnFirstScreen(p, p.locator(".mside h2"));
});

test("随机的库名写成看得懂的", async ({ page: p, app, backend }) => {
  const random = "h2:0a1b2c3d-0000-4000-8000-000000000001";
  backend.on(MAP, { ...graph, nodes: graph.nodes.map((n) => (n.kind === "database" ? { ...n, name: random, randomDatabase: { system: "h2", short: "0a1b2c3d" } } : n)) });
  await app.open(paths.serviceMap());
  await expect(p.locator(".mtile", { hasText: "h2（随机库名 0a1b2c3d）" })).toBeVisible();
});

test("线的颜色：失败偏多的是黄的，两边对不上或目标出问题的才是红的；请求多的更粗", async ({ page: p, app, backend }) => {
  const calm = graph.nodes.map((n) => ({ ...n, incidentId: "", status: { tone: "ok" as const, code: "ok" } }));
  const line = (target: string, tone: "ok" | "warn" | "crit", rps: number) => ({ ...graph.edges[0], source: "web", target, onIncidentPath: false, idle: false, tone, rps });
  const edges = [line("checkout", "warn", 40), line("catalog", "crit", 10), line("orders-db", "ok", 1)];
  backend.on(MAP, { ...graph, hosts: [], nodes: calm, edges, boxes: [{ ...graph.boxes[0], tone: "ok", links: edges.map((e, i) => ({ source: e.source, target: e.target, edge: i, rps: e.rps })) }] });
  await app.open(paths.serviceMap());
  // 替人选好的那一块的线是蓝的：先点一个没有线的
  await p.getByRole("button", { name: /^recommendation/ }).click();
  const lines = p.locator(".mlink > path:first-child");
  await expect(lines).toHaveCount(3); // 图要等量出容器大小才画，读颜色之前先等线出来
  const drawn = await lines.evaluateAll((els) => els.map((el) => ({ color: getComputedStyle(el).stroke, width: Number(el.getAttribute("stroke-width")) })));
  const token = (name: string) => p.evaluate((n) => { const el = document.createElement("i"); el.style.color = `var(${n})`; document.body.append(el); const c = getComputedStyle(el).color; el.remove(); return c; }, name);
  expect(drawn.map((d) => d.color)).toEqual([await token("--warn"), await token("--crit"), await token("--fg4")]);
  expect(drawn[0].width).toBeGreaterThan(drawn[1].width);
  expect(drawn[1].width).toBeGreaterThan(drawn[2].width);
});
