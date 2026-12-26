/** 错误详情的四种情况：新引入、旧问题、定位不到行、没有看代码的权限 */
import { CLIENT_ERROR, groups, NEW_ERROR, OLD_ERROR, UNLOCATED_ERROR } from "./data/errors";
import { expect, test } from "./support/test";
import { sentence } from "./support/wording";
import { paths } from "@/ui/paths";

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
