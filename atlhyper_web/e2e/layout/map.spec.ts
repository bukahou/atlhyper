/** 依赖图的版面：字不缩小、名字看得懂，选中的那一块名字写全 */
import { paths } from "@/ui/paths";
import { servicesData } from "../data/services";
import { expect, test } from "../support/test";
import { expectOnFirstScreen } from "./support";

test.use({ viewport: { width: 1568, height: 900 } });

const MAP = "GET /api/v2/observe/services/map";

test("五列、七行：字不小于 12 像素，图用满宽度，选中的那一块在第一屏里看得到", async ({ page: p, app, backend }) => {
  const base = servicesData[MAP];
  const node = (id: string, tier: "entry" | "edge" | "app" | "data", depth: number, over: object = {}) => ({ ...base.nodes.find((n) => n.kind === "service")!, id, name: id, tier, depth, incidentId: "", ...over });
  const random = "h2:0a1b2c3d-0000-4000-8000-000000000001";
  const backends = Array.from({ length: 7 }, (_, i) => `recommendation-engine-worker-${i}`);
  const nodes = [
    node("shop.example.com", "entry", 0, { kind: "entry" }), node("api-staging.example.com", "entry", 0, { kind: "entry" }), node("web", "edge", 0), ...backends.map((id) => node(id, "app", 1)), node("catalog", "app", 2),
    node(random, "data", 0, { kind: "database", randomDatabase: { system: "h2", short: "0a1b2c3d" } }),
  ];
  const edge = (source: string, target: string) => ({ ...base.edges[0], source, target, onIncidentPath: false, tone: "ok" as const, timeSharePct: 14 });
  backend.on(MAP, { ...base, nodes, edges: [edge("shop.example.com", "web"), ...backends.flatMap((id) => [edge("web", id), edge(id, "catalog")]), edge("catalog", random)], hosts: [] });
  await app.open(paths.serviceMap());

  const svg = p.locator(".mapwrap svg");
  const sizes = await svg.locator("text").evaluateAll((els) => els.map((el) => {
    const m = (el as SVGTextElement).getScreenCTM()!;
    return parseFloat(getComputedStyle(el).fontSize) * m.a;
  }));
  expect(Math.min(...sizes)).toBeGreaterThanOrEqual(12);
  // 方块里的字不伸出方块
  const over = await svg.locator("g[role=button]").evaluateAll((els) => els.flatMap((g) => {
    const right = g.querySelector("rect")!.getBoundingClientRect().right;
    return Array.from(g.querySelectorAll("text")).filter((x) => x.getBoundingClientRect().right > right - 6).map((x) => `${x.textContent} ${(x as SVGTextElement).getComputedTextLength() / x.textContent!.length}`);
  }));
  expect(over).toEqual([]);
  const [box, wrap] = [(await svg.boundingBox())!, (await p.locator(".mapwrap").boundingBox())!];
  expect(box.width / wrap.width).toBeGreaterThan(0.95);

  // 随机的库名写成看得懂的；选中网关：它调用的七个名字都写全、不用滚动就看得到开头
  await expect(svg.locator("text", { hasText: "h2（随机库名 0a1b2c3d）" })).toBeVisible();
  await svg.getByRole("button", { name: "web", exact: true }).click();
  const side = p.locator(".mapside");
  const names = side.locator(".dep b");
  await expect(names).toHaveCount(8);
  expect(await names.evaluateAll((els) => els.filter((el) => el.scrollWidth > el.clientWidth).map((el) => el.textContent))).toEqual([]);
  await expectOnFirstScreen(p, side.locator("b").first());
});

test("线的颜色：失败偏多的是黄的，两边对不上或目标出问题的才是红的", async ({ page: p, app, backend }) => {
  const base = servicesData[MAP];
  const calm = base.nodes.map((n) => ({ ...n, incidentId: "", status: { tone: "ok" as const, code: "ok" } }));
  const line = (target: string, tone: "ok" | "warn" | "crit") => ({ ...base.edges[0], source: "web", target, onIncidentPath: false, idle: false, tone });
  backend.on(MAP, { ...base, hosts: [], nodes: calm, edges: [line("checkout", "warn"), line("catalog", "crit"), line("recommendation-engine-worker", "ok")] });
  await app.open(paths.serviceMap());
  const lines = p.locator(".mapwrap svg .me:not(.f)");
  await expect(lines).toHaveCount(3); // 图要等量出容器大小才画，读颜色之前先等线出来
  const colors = await lines.evaluateAll((els) => els.map((el) => getComputedStyle(el).stroke));
  const token = (name: string) => p.evaluate((n) => { const el = document.createElement("i"); el.style.color = `var(${n})`; document.body.append(el); const c = getComputedStyle(el).color; el.remove(); return c; }, name);
  expect(colors).toEqual([await token("--warn"), await token("--crit"), await token("--fg4")]);
});
