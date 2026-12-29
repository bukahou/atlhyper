/**
 * 改自己的密码：改之前写明所有设备都要重新登录；改好了到登录页上交代，登录名填好，登录之后回到「我的账号」。
 * 没退干净、没收到回答时各有说法；同一个浏览器的别的标签页跟着回到没登录的样子，也不把之后新的登录弄没。
 */
import type { Page } from "@playwright/test";
import type { getTranslations } from "@/i18n";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import type { FakeBackend } from "./support/backend";
import { addProbe } from "./support/page-checks";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

type Texts = ReturnType<typeof getTranslations>;

const PASSWORD = "POST /api/v2/auth/account/password";
const REFRESH = "POST /api/v2/auth/session/refresh";
const LOGIN_PAGE = paths.login(paths.account());
const admin = ACCOUNTS.admin!;

async function submit(page: Page, t: Texts) {
  const a = t.ui.account;
  await page.getByLabel(a.current).fill("the current one");
  for (const nth of [0, 1]) await page.locator('input[autocomplete="new-password"]').nth(nth).fill("a brand new password");
  await page.getByRole("button", { name: a.change, exact: true }).click();
}

/** 改得成：从这一刻起这个人在哪都没登录 */
const changes = (backend: FakeBackend, left: { sessionsKept?: boolean; programsKept?: boolean } = {}) =>
  backend.on(PASSWORD, () => {
    signInAs(backend, "guest");
    return { message: "ok", sessionsKept: false, programsKept: false, ...left };
  });

/** 在登录页用新密码登录：登录名已经填好 */
async function signInAgain(page: Page, backend: FakeBackend, t: Texts) {
  const l = t.ui.login;
  await expect(page.getByLabel(l.username)).toHaveValue(admin.username);
  backend.on("POST /api/v2/user/login", () => {
    signInAs(backend, "admin");
    return { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: admin } };
  });
  await page.getByLabel(l.password).fill("a brand new password");
  await page.getByRole("button", { name: l.submit, exact: true }).click();
  await expect(page).toHaveURL(paths.account());
  expect(backend.callsTo("POST /api/v2/user/login").at(-1)?.body).toEqual({ username: admin.username, password: "a brand new password" });
}

/** 横着不滚、没有字被切掉、不互相盖住 */
async function expectFits(page: Page) {
  const layout = await page.evaluate(() => ({ sideways: window.pageProbe.sideways(), cut: window.pageProbe.cut(), overlapping: window.pageProbe.overlapping() }));
  expect.soft(layout, "放得下").toEqual({ sideways: [], cut: [], overlapping: [] });
}

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 900 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("先写明这台也要重新登录；填错说清规则、不掉线；改好了去登录页说，登录之后回到我的账号", async ({ page, app, backend, consoleErrors, t }) => {
        const a = t.ui.account;
        if (width > 600) {
          await app.open(paths.home());
          await page.locator("button.user").first().click();
          await page.getByRole("link", { name: t.ui.pops.account }).click();
          await expect(page).toHaveURL(paths.account());
        } else await app.open(paths.account());
        await expect(page.getByText(a.changeBody)).toBeVisible();
        await expectFits(page);
        backend.on(PASSWORD, () => new Failure(403, { error: "x", code: "bad_credentials", lockThreshold: 10, maxLockMinutes: 55 }));
        await submit(page, t);
        await expect(page.getByText(fill(a.failures.wrongWithLock, { attempts: 10, minutes: 55 }))).toBeVisible();
        await expectFits(page);
        changes(backend);
        const renewed = backend.callsTo(REFRESH).length;
        await submit(page, t);
        await expect(page).toHaveURL(LOGIN_PAGE);
        await expect(page.getByText(a.changed.done)).toBeVisible();
        await expect(page.getByText(a.sessionsKept.afterSignIn)).toHaveCount(0);
        await expect(page.getByText(t.ui.common.sessionExpired), "不说成登录过期").toHaveCount(0);
        await app.settled();
        await expectFits(page);
        expect(backend.callsTo(REFRESH), "没有可续的了，不去续").toHaveLength(renewed);
        expect(await page.evaluate(() => localStorage.getItem("user"))).toBeNull();
        await signInAgain(page, backend, t);
        await expect(page.getByText(a.withPassword)).toBeVisible();
        consoleErrors.length = 0; // 浏览器自己会报填错的那一次
      });

      for (const left of [{ sessionsKept: true }, { programsKept: true }]) {
        test(`没退干净（${Object.keys(left)[0]}）：不说都退出了，登录页上写去哪里再退一次，登录之后退得了`, async ({ page, app, backend, t }) => {
          const a = t.ui.account;
          await app.open(paths.account());
          changes(backend, left);
          await submit(page, t);
          await expect(page).toHaveURL(LOGIN_PAGE);
          await expect(page.getByText(a.changed.leftovers, { exact: true })).toBeVisible();
          await expect(page.getByText(a.changed.done)).toHaveCount(0);
          await expect(page.getByText(a.sessionsKept.afterSignIn)).toBeVisible();
          await app.settled();
          await expectFits(page);
          await signInAgain(page, backend, t);
          backend.on("POST /api/v2/auth/account/end-other-logins", { message: "ok", data: { endedSessions: 1, programsKept: false } });
          await page.getByRole("button", { name: a.otherLogins.end }).click();
          await expect(page.getByText(fill(a.otherLogins.ended, { n: 1 }))).toBeVisible();
        });
      }

      test("没收到回答、其实改好了：去登录页说可能已经改好了，登录名填好", async ({ page, app, backend, consoleErrors, t }) => {
        await app.open(paths.account());
        await page.route("**/api/v2/auth/account/password", (route) => {
          signInAs(backend, "guest");
          return route.abort("connectionreset");
        });
        await submit(page, t);
        await expect(page).toHaveURL(LOGIN_PAGE);
        await expect(page.getByText(t.ui.account.changed.maybe)).toBeVisible();
        await expect(page.getByText(t.ui.common.sessionExpired)).toHaveCount(0);
        await app.settled();
        await expectFits(page);
        await signInAgain(page, backend, t);
        consoleErrors.length = 0;
      });
    });
  }
}

