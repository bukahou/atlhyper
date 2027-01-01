/** 错误：清单一种一行；详情的四种情况（新引入、旧问题、定位不到行、没有看代码的权限） */
import { CLIENT_ERROR, errorsData, groups, NEW_ERROR, OLD_ERROR, UNLOCATED_ERROR } from "./data/errors";
import { expectOnFirstScreen } from "./layout/support";
import { expect, test } from "./support/test";
import { sentence } from "./support/wording";
import { paths } from "@/lib/paths";

test("新引入：写明是哪次发布带来的、列出出错那一行，以前没有过才说第一次出现", async ({ page, app, t }) => {
  const x = t.ui.errors.detail;
  await app.open(paths.error(NEW_ERROR));
  await expect(page.getByRole("heading", { name: x.main.lead.introduced })).toHaveText(sentence(x.main.introduced));
  await expect(page.getByText("history.go:44").first()).toBeVisible();
  await expect(page.getByText(/r\.db\.QueryContext\(ctx/)).toBeVisible();
  await expect(page.getByText(sentence(x.now.firstTime))).toBeVisible();
});

test("旧问题：早就出现过的不说成第一次出现", async ({ page, app, t }) => {
  const x = t.ui.errors.detail;
  await app.open(paths.error(OLD_ERROR));
  await expect(page.getByRole("heading", { name: x.main.lead.code_unchanged })).toBeVisible();
  await expect(page.getByText(sentence(x.now.seenBeforeNow))).toBeVisible();
  await expect(page.getByText(sentence(x.now.firstTime))).toHaveCount(0);
});

test("定位不到行：出错的请求接在主卡下面，不留一大块空白", async ({ page, app, t }) => {
  await app.open(paths.error(UNLOCATED_ERROR));
  const main = (await page.locator(".ed-main").boundingBox())!;
  const requests = (await page.locator(".card", { has: page.getByRole("heading", { name: t.ui.errors.detail.requests.title }) }).boundingBox())!;
  expect([requests.x, requests.width]).toEqual([main.x, main.width]);
  expect(requests.y - (main.y + main.height)).toBeLessThan(24);
});

test("定位不到行：写为什么没有、怎么才能有", async ({ page, app, t }) => {
  const x = t.ui.errors.detail;
  await app.open(paths.error(UNLOCATED_ERROR));
  await expect(page.getByRole("heading", { name: x.miss.title })).toBeVisible();
  await expect(page.getByText(x.miss.why.record_exception)).toBeVisible();
  await expect(page.getByText(x.miss.how.record_exception)).toBeVisible();
});

test("调用方的问题：看得到，不当成服务出错", async ({ page, app, t }) => {
  await app.open(paths.error(CLIENT_ERROR));
  await expect(page.getByRole("heading", { name: groups[CLIENT_ERROR].type })).toBeVisible();
  await expect(page.getByText(sentence(t.ui.errors.detail.now.firstTime))).toHaveCount(0);
});

test.describe("没登录", () => {
  test.use({ viewer: "guest" });
  test("次数看得到，代码、样例说明要什么权限，不去取代码", async ({ page, app, backend, t }) => {
    await app.open(paths.error(NEW_ERROR));
    await expect(page.getByText("1,043").first()).toBeVisible();
    await expect(page.getByRole("heading", { name: t.ui.errors.detail.locked.title })).toBeVisible();
    await expect(page.getByText(/r\.db\.QueryContext\(ctx/)).toHaveCount(0);
    expect(backend.callsTo("GET /api/v2/errors/{fingerprint}/code")).toEqual([]);
  });
});

test("清单：一种一行，写着谁、什么错、它说的头一句；怎么算的收在「？」里", async ({ page, app, t }) => {
  const s = t.ui.errors;
  await app.open(paths.errors());
  const rows = page.getByRole("table", { name: s.table.title }).getByRole("link");
  await expect(rows.first()).toContainText("context deadline exceeded");
  for (const row of await rows.all()) expect((await row.boundingBox())!.height).toBeLessThan(56);
  await expect(page.getByText(s.howSame)).toBeHidden();
  await page.getByLabel(t.ui.states.explain).click();
  await expect(page.getByText(s.howSame)).toBeVisible();
});

test("清单在手机上不横着滚：谁、什么错、几次、从什么时候起都看得到", async ({ page, app, t }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await app.open(paths.errors());
  const table = page.getByRole("table", { name: t.ui.errors.table.title });
  expect(await table.evaluate((el) => el.parentElement!.scrollWidth - el.parentElement!.clientWidth)).toBe(0);
  const row = table.getByRole("link").first();
  for (const text of ["checkout", "context.DeadlineExceeded", t.ui.errors.states.new, "1,043", `${t.ui.errors.table.since} 02-01 11:19`]) await expect(row.getByText(text).first()).toBeVisible();
});

test("这段时间没有出错：没有空的柱图，只说没有", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/errors";
  const list = errorsData[KEY];
  const none = { new: 0, back: 0, rising: 0, ongoing: 0, known: 0 };
  backend.on(KEY, { ...list, items: [], services: [], perStep: { old: list.perStep.old.map(() => 0), fresh: list.perStep.old.map(() => 0) }, summary: { ...list.summary, kinds: 0, occurrences: 0, errorRequestPct: 0, topService: "", topServiceCount: 0, topServicePct: 0, byState: none } });
  await app.open(paths.errors());
  await expect(page.getByText(t.ui.errors.table.empty)).toBeVisible();
  await expect(page.locator(".err-bars")).toHaveCount(0);
});

test("一种错误：是什么、最近一次是多久以前、在哪几条请求里，都在第一屏", async ({ page, app, t }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await app.open(paths.error(NEW_ERROR));
  const d = t.ui.errors.detail;
  await expectOnFirstScreen(page, page.getByRole("heading", { level: 1 }));
  await expectOnFirstScreen(page, page.getByText(/最近一次 \d+ 分钟前（02-01 11:5\d）/));
  const requests = page.locator(".card", { has: page.getByRole("heading", { name: d.requests.title, exact: true }) });
  await expectOnFirstScreen(page, requests.getByRole("link", { name: d.requests.open }).first());
});
