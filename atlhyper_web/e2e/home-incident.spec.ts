/** 总览出事时：谁坏成什么样、为什么、怎么办、怎么传开的，与同时还有的几件 */
import { existsSync } from "node:fs";
import { insightsData } from "./data/insights";
import { activeIncident, gitPlan, resolvedIncidents } from "./data/incidents";
import { paths } from "../src/lib/paths";
import { expect, test } from "./support/test";

const brief = insightsData["GET /api/v2/overview/brief"];
const SHOTS = process.env.HOME_SHOTS ?? "";
const shoot = async (page: import("@playwright/test").Page, name: string) => {
  if (SHOTS && existsSync(SHOTS)) await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
};
const noSideways = (page: import("@playwright/test").Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);

test("标题写坏成什么样，数标红；为什么、怎么办、怎么传开的都在第一块里", async ({ page, app, t }) => {
  await app.open(paths.home());
  const hero = page.locator(".g-now");
  await expect(hero.getByRole("heading", { level: 1 })).toContainText("checkout");
  await expect(hero.locator("h1 em")).not.toBeEmpty();
  await expect(hero.getByText(activeIncident.cause!.statement)).toBeVisible();
  await expect(hero.getByText(t.ui.glance.todo.planWaiting[""])).toBeVisible();
  await expect(hero.getByRole("list", { name: t.ui.glance.spread.title }).getByRole("listitem").first()).toBeVisible();
  await expect(hero.getByRole("link", { name: t.ui.home.now.see })).toHaveAttribute("href", paths.incident("inc-1001"));
  // 提问框紧跟着，在第一屏里；现成的问题问的是这一件
  const ask = (await hero.locator(".hero-ask input").boundingBox())!;
  expect(ask.y + ask.height).toBeLessThan(900);
  await hero.locator(".hero-ask .chip").first().click();
  await expect(page.getByRole("textbox")).toHaveValue(/inc-1001/);
  await shoot(page, "总览-出事时");
});

test("方案归 Argo CD 管：说去 git 里改，不说等你批准", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/plans", { plans: [gitPlan], finishedOmitted: 0, leftover: [] });
  await app.open(paths.home());
  const c = t.ui.glance.todo.planWaiting;
  await expect(page.locator(".g-now").getByRole("link", { name: c.git })).toHaveAttribute("href", `${paths.incident("inc-1001")}#incident-plans`);
  await expect(page.getByText(c[""])).toHaveCount(0);
});

test("同时有几件：说一件，其余各一句，没列出来的写还有几件", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/overview/brief", { ...brief, others: resolvedIncidents.slice(0, 2), othersMore: 3 });
  await app.open(paths.home());
  const hero = page.locator(".g-now");
  await expect(hero.getByText(t.ui.home.now.others.replace("{n}", "5"))).toBeVisible();
  await expect(hero.getByRole("link", { name: "orders-db" })).toHaveAttribute("href", paths.incident("inc-0982"));
  await expect(hero.getByRole("link", { name: t.ui.home.now.othersMore.replace("{n}", "3") })).toHaveAttribute("href", paths.incidents());
  await shoot(page, "总览-同时几件");
});

test("正在好转：不说正在出事", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/overview/brief", { ...brief, pill: "clearing", tone: "warn", body: [{ code: "brief.incident_clearing", params: { remainingSeconds: 120 } }] });
  await app.open(paths.home());
  const hero = page.locator(".g-now");
  await expect(hero.getByText(t.ui.home.now.pill.clearing.split(" · ")[0])).toBeVisible();
  await expect(hero.getByText(t.ui.home.now.pill.liveNoSince)).toHaveCount(0);
});

test("没查清的先说最可能的，不把还差什么铺在第一块里", async ({ page, app, backend, t }) => {
  const cause = { state: "unclear" as const, statement: "登录接口在进程里变慢", gap: "还差容器的 CPU 曲线" };
  backend.on("GET /api/v2/overview/brief", { ...brief, lead: { incident: { ...activeIncident, cause }, advice: "看 CPU", earlierAt: null } });
  await app.open(paths.home());
  const why = page.locator(".g-now .g-qa");
  await expect(why).toContainText(t.ui.glance.why.likely.replace("{s}", cause.statement));
  await expect(why).toContainText(t.ui.glance.why.clear.unclear);
  await expect(why).not.toContainText(cause.gap);
});

test("读不到这一起的详情：标题退回只写谁，写明哪一部分没读到", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/overview/brief", { ...brief, lead: null, unavailable: ["incident_detail"] });
  await app.open(paths.home());
  await expect(page.locator(".g-now h1")).toHaveText(t.ui.insight.codes["brief.incident_plain"].replace("{subject}", "checkout"));
  await expect(page.locator(".g-now").getByText(t.ui.home.parts.incident_detail)).toBeVisible();
});

test.describe("访客", () => {
  test.use({ viewer: "guest" });
  test("结构与数照给，原因与建议的文字不给", async ({ page, app, backend }) => {
    const hidden = { ...activeIncident, cause: { state: "found" as const, statement: "", gap: "" } };
    backend.on("GET /api/v2/overview/brief", { ...brief, lead: { incident: hidden, advice: "", earlierAt: null } });
    await app.open(paths.home());
    const hero = page.locator(".g-now");
    await expect(hero.locator("h1 em")).not.toBeEmpty();
    await expect(hero.locator(".g-qa dt")).toHaveCount(1);
    await expect(hero.locator(".g-qa small")).toHaveCount(1);
    await shoot(page, "总览-访客");
  });
});

test.describe("手机", () => {
  test.use({ viewport: { width: 390, height: 844 } });
  test("不横着滚", async ({ page, app }) => {
    await app.open(paths.home());
    await expect(page.locator(".g-now h1")).toBeVisible();
    await expect(page.locator(".g-path li").first()).toBeVisible();
    expect(await noSideways(page)).toBe(true);
    await shoot(page, "总览-出事时-手机");
  });
});