test("没收到回答、登录还在：留在这一页，说可能已经改好了；再交一次改成了照常", async ({ page, app, backend, consoleErrors, t }) => {
  const a = t.ui.account;
  await app.open(paths.account());
  const renewed = backend.callsTo(REFRESH).length;
  await page.route("**/api/v2/auth/account/password", (route) => route.abort("connectionreset"));
  await submit(page, t);
  await expect(page.getByText(a.failures.noAnswer)).toContainText(a.maybeDone);
  await expect.poll(() => backend.callsTo(REFRESH).length, "续一次期看登录还在不在").toBe(renewed + 1);
  await app.settled();
  await expect(page).toHaveURL(paths.account());
  await page.unroute("**/api/v2/auth/account/password");
  changes(backend);
  await submit(page, t);
  await expect(page.getByText(a.changed.done)).toBeVisible();
  consoleErrors.length = 0;
});

test("别的标签页：马上跟着回到没登录的样子，不提示登录过期、不去续期；这边再登录，刷新之后还在", async ({ page, context, app, backend, t }) => {
  await app.open(paths.account());
  const other = await context.newPage();
  const errors: string[] = [];
  other.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  other.on("pageerror", (e) => errors.push(String(e)));
  await other.goto(paths.services());
  await expect(other.locator("button.user").first()).toContainText(admin.name);
  await other.waitForLoadState("networkidle");
  changes(backend);
  const renewed = backend.callsTo(REFRESH).length;
  await submit(page, t);
  await expect(page).toHaveURL(LOGIN_PAGE);
  await expect(other.locator("button.user").first()).toContainText(t.ui.shell.notLoggedIn);
  await other.waitForLoadState("networkidle");
  await expect(other).toHaveURL(paths.services());
  await expect(other.getByText(t.ui.common.sessionExpired)).toHaveCount(0);
  expect(backend.callsTo(REFRESH)).toHaveLength(renewed);
  await signInAgain(page, backend, t);
  await other.getByRole("link", { name: t.ui.shell.nav.incidents }).first().click(); // 那边接着用
  await other.waitForLoadState("networkidle");
  await page.reload();
  await expect(page.getByText(t.ui.account.withPassword)).toBeVisible();
  expect(errors).toEqual([]);
});
