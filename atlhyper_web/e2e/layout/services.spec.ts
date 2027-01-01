/** 服务清单的版面：按应用分块，有问题的在前；只有一个服务的合在一块；没有链路数据的收成一行 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { devInTrouble, manyApps } from "../data/identity";
import type { FakeBackend } from "../support/backend";
import { expect, test } from "../support/test";
import { tops } from "./support";

const all = (backend: FakeBackend, handlers: object) => {
  for (const [key, value] of Object.entries(handlers)) backend.on(key as never, value as never);
};
const untracedCount = manyApps["GET /api/v2/observe/services"].untraced.length;

test("出了事的应用与服务在最前；合计写在标题那一行", async ({ page: p, app, backend, t }) => {
  all(backend, devInTrouble);
  await app.open(paths.services());
  await p.getByRole("group", { name: t.ui.identity.pick }).getByRole("button", { name: t.ui.identity.all, exact: true }).click();
  const first = p.locator(".app-block").first();
  await expect(first.locator("h2")).toContainText("shop");
  await expect(first.locator("h2")).toContainText(t.ui.identity.groups.dev);
  await expect(first.locator(".app-total")).toContainText("3.4/秒");
  await expect(first.getByRole("link").first()).not.toContainText(t.ui.services.status.ok);
});

test("只有一个服务的应用合成一块：没有合计，写上各自的环境，不各占一整块", async ({ page: p, app, backend, t }) => {
  all(backend, manyApps);
  await app.open(paths.services());
  const singles = p.locator(".app-block", { hasText: t.ui.services.app.singles });
  await expect(singles.getByRole("link")).toHaveCount(3);
  await expect(singles.locator(".app-total")).toHaveCount(0);
  await expect(singles.getByRole("link", { name: /petstore/ })).toContainText("dev");
  await expect(p.locator(".app-block", { has: p.getByRole("link", { name: /petstore/ }) })).toHaveCount(1);
});

test("一个应用二十多个服务：先列 12 个，其余点开", async ({ page: p, app, backend }) => {
  all(backend, manyApps);
  await app.open(paths.services());
  const mall = p.locator(".app-block", { hasText: "mall" }).first();
  await expect(mall.getByRole("link")).toHaveCount(12);
  await mall.locator(".more-rows").click();
  await expect(mall.getByRole("link")).toHaveCount(24);
});

test("没有链路数据的收成一行、写明几个；搜到时直接列出来；一个都没有时说没有", async ({ page: p, app, backend, t }) => {
  all(backend, manyApps);
  const s = t.ui.services;
  await app.open(paths.services());
  const line = p.getByRole("button", { name: fill(s.untraced.count, { n: untracedCount }) });
  await expect(line).toHaveAttribute("aria-expanded", "false");
  expect((await line.boundingBox())!.height).toBeLessThan(60);
  await expect(p.getByRole("table", { name: s.untraced.title })).toHaveCount(0);
  const search = p.getByRole("textbox", { name: s.search });
  await search.fill("argocd");
  await expect(p.locator(".app-block")).toHaveCount(0);
  await expect(p.getByRole("table", { name: s.untraced.title }).getByRole("link")).toHaveCount(1);
  await search.fill("没有这个");
  await p.getByRole("button", { name: t.ui.states.clearFilters }).click();
  await expect(search).toHaveValue("");
  await expect(p.locator(".app-block").first()).toBeVisible();
});

test("宽屏两列，手机一列、不横着滚，好不好与三个数都看得到", async ({ page: p, app, backend }) => {
  all(backend, manyApps);
  const lefts = async () => new Set(await p.locator(".app-block").evaluateAll((all) => all.map((x) => Math.round(x.getBoundingClientRect().left)))).size;
  await p.setViewportSize({ width: 2560, height: 1300 });
  await app.open(paths.services());
  expect(await lefts()).toBe(2);
  await p.setViewportSize({ width: 390, height: 844 });
  await app.settled();
  expect(await lefts()).toBe(1);
  expect(await p.evaluate(() => [...document.querySelectorAll(".tblwrap,html")].filter((x) => x.scrollWidth > x.clientWidth).length)).toBe(0);
  const row = p.locator(".app-block a.tr").first();
  for (const n of [1, 2, 3, 4, 5]) await expect(row.locator(`:scope > :nth-child(${n})`)).toBeVisible();
  const [block, untraced] = [await tops(p.locator(".app-block").last()), await tops(p.locator(".fold-ln"))];
  expect(untraced[0]).toBeGreaterThan(block[0]);
});
