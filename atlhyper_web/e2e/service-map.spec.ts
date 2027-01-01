/** 依赖图：按应用与环境分框、点一块只亮有关的、详情当场看得到、颜色只给该给的 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { devInTrouble, manyApps } from "./data/identity";
import { graph } from "./data/services";
import { all } from "./support/many";
import { expect, test } from "./support/test";

test("每一块的边框与圆点颜色一致，出事的源头两处都是红的", async ({ page, app, backend }) => {
  backend.on("GET /api/v2/observe/services/map", { ...graph, nodes: graph.nodes.map((n, i) => (i === 1 ? { ...n, incidentId: "inc-1", status: { ...n.status, tone: "warn" as const } } : n)) });
  await app.open(paths.serviceMap());
  const tiles = page.locator(".mtile:has(> .dot)");
  await expect(tiles.first()).toBeVisible();
  const tones = await tiles.evaluateAll((all) => all.map((el) => [el, el.querySelector(".dot")!].map((x) => ["warn", "crit"].find((c) => x.classList.contains(c)) ?? "")));
  for (const [border, dot] of tones) expect(border).toBe(dot);
  expect(tones.some(([border]) => border === "crit")).toBe(true);
});

test("正式：每个应用一个框，没写环境的也在；同一个服务在正式与开发里图标一样", async ({ page, app, backend, t }) => {
  all(backend, manyApps);
  await app.open(paths.serviceMap());
  const boxes = page.locator(".mbox");
  await expect(boxes.locator("h2")).toHaveText(["mall", "billing", "desk", "bots", "shop"]);
  await expect(boxes.filter({ hasText: "bots-server" }).first()).toContainText(t.ui.identity.unlabeled);
  const tileOf = (name: string) => page.locator(".mbox", { has: page.getByRole("heading", { name: "shop" }) }).locator(".mtile", { hasText: name }).locator(".tile").first().getAttribute("class");
  const production = await tileOf("media");
  await page.getByRole("group", { name: t.ui.identity.pick }).getByRole("button", { name: t.ui.identity.groups.dev }).click();
  await expect(boxes.locator("h2")).toHaveText(["shop", "petstore"]);
  expect(await tileOf("media")).toBe(production);
});

test("点一块：没有来往的变暗，右边是它的详情与去处；再点一下放开", async ({ page, app, backend, t }) => {
  all(backend, manyApps);
  await app.open(`${paths.serviceMap()}?env=dev`);
  const shop = page.locator(".mbox").first();
  await expect(shop.locator(".mtile.dim")).toHaveCount(0);
  await shop.getByRole("button", { name: /^library/ }).click();
  // 和 library 来往的：gateway、media、数据库
  await expect(shop.locator(".mtile:not(.dim)")).toHaveCount(4);
  const side = page.locator(".mside");
  await expect(side).toContainText(fill(t.ui.services.graph.side.fullName, { name: "shop-library-dev" }));
  await expect(side.getByRole("link", { name: t.ui.services.detail.traces })).toHaveAttribute("href", /service=shop-library-dev/);
  // 点里面的一个就换成看它
  await side.getByRole("button", { name: /^media/ }).click();
  await expect(side.locator("h2")).toHaveText("media");
  await shop.getByRole("button", { name: /^media/ }).click();
  await expect(shop.locator(".mtile.dim")).toHaveCount(0);
});

test("出了问题：有问题的框在最前、那条路是红的，打开就看着出问题的那一块", async ({ page, app, backend, t }) => {
  all(backend, devInTrouble);
  await app.open(paths.serviceMap());
  const pick = page.getByRole("group", { name: t.ui.identity.pick });
  // 看着正式，也知道开发里有没好的
  await expect(pick.getByRole("button", { name: t.ui.identity.groups.dev })).toHaveText(`${t.ui.identity.groups.dev}1`);
  await pick.getByRole("button", { name: t.ui.identity.all }).click();
  const first = page.locator(".mbox").first();
  await expect(first).toContainText("shop");
  await expect(first).toContainText("dev");
  await expect(first.locator(".mlink.crit")).toHaveCount(2);
  await expect(page.locator(".mlink.crit")).toHaveCount(2);
  await expect(page.locator(".mside h2")).toHaveText("history");
  await expect(page.locator(".mside").getByRole("link", { name: t.ui.services.graph.side.incident })).toBeVisible();
});

test.describe("手机宽度", () => {
  test.use({ viewport: { width: 390, height: 800 } });
  test("图不被详情盖住；点了一块，详情在屏幕里当场出来，能关掉", async ({ page, app, backend, t }) => {
    all(backend, manyApps);
    await app.open(`${paths.serviceMap()}?env=dev`);
    const side = page.locator(".mside");
    await expect(page.locator(".mtile").first()).toBeVisible();
    await expect(side).toBeHidden();
    await page.locator(".mbox").first().getByRole("button", { name: /^gateway/ }).click();
    await expect(side).toBeInViewport();
    await side.getByRole("button", { name: t.ui.common.close }).click();
    await expect(side).toBeHidden();
  });
});
