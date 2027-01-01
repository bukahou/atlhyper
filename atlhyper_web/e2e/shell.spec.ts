/** 顶栏与搜索 */
import type { Page } from "@playwright/test";
import { NEW_ERROR } from "./data/errors";
import { ACTIVE_INCIDENT } from "./data/incidents";
import { sessionData } from "./data/session";
import { ago, HOUR } from "./data/time";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { paths } from "@/lib/paths";

test("往下滚时，页面的字不从顶栏后面透出来", async ({ page, app }) => {
  await app.open(paths.incident(ACTIVE_INCIDENT));
  const bar = page.getByRole("banner");
  const before = await bar.screenshot({ animations: "disabled" });
  // 让标题的大字正好在顶栏后面
  const heading = (await page.getByRole("heading", { level: 1 }).boundingBox())!;
  await page.evaluate((y) => window.scrollTo(0, y), heading.y - 12);
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
  expect((await bar.screenshot({ animations: "disabled" })).equals(before), "顶栏看上去和没滚时一样").toBe(true);
});

test("「数据有多新」：最近一天丢过数据、有一阵收不下，点开说得出来；没丢过时一个字都不写", async ({ page, app, backend, t }) => {
  const fresh = sessionData["GET /api/v2/observe/freshness"];
  const lost = { signal: "traces" as const, items: 12800, firstAt: ago(3 * HOUR), lastAt: ago(2 * HOUR) };
  const intake = { lost: [lost], refused: [{ ...lost, signal: "metrics" as const, items: 7 }], lostLastAt: lost.lastAt, refusedFrom: lost.firstAt, refusedTo: lost.lastAt, queuePct: 3, queueFilling: false, recent: false };
  const badge = page.getByRole("banner").locator("button.live");
  await app.open(paths.home());
  await badge.click();
  await expect(page.getByText(t.ui.pops.freshTitle)).toBeVisible();
  await expect(page.getByText("12,800")).toHaveCount(0);

  backend.on("GET /api/v2/observe/freshness", { ...fresh, data: { ...fresh.data, intake } });
  await app.open(paths.home());
  await badge.click();
  await expect(page.getByText(/链路 12,800 条.*已经丢了/)).toBeVisible();
  await expect(page.getByText(/收不下指标，退回了发送方/)).toBeVisible();
});

const hit = (kind: Schemas["SearchResult"]["hits"][number]["kind"], name: string, id = ""): Schemas["SearchResult"]["hits"][number] => ({
  kind, entity: { resourceKind: kind === "service" ? "service" : "", namespace: "shop", name, id }, label: name, subtitle: { code: kind, params: { namespace: "shop" } }, tone: "",
});

test.describe("搜索框", () => {
  const search = async (page: Page, name: string, text: string) => {
    await page.getByRole("button", { name }).click();
    await page.getByRole("dialog").getByRole("textbox").fill(text);
    await page.keyboard.press("Enter");
  };

  test.beforeEach(async ({ app, backend }) => {
    backend.on("GET /api/v2/search", { truncated: false, unavailable: [], hits: [hit("service", "checkout-worker"), hit("service", "checkout"), hit("error", "context.DeadlineExceeded", NEW_ERROR)] });
    await app.open(paths.home());
  });

  test("输入服务的名字回车：打开那个服务，不发起提问（结果没回来就按了回车也一样）", async ({ page, backend, t }) => {
    await search(page, t.ui.shell.searchOrAsk, "checkout");
    await expect(page).toHaveURL(paths.service("shop", "checkout"));
    expect(backend.callsTo("POST /api/v2/ai/conversations")).toEqual([]);
  });

  test("一句话里带着名字：仍是提问", async ({ page, t }) => {
    await search(page, t.ui.shell.searchOrAsk, "why is checkout slow");
    await expect(page).toHaveURL(paths.ask());
  });

  test("输入的正好是页面的名字：回车打开那一页，不发起提问", async ({ page, backend, t }) => {
    await search(page, t.ui.shell.searchOrAsk, t.ui.shell.nav.logs);
    await expect(page).toHaveURL(paths.logs());
    await search(page, t.ui.shell.searchOrAsk, t.ui.shell.settings);
    await expect(page).toHaveURL(paths.settings());
    expect(backend.callsTo("POST /api/v2/ai/conversations")).toEqual([]);
  });

  test("输入页面的名字后按一下上键：选中的是提问", async ({ page, t }) => {
    await page.getByRole("button", { name: t.ui.shell.searchOrAsk }).click();
    await page.getByRole("dialog").getByRole("textbox").fill(t.ui.shell.nav.logs);
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(paths.ask());
  });
});
