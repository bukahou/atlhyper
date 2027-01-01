/**
 * 中间件：清单（有事、都好、没报过、关着、一套都没有、要密码、只从链路里看得到的）、一套的详情、从依赖图与服务详情点过来。
 */
import type { Page } from "@playwright/test";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { ADDRESS, cache, CACHE, evicting, ledger, locked, LOCKED, middlewareList, orders, ORDERS, ORDERS_KEY, outside, OUTSIDE, saying, stock, TIDB, tidb, troubledList, withoutAddresses } from "./data/middleware";
import { Broken, Failure } from "./support/routes";
import { expect, test } from "./support/test";

const LIST = "GET /api/v2/observe/middleware";
const HISTORY = "GET /api/v2/observe/middleware/history";
const table = (page: Page, name: string) => page.getByRole("table", { name });
const cards = (page: Page) => page.locator("main .card");
const line = (page: Page) => page.locator("main .ai-line");

test.describe("清单", () => {
  test("有事：结论说哪一套怎样了，它在最前面，点进去是那一套", async ({ page, app, consoleErrors, t }) => {
    const s = t.ui.middleware;
    await app.open(paths.middleware());
    await expect(line(page)).toContainText("Redis shop/cache");
    await expect(line(page)).toContainText(s.status.link_down);
    const rows = table(page, s.recognized).locator("a.tr");
    await expect(rows).toHaveCount(5);
    await expect(rows.first()).toContainText("shop/cache");
    await expect(rows.first().locator(".tag")).toHaveText([s.status.link_down, s.status.memory_full]);
    await expect(rows.first()).toContainText("85%");
    // 占满了、会淘汰的不算事
    await expect(rows.nth(1)).toContainText("100%");
    await expect(rows.nth(1)).toContainText(s.gauges.notes.evicts_full);
    await expect(rows.nth(1).locator(".fl-g")).toHaveClass("fl-g");
    // 没有它自己的数的写为什么，照样有谁在用
    await expect(rows.nth(3)).toContainText(s.status.needs_account);
    await expect(rows.nth(3)).toContainText("checkout");
    await line(page).getByRole("link", { name: t.ui.insight.actions.view_middleware }).click();
    await page.waitForURL(`**${paths.middleware(CACHE)}`);
    expect(consoleErrors).toEqual([]);
  });

  test("都好：一句话加一张表，没有链路里的那一块", async ({ page, app, backend, t }) => {
    backend.on(LIST, middlewareList([evicting, tidb]));
    await app.open(paths.middleware());
    await expect(line(page)).toContainText(fill(t.ui.insight.codes["middleware.fine"], { count: 2 }));
    await expect(cards(page)).toHaveCount(1);
    await expect(page.locator("main .tag")).toHaveCount(0);
  });

  for (const [name, state, code] of [["没有报过", "not_reported", "middleware.not_reported"], ["一套都没有", "none", "middleware.none"], ["关着", "off", "middleware.off"]] as const) {
    test(`${name}：各说各的一句，不留空卡`, async ({ page, app, backend, t }) => {
      backend.on(LIST, middlewareList([], { state, say: ["unknown", saying(code)] }));
      await app.open(paths.middleware());
      await expect(line(page)).toContainText(t.ui.insight.codes[code]);
      await expect(cards(page)).toHaveCount(0);
    });
  }

  test("Station 没有报谁在用：不画那几列，写明不等于没有人用", async ({ page, app, backend, t }) => {
    backend.on(LIST, middlewareList([{ ...locked, usersKnown: false }]));
    await app.open(paths.middleware());
    await expect(table(page, t.ui.middleware.recognized)).toContainText(t.ui.middleware.status.needs_password);
    await expect(table(page, t.ui.middleware.recognized)).not.toContainText(t.ui.middleware.cols.users);
    await expect(cards(page)).toContainText(t.ui.middleware.users.unknown);
  });

  test("没有取到：写没取到，能再试", async ({ page, app, backend, consoleErrors, t }) => {
    backend.on(LIST, () => new Broken());
    await app.open(paths.middleware());
    await expect(cards(page).getByRole("button", { name: t.ui.common.retry })).toBeVisible();
    consoleErrors.length = 0; // 就是要它失败
  });
});

