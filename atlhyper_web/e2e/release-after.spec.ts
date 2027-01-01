/** 每次发布之后有没有变差：服务清单、总览、变更三处写的是同一份 */
import { releaseAfterText } from "@/ui/release/after-text";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { after, changesData, checkoutRelease, daysOf, releaseRow, releaseRows, single } from "./data/changes";
import { calmBrief } from "./data/insights";
import { appsOf, cartRelease, checkoutReleases, healthOf, services, servicesData } from "./data/services";
import { ago, MINUTE } from "./data/time";
import { OtherVersion } from "./support/routes";
import { expect, test } from "./support/test";

test("服务清单：变差了、还没好的写出什么时候发布、从多少到多少；别的行不写；手机上不用横着滚就看得全", async ({ page: p, app, t }) => {
  await app.open(paths.services());
  const s = t.ui.services;
  const row = p.locator("a.tr", { hasText: "cart" });
  // 时刻按页面的时区（playwright.config.ts 的 timezoneId），跑测试的机器在哪个时区都一样
  await expect(row.locator(".tr-note")).toHaveText("02-01 10:50 发布后变慢了：P95 52 毫秒 → 193 毫秒");
  await expect(row).toContainText(s.status.release_worse);
  await expect(p.locator(".tr-note")).toHaveCount(1);
  await p.setViewportSize({ width: 390, height: 900 });
  await app.settled();
  const box = (await row.locator(".tr-note").boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
});

test("换版那一会儿主控还是旧的：清单上没有这一项，照旧显示", async ({ page: p, app, backend }) => {
  backend.on("GET /api/v2/observe/services", () => new OtherVersion({ ...servicesData["GET /api/v2/observe/services"], apps: appsOf(services).map((a) => ({ ...a, services: services.map(({ release: _release, ...rest }) => rest) })) }));
  await app.open(paths.services());
  await expect(p.locator(".tr-note")).toHaveCount(0);
  await expect(p.getByRole("table", { name: "shop", exact: true })).toBeVisible();
});

test("总览与变更页：每条发布写几个服务、之后有没有变差；还没好的是黄的、在变更页排在那一天最前，好了的不是；手机宽不横着滚", async ({ page: p, app, backend, t }) => {
  const list = changesData["GET /api/v2/changes"];
  const recovered = releaseRow(180, ["ledger", "audit"], "0000001", "0000002", after(1, "recovered", { kind: "slower", names: ["ledger"] }));
  const old = releaseRow(300, ["mail", "sms"], "0000003", "0000004"); // 以前的发布没有这一份
  const already = releaseRow(240, ["search", "index"], "0000005", "0000006", after(1, "already_worse", { kind: "slower", names: ["search"] })); // 发布前就慢着：不是黄的
  const failed = releaseRow(210, ["cart", "catalog"], "0000007", "0000008", { tone: "ok", services: 4, parts: [{ state: "blip", kind: "errors", count: 1, names: ["cart"], more: 0, minutes: 0, failed: 12 }, { state: "blip", kind: "slower", count: 2, names: [], more: 0, minutes: 0, failed: 0 }, { state: "fine", kind: "", count: 1, names: [], more: 0, minutes: 0, failed: 0 }] }); // 换版时出过错：不是黄的
  const rows = [...releaseRows, single(checkoutRelease), recovered, already, failed, old];
  backend.on("GET /api/v2/overview/brief", calmBrief);
  backend.on("GET /api/v2/changes", { ...list, rows, days: daysOf(rows) });
  const said = (i: number) => releaseAfterText(rows[i].after, t.ui.releaseAfter, t.ui.join);
  expect([0, 1, 2, 3, 4, 5, 6].map(said)).toEqual(["3 个服务 · 刚发布 6 分钟，还在看", "12 个服务 · cart、search 变慢了", "之后没有变差", "变慢过，已经好了", "发布前就在变慢，之后没有更慢", "4 个服务 · cart 换版时出过错（失败 12 个请求），2 个换版时慢了一下，之后没有变差", ""]);
  for (const [path, order] of [[paths.home(), [0, 1, 2, 3, 4, 5]], [paths.changes(), [1, 0, 2, 3, 4, 5]]] as const) {
    await app.open(path);
    const lines = p.locator(".chg");
    for (const [at, i] of order.entries()) await expect(lines.nth(at).locator(".chg-after"), `${path} 第 ${at + 1} 条`).toHaveText(said(i));
    await expect(lines.nth(6).locator(".chg-after")).toHaveCount(0);
    await expect(p.locator(".chg-after.warn")).toHaveCount(1);
    await expect(p.locator(".chg.worse"), "整行标出来的也只有它").toHaveCount(1);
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

test("总览：最上面点名发布后变差的，下面列在值得看一眼；几个正常、几个还说不准与服务页是同一个数", async ({ page: p, app, backend, t }) => {
  const codes = t.ui.insight.codes;
  const list = servicesData["GET /api/v2/observe/services"];
  const unsure = { ...services[4], name: "renamed", status: { tone: "unknown" as const, code: "unknown" } };
  const items = [...services.slice(2), unsure]; // cart 变差了、两个正常、一个还说不准
  const health = healthOf(items);
  expect(health).toEqual({ ok: 2, bad: 1, unknown: 1 });
  backend.on("GET /api/v2/observe/services", { ...list, apps: appsOf(items), facets: { ...list.facets, health } });
  const slower = { code: "watch.release_slower" as const, params: { at: cartRelease.at, minutes: 30, metric: "P95", beforeMs: 52, afterMs: 193 } };
  backend.on("GET /api/v2/overview/brief", {
    ...calmBrief,
    body: [{ code: "brief.release_slower", params: { name: "cart" } }, { code: "brief.unsure", params: { count: 1 } }, { code: "brief.scope_but", params: { services: 4, hosts: 3, nodes: 3 } }],
    calm: { ...calmBrief.calm, watch: { ...calmBrief.calm.watch, items: [{ type: "service", namespace: "shop", name: "cart", host: "", notes: [slower] }] } },
  });
  await app.open(paths.home());
  await expect(p.locator(".g-calm-p")).toHaveText("cart 发布后变慢了，见下面。1 个服务还说不准，平时的样子还在学。其余的都和平时一样，一共看着 4 个服务、3 个对外网址、3 台节点。");
  await expect(p.locator(".g-watch")).toContainText("发布后变慢了：P95 从 52 毫秒变成 193 毫秒，还没到报警的程度");
  expect(codes["services.unsure"]).toContain("还说不准");
});

test("发布卡片：查过发布前最后几分钟的多一行，看得出是不是发布前就那样", async ({ page: p, app, t }) => {
  const r = t.ui.services.detail.releases;
  await app.open(paths.service("shop", "checkout"));
  await p.locator(".svc-rel .chip").first().click();
  const row = p.locator(".tr", { hasText: fill(r.lately, { m: 5 }) });
  await expect(row).toContainText("276 毫秒");
});

test("发布卡片：只在换版那几分钟出过错的写失败了几个，多一行换完之后的数，不是红的；手机上看得全", async ({ page: p, app, backend, t }) => {
  const r = t.ui.services.detail.releases;
  const one = checkoutReleases.releases[0];
  const metrics = [{ metric: "errorPct" as const, after: 2, high: 0.9, worse: false, already: false, blip: true, byChance: false, slight: false, daily: false, mix: false }, { metric: "p99Ms" as const, after: 410, high: 520, worse: false, already: false, blip: false, byChance: false, slight: false, daily: false, mix: false }];
  const compare = { ...one.compare!, settled: { ...one.compare!.after!, from: ago(48 * MINUTE), requests: 520, errorPct: 0 }, switching: { minutes: 4, requests: 80, failed: 12 }, verdict: { status: "blip" as const, metrics } };
  backend.on("GET /api/v2/observe/services/{namespace}/{name}/releases", { ...checkoutReleases, releases: [{ ...one, compare }] });
  await app.open(paths.service("shop", "checkout"));
  await p.locator(".svc-rel .chip").first().click();
  await expect(p.locator(".tr", { hasText: fill(r.settled, { m: 26 }) })).toContainText("520");
  const said = p.getByText("换版那 4 分钟出过错：80 个请求失败了 12 个。换完之后没有变差。");
  await expect(said).toBeVisible();
  await expect(said).not.toHaveClass(/hot/);
  await p.setViewportSize({ width: 390, height: 900 });
  await app.settled();
  const box = (await said.boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
});
