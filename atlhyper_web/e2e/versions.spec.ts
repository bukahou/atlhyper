/**
 * 换版那一会儿网页与主控不是同一版：收到的内容和页面对不上时只有那一块写「没取到」，别的照常；
 * 网页已经换了新版的自动刷新一次，有没保存的内容时只提示；换齐后不用人管就恢复。
 */
import type { Page } from "@playwright/test";
import { changesData } from "./data/changes";
import { ACTIVE_INCIDENT, activeIncident, rollbackPlan, rolledBackPlan, unverifiedPlan } from "./data/incidents";
import { defaultData } from "./data";
import { NOW } from "./data/time";
import { OtherVersion, type Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { sentence } from "./support/wording";
import { REFRESH } from "@/queries/refresh";
import { paths } from "@/ui/paths";

const WEB_VERSION = "**/web-version";

/** 现在提供网页的是哪一版；页面自己的这一版是 local */
const serveVersion = (page: Page, version: string) => page.route(WEB_VERSION, (route) => route.fulfill({ json: { version } }));

/** 页面一共加载过几次 */
function countLoads(page: Page): () => number {
  let n = 0;
  page.on("load", () => n++);
  return () => n;
}

test.afterEach(({ consoleErrors }) => {
  // 画不出来的那一块 React 会把原因写进控制台，正是这里要造的
  consoleErrors.splice(0, consoleErrors.length, ...consoleErrors.filter((e) => !/TypeError|UnreadableResponse|has no|Error: /.test(e)));
});

test("网页还是这一版：只有对不上的那一块写没取到，换齐后重试就有", async ({ page, app, backend, t }) => {
  await app.open(paths.services());
  const loads = countLoads(page);
  backend.on("GET /api/v2/changes", () => new OtherVersion({ entries: [] }));
  await page.getByRole("navigation", { name: t.ui.shell.navLabel }).getByRole("link", { name: t.ui.shell.nav.changes, exact: true }).click();
  await expect(page.getByText(t.ui.states.unreadable)).toBeVisible();
  await expect(page.getByRole("navigation", { name: t.ui.shell.navLabel }).getByRole("link", { name: t.ui.shell.nav.services, exact: true })).toBeVisible();

  backend.on("GET /api/v2/changes", changesData["GET /api/v2/changes"]!);
  await page.getByRole("button", { name: t.ui.common.retry, exact: true }).click();
  await expect(page.getByText(t.ui.states.unreadable)).toHaveCount(0);
  await app.settled();
  await expect(page.getByText(t.ui.states.loadFailed)).toHaveCount(0);
  expect(loads(), "网页没换新版，不刷新").toBe(0);
});

test("换齐后不用人管：隔一会儿自己重取，恢复原样，不刷新页面", async ({ page, app, backend, t }) => {
  await page.clock.install({ time: NOW });
  // 整页画不出来的（内容在 Card 外面取）与只有一块画不出来的各一页
  for (const [path, key] of [
    [paths.changes(), "GET /api/v2/changes"],
    [paths.service("shop", "checkout", "profiles"), "GET /api/v2/profiles/{id}"],
  ] as const) {
    const good = defaultData[key]!;
    backend.on(key, () => new OtherVersion({}));
    await page.goto(path);
    await expect(page.getByText(t.ui.states.unreadable).first(), path).toBeVisible();
    const loads = countLoads(page);
    backend.on(key, good as never);
    await page.clock.fastForward(REFRESH.slow + 1_000);
    await expect(page.getByText(t.ui.states.unreadable), path).toHaveCount(0);
    await app.settled();
    expect(loads(), path).toBe(0);
  }
});

test("网页已经换了新版：自动刷新一次，说一声；刷新后还是对不上也不再自动刷新", async ({ page, app, backend, t }) => {
  await app.open(paths.services());
  await serveVersion(page, "next");
  const loads = countLoads(page);
  backend.on("GET /api/v2/changes", () => new OtherVersion({ entries: [] }));
  await page.getByRole("navigation", { name: t.ui.shell.navLabel }).getByRole("link", { name: t.ui.shell.nav.changes, exact: true }).click();
  // 刷新后拿到的还是旧网页（几个副本没换齐）：改成提示，由人来点
  await expect(page.getByText(t.ui.states.newVersion.ready)).toBeVisible();
  await expect(page.locator("[data-sonner-toast]").getByRole("button", { name: t.ui.states.newVersion.reload, exact: true })).toBeVisible();
  await app.settled();
  expect(loads(), "只自动刷新一次").toBe(1);
});

test("刷新后就好了的：写明刚才自动刷新过", async ({ page, app, backend, t }) => {
  await app.open(paths.services());
  await serveVersion(page, "next");
  backend.on("GET /api/v2/changes", () => new OtherVersion({ entries: [] }));
  page.once("load", () => backend.on("GET /api/v2/changes", changesData["GET /api/v2/changes"]!));
  await page.getByRole("navigation", { name: t.ui.shell.navLabel }).getByRole("link", { name: t.ui.shell.nav.changes, exact: true }).click();
  await expect(page.getByText(t.ui.states.newVersion.reloaded)).toBeVisible();
  await expect(page.getByText(t.ui.states.unreadable)).toHaveCount(0);
});

test("页面上有没保存的内容：只提示，不刷新，内容还在", async ({ page, backend, t }) => {
  let answer = () => {};
  const waiting = new Promise<void>((resolve) => (answer = resolve));
  backend.on("GET /api/v2/aiops/incidents/{id}/chain", async () => {
    await waiting;
    return new OtherVersion({ stages: [] });
  });
  await serveVersion(page, "next");
  await page.goto(paths.incident(ACTIVE_INCIDENT));
  await page.locator("summary").filter({ hasText: t.ui.incidentPage.folds.process }).first().click();
  await page.getByRole("button", { name: t.ui.incidents.investigation.reinvestigate }).first().click();
  const note = page.getByRole("textbox", { name: t.ui.incidents.investigation.noteLabel });
  await note.fill("Checkout was scaled down by hand at noon.");
  const loads = countLoads(page);

  answer();
  await expect(page.getByText(t.ui.states.newVersion.unsaved)).toBeVisible();
  await expect(note).toHaveValue("Checkout was scaled down by hand at noon.");
  expect(loads()).toBe(0);
});

test("主控先换、整套回应都认不出：外壳还在，每一块说没取到，不整页白掉", async ({ page, backend, t }) => {
  backend.otherVersion((key, body) => (/\/auth\/|\/clusters/.test(key) || typeof body !== "object" ? undefined : {}));
  for (const path of [paths.home(), paths.incidents(), paths.incident(ACTIVE_INCIDENT), paths.changes(), paths.services(), paths.service("shop", "checkout"), paths.capacity(), paths.errors(), paths.slo()]) {
    await page.goto(path);
    await expect(page.getByText(t.ui.states.loadFailed).first(), path).toBeVisible();
    await expect(page.getByRole("navigation", { name: t.ui.shell.navLabel }).getByRole("link", { name: t.ui.shell.nav.services, exact: true }), path).toBeVisible();
  }
});

test("旧版主控不认「只要待核实的」：不把全部方案说成待核实；方案缺几项也照样画出来", async ({ page, app, backend, t }) => {
  const old = (p: Schemas["ActionPlan"]) => {
    const { previousUnverified: _p, facts: _f, needsVerification: _n, evidence: _e, ...rest } = p;
    return rest;
  };
  backend.on("GET /api/v2/plans", () => new OtherVersion({ plans: [rollbackPlan, rolledBackPlan, unverifiedPlan].map(old) }));
  await app.open(paths.incidents());
  await expect(page.getByRole("table", { name: t.ui.incidents.table.title }).getByRole("link", { name: activeIncident.subjectName }).first()).toBeVisible();
  await expect(page.getByText(sentence(t.ui.incidents.plans.verify.listTitle))).toHaveCount(0);

  await app.open(paths.incident(ACTIVE_INCIDENT));
  await expect(page.locator(".plan").filter({ hasText: rollbackPlan.title }).first()).toBeVisible();
  await expect(page.getByText(t.ui.states.unreadable)).toHaveCount(0);
});

test("服务的三页写数据截至几点；旧版主控没给时刻时不写，页面照常画", async ({ page, app, backend, t }) => {
  const asOf = page.getByText(sentence(t.ui.services.asOf));
  const pages = [paths.services(), paths.serviceMap(), paths.service("shop", "checkout")];
  for (const path of pages) {
    await app.open(path);
    await expect(asOf.first(), path).toBeVisible();
  }
  const without = (key: keyof typeof defaultData) => {
    const { window: _w, ...rest } = defaultData[key] as { window: unknown };
    backend.on(key, () => new OtherVersion(rest));
  };
  without("GET /api/v2/observe/services");
  without("GET /api/v2/observe/services/map");
  without("GET /api/v2/observe/services/{namespace}/{name}");
  for (const path of pages) {
    await app.open(path);
    await expect(page.getByText("checkout").first(), path).toBeVisible();
    await expect(asOf, path).toHaveCount(0);
    await expect(page.getByText(t.ui.states.unreadable)).toHaveCount(0);
  }
});