test.describe("应用写的地址", () => {
  test("看得到链路的人：写在名字上", async ({ page, app, t }) => {
    await app.open(paths.middleware());
    await expect(table(page, t.ui.middleware.traces.title)).toContainText(ADDRESS);
    await page.goto(paths.middleware(OUTSIDE));
    await expect(page.locator("h1")).toContainText(ADDRESS);
    await expect(line(page)).toContainText(t.ui.middleware.traces.whyMore.outside);
  });

  test.describe("没有登录", () => {
    test.use({ viewer: "guest" });
    test("没有地址，写明要什么权限；别的照样看得到", async ({ page, app, backend, t }) => {
      backend.on(LIST, withoutAddresses(troubledList));
      const s = t.ui.middleware;
      await app.open(paths.middleware());
      await expect(table(page, s.traces.title)).toContainText(s.traces.why.outside);
      await expect(page.locator("main")).toContainText(s.traces.addressHidden.split("{need}")[0]);
      await expect(page.locator("main")).not.toContainText(ADDRESS);
      await page.goto(paths.middleware(CACHE));
      await expect(table(page, s.users.title)).toContainText("checkout");
      await expect(table(page, s.users.title)).not.toContainText(s.users.cols.addresses);
    });
  });
});

test.describe("一套的详情", () => {
  test("有事的 Redis：几条写数、仪表、曲线、谁在用、各实例、事件", async ({ page, app, backend, consoleErrors, t }) => {
    const s = t.ui.middleware;
    await app.open(paths.middleware(CACHE));
    await expect(page.locator(".mw-wrong .inc")).toHaveCount(2);
    await expect(page.locator(".mw-wrong .inc").nth(1)).toContainText("1.7 GiB");
    await expect(page.locator(".gauge")).toHaveCount(3);
    await expect(page.locator(".gauge.warn")).toContainText(s.gauges.notes.refuses);
    await expect(page.locator(".mw-plots .plot")).toHaveCount(4);
    await expect(page.locator(".mw-plots .plot").first().locator(".lg span")).toHaveCount(3);
    await expect(page.locator(".mw-plots .mg-no")).toContainText(s.charts.names.evicted);
    await expect(page.getByRole("link", { name: s.page.incident })).toHaveAttribute("href", paths.incident("inc-2001"));
    const instances = table(page, s.instances.title).locator("a.tr");
    await expect(instances).toHaveCount(6);
    await expect(instances.nth(2)).toContainText(s.instances.linkDown);
    expect(backend.callsTo(HISTORY)[0].query.id).toBe(CACHE);
    await table(page, s.users.title).getByText("checkout").click();
    await page.waitForURL((u) => u.pathname === paths.service("shop", "checkout"));
    expect(consoleErrors).toEqual([]);
  });

  test("TiDB：存储节点与空间、几种角色的内存各一张", async ({ page, app, t }) => {
    const s = t.ui.middleware;
    await app.open(paths.middleware(TIDB));
    await expect(line(page)).toContainText(s.page.fine);
    await expect(cards(page).filter({ hasText: s.storage.stores })).toContainText(fill(s.storage.storesUp, { n: 3 }));
    await expect(page.locator(".mw-plots .plot h2").filter({ hasText: s.charts.names.memory })).toHaveText([`${s.charts.names.memory} · TiDB`, `${s.charts.names.memory} · TiKV`]);
    await expect(table(page, s.instances.title)).toContainText("planner");
    await expect(page.locator(".fold-ln.plain")).toContainText(s.incidents.none);
  });

  test("要密码的：一句为什么，不去问曲线，没有空的仪表", async ({ page, app, backend, t }) => {
    await app.open(paths.middleware(LOCKED));
    await expect(line(page)).toContainText(t.ui.middleware.status.needs_password);
    await expect(page.locator(".gauge, .plot")).toHaveCount(0);
    expect(backend.callsTo(HISTORY)).toHaveLength(0);
  });

  test("要账号的：三步写好了能复制，密码是占位的，页面上没有填密码的地方", async ({ page, app, consoleErrors, t }) => {
    const s = t.ui.middleware.access;
    await app.open(paths.middleware(ORDERS));
    const card = cards(page).filter({ hasText: s.title });
    await expect(card.locator("li")).toHaveCount(3);
    await expect(card.locator("li").nth(0)).toContainText("GRANT pg_monitor");
    await expect(card.locator("li").nth(1)).toContainText(`${ORDERS_KEY}.password=CHANGE_ME`);
    await expect(card.locator("li").nth(1)).toContainText(`${ORDERS_KEY}.tls=true`);
    await expect(card.locator("li").nth(2)).toContainText("rollout restart");
    await expect(card.getByRole("button", { name: t.ui.common.copy })).toHaveCount(3);
    await expect(card.locator("input")).toHaveCount(0);
    expect(consoleErrors).toEqual([]);
  });

  test("放错的说得出哪里错；清单没有换的先说换；只差重启的只有一步", async ({ page, app, backend, t }) => {
    const s = t.ui.middleware.access;
    const wrong = { ...orders, access: { ...orders.access!, keys: [{ key: ORDERS_KEY, problem: "placeholder" as const }] } };
    backend.on(LIST, middlewareList([wrong], { unmatchedKeys: ["mysql.dta.stock-db"], unrecognizedKeys: 2 }));
    await app.open(paths.middleware());
    await expect(cards(page).first()).toContainText("mysql.dta.stock-db");
    await expect(cards(page).first()).toContainText(fill(s.unrecognized, { n: 2 }));
    await page.goto(paths.middleware(ORDERS));
    await expect(cards(page).filter({ hasText: s.title })).toContainText(s.problems.placeholder);
    backend.on(LIST, middlewareList([{ ...orders, access: { mounted: false, keys: [], placeholder: "CHANGE_ME", encrypted: "", steps: [] } }]));
    await page.goto(paths.middleware(ORDERS));
    await expect(cards(page).filter({ hasText: s.title })).toContainText(s.notMounted);
    backend.on(LIST, middlewareList([{ ...orders, access: { ...orders.access!, steps: orders.access!.steps.slice(2) } }]));
    await page.goto(paths.middleware(ORDERS));
    await expect(cards(page).filter({ hasText: s.title }).locator("li")).toHaveCount(1);
  });

  test("给了账号的 PostgreSQL、MySQL：连接、大小、缓冲池、命中率，从的落后多少秒", async ({ page, app, backend, consoleErrors, t }) => {
    const s = t.ui.middleware;
    backend.on(LIST, middlewareList([stock, ledger]));
    await app.open(paths.middleware(ledger.id));
    await expect(page.locator(".gauge")).toHaveCount(3);
    await expect(page.locator(".gauge").nth(1)).toContainText("3.4");
    await expect(page.locator(".gauge").nth(1)).not.toContainText(s.gauges.noLimit);
    await expect(table(page, s.instances.title)).toContainText(fill(s.instances.commits, { n: "96" }));
    await expect(table(page, s.instances.title)).toContainText(s.instances.primary);
    await expect(page.locator(".mw-plots .plot")).toHaveCount(4);
    await page.goto(paths.middleware(stock.id));
    await expect(page.locator(".mw-wrong .inc")).toContainText("412");
    await expect(page.locator(".gauge").nth(1)).toContainText(s.gauges.notes.cache);
    await expect(table(page, s.instances.title).locator("a.tr").nth(1)).toContainText(fill(s.instances.lagSeconds, { n: 412 }));
    await expect(page.locator(".mw-plots .plot")).toHaveCount(3);
    expect(consoleErrors).toEqual([]);
  });

  test("曲线没有取到：只有那一块写没取到；事件没有查成写明", async ({ page, app, backend, consoleErrors, t }) => {
    backend.on(HISTORY, () => new Failure(502, { error: "x", code: "upstream_unavailable" }));
    backend.on(LIST, middlewareList([{ ...cache, incidents: null }, outside]));
    await app.open(paths.middleware(CACHE));
    await expect(cards(page).filter({ hasText: t.ui.middleware.charts.title }).getByRole("button", { name: t.ui.common.retry })).toBeVisible();
    await expect(page.locator(".gauge")).toHaveCount(3);
    await expect(page.locator(".fold-ln.plain")).toContainText(t.ui.middleware.incidents.unread);
    consoleErrors.length = 0; // 就是要它失败
  });

  test("清单里没有这一套了", async ({ page, app, backend, t }) => {
    backend.on(LIST, middlewareList([tidb]));
    await app.open(paths.middleware(CACHE));
    await expect(cards(page)).toContainText("shop/cache");
    await cards(page).getByRole("link", { name: t.ui.middleware.page.back }).click();
    await page.waitForURL(`**${paths.middleware()}`);
  });
});

test("依赖图的数据库、服务详情里它调用的数据库点得过来", async ({ page, app, t }) => {
  await app.open(paths.service("shop", "checkout"));
  await expect(page.locator(`main a[href="${paths.middleware(ORDERS)}"]`)).toContainText("orders-db");
  await page.goto(paths.serviceMap());
  await page.locator("main").getByRole("button", { name: /orders-db/ }).first().click();
  await page.locator(".mside").getByRole("link", { name: fill(t.ui.middleware.open, { kind: "PostgreSQL", name: "data/orders-db" }) }).click();
  await page.waitForURL(`**${paths.middleware(ORDERS)}`);
});
