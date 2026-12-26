/** 每次发布之后有没有变差：服务清单、总览、变更三处写的是同一份 */
import { releaseAfterText, releaseWorseText } from "@/ui/release/after-text";
import { paths } from "@/ui/paths";
import { after, changesData, checkoutRelease, releaseRow, releaseRows, single } from "./data/changes";
import { calmBrief } from "./data/insights";
import { cartRelease, services, servicesData } from "./data/services";
import { NOW } from "./data/time";
import { OtherVersion } from "./support/routes";
import { expect, test } from "./support/test";

test("服务清单：变差了、还没好的写出什么时候发布、从多少到多少；别的行不写；手机上不用横着滚就看得全", async ({ page: p, app, t }) => {
  await app.open(paths.services());
  const s = t.ui.services;
  const row = p.locator("a.tr", { hasText: "cart" });
  const text = releaseWorseText(cartRelease, t.ui.releaseAfter, s.units, t.ui.join, new Date(NOW));
  expect(text).toContain("P95 52 毫秒 → 193 毫秒");
  await expect(row.locator(".tr-note")).toHaveText(text);
  await expect(row).toContainText(s.status.release_worse);
  await expect(p.locator(".tr-note")).toHaveCount(1);
  await p.setViewportSize({ width: 390, height: 900 });
  await app.settled();
  const box = (await row.locator(".tr-note").boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
});

test("换版那一会儿主控还是旧的：清单上没有这一项，照旧显示", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/observe/services", () => new OtherVersion({ ...servicesData["GET /api/v2/observe/services"], items: services.map(({ release: _release, ...rest }) => rest) }));
  await app.open(paths.services());
  await expect(p.locator(".tr-note")).toHaveCount(0);
  await expect(p.getByText(t.ui.services.tableTitle)).toBeVisible();
});

test("总览与变更页：每条发布下面写几个服务、之后有没有变差；还没好的是黄的，好了的不是；手机宽不横着滚", async ({ page: p, app, backend, t }) => {
  const list = changesData["GET /api/v2/changes"];
  const recovered = releaseRow(180, ["ledger", "audit"], "0000001", "0000002", after(1, "recovered", { kind: "slower", names: ["ledger"] }));
  const old = releaseRow(300, ["mail", "sms"], "0000003", "0000004"); // 以前的发布没有这一份
  const rows = [...releaseRows, single(checkoutRelease), recovered, old];
  backend.on("GET /api/v2/overview/brief", calmBrief);
  backend.on("GET /api/v2/changes", { ...list, rows });
  const said = (i: number) => releaseAfterText(rows[i].after, t.ui.releaseAfter, t.ui.join);
  expect([0, 1, 2, 3, 4].map(said)).toEqual(["3 个服务 · 刚发布 6 分钟，还在看", "12 个服务 · cart、search 变慢了", "之后没有变差", "变慢过，已经好了", ""]);
  for (const path of [paths.home(), paths.changes()]) {
    await app.open(path);
    const lines = p.locator(".chg");
    for (const i of [0, 1, 2, 3]) await expect(lines.nth(i).locator(".chg-after"), `${path} 第 ${i + 1} 条`).toHaveText(said(i));
    await expect(lines.nth(4).locator(".chg-after")).toHaveCount(0);
    await expect(p.locator(".chg-after.warn")).toHaveCount(1);
    for (const width of [1440, 390]) {
      await p.setViewportSize({ width, height: 900 });
      await app.settled();
      expect(await p.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), `${path} ${width}`).toBeLessThanOrEqual(0);
      const cut = await p.locator(".chg-after").evaluateAll((all) => all.filter((x) => x.scrollWidth > x.clientWidth + 1).length);
      expect(cut, `${path} ${width} 有写不全的`).toBe(0);
    }
    await p.setViewportSize({ width: 1440, height: 900 });
  }
});
