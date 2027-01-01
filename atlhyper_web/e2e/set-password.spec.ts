/**
 * 设密码：第一次来、忘了密码都是这一页。填邮箱收验证码、再设新密码，设好就登录进来；没配发信的安装凭管理员给的链接。
 */
import type { Page } from "@playwright/test";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { accountRules, codeMailed, me } from "./data/session";
import { NOW } from "./data/time";
import type { FakeBackend } from "./support/backend";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { Failure, type Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { signInAs } from "./support/viewer";

const START = "POST /api/v2/auth/password/start";
const FINISH = "POST /api/v2/auth/password/finish";
const LINK = "POST /api/v2/auth/setup";
const CODE = "7K2M-9QXD-4WTR-B8NP";
const EMAIL = "chen@example.com";
const chen: Schemas["AuthMeUser"] = { id: 9, name: "Chen", username: "", displayName: "Chen", email: EMAIL, role: 1, kind: "local" };
const sessionOf = (user: Schemas["AuthMeUser"]) => ({ accessToken: "placeholder-access-token", expiresIn: 900, user });

const codeField = (page: Page) => page.locator('input[autocomplete="one-time-code"]');
const newPassword = async (page: Page, next: string, again = next) => {
  await page.locator('input[autocomplete="new-password"]').nth(0).fill(next);
  await page.locator('input[autocomplete="new-password"]').nth(1).fill(again);
};

/** 设好了：之后每个接口都把他当成登录着的人 */
const setsPassword = (backend: FakeBackend, left: { sessionsKept?: boolean; programsKept?: boolean } = {}) => () => {
  signInAs(backend, "viewer");
  backend.on("GET /api/v2/auth/me", me(chen));
  backend.on("POST /api/v2/auth/session/refresh", { message: "ok", data: sessionOf(chen) });
  return { message: "ok", data: sessionOf(chen), sessionsKept: false, programsKept: false, ...left };
};

test.use({ viewer: "guest" });

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 900 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("两步：填邮箱、填码与新密码；写错了、寄得太勤都说清楚；不合要求时换一个再交；设好就登录进去，回到原来要去的页面", async ({ page, app, backend, consoleErrors, t }) => {
        const a = t.ui.account;
        await app.open(paths.setPassword("/slo"));
        await expect(page.getByText(a.setup.desc)).toBeVisible();
        await expectFits(page);
        const send = page.getByRole("button", { name: a.mail.send });
        await expect(send).toBeDisabled();
        for (const [failure, text] of [
          [new Failure(400, { error: "x", code: "invalid_params", field: "email", problem: "format" }), a.failures.emailInvalid],
          [new Failure(429, { error: "x", code: "rate_limited", retryAfterSeconds: 5 }), fill(a.mail.tooSoon, { seconds: 5 })],
          [new Failure(429, { error: "x" }), a.failures.tooMany],
          [new Failure(409, { error: "x", code: "mail_not_configured" }), a.failures.mailNotConfigured],
        ] as const) {
          backend.on(START, () => failure);
          await page.getByLabel(a.mail.address).fill("chen");
          await send.click();
          await expect(page.getByText(text)).toBeVisible();
        }
        backend.on(START, codeMailed);
        await page.getByLabel(a.mail.address).fill(` ${EMAIL} `);
        await send.click();
        await expect(page.getByText(fill(a.setup.sent, { email: EMAIL, minutes: 10 }))).toBeVisible();
        await expect(page.getByText(fill(a.setup.externalOnly, { providers: "Google" }))).toBeVisible();
        expect(backend.callsTo(START).at(-1)?.body).toEqual({ email: EMAIL, language });
        await expectFits(page);

        const submit = page.getByRole("button", { name: a.setup.submit });
        await codeField(page).fill("482 913");
        await newPassword(page, "a brand new password", "a brand new passwerd");
        await expect(page.getByText(a.mismatch)).toBeVisible();
        await expect(submit).toBeDisabled();
        for (const [failure, text] of [
          [new Failure(400, { error: "x", code: "mail_code_invalid" }), a.failures.mailCodeInvalid + t.ui.join.sentence + a.setup.keepsFailing],
          [new Failure(400, { error: "x", code: "invalid_params", field: "password", problem: "too_short", params: { min: 12 } }), fill(a.passwordProblems.too_short, { min: 12 })],
        ] as const) {
          backend.on(FINISH, () => failure);
          await newPassword(page, "password1234");
          await submit.click();
          await expect(page.getByText(text)).toBeVisible();
        }
        await expectFits(page);
        backend.on(FINISH, setsPassword(backend));
        await newPassword(page, "a brand new password");
        await submit.click();
        await expect(page).toHaveURL("/slo");
        expect(backend.callsTo(FINISH).at(-1)?.body).toEqual({ email: EMAIL, code: "482913", newPassword: "a brand new password" });
        expect(await page.evaluate(() => sessionStorage.length), "用掉了就不留着").toBe(0);
        consoleErrors.length = 0;
      });

      test("刷新了还在第二步，倒计时接着走；到时候能再寄；换一个邮箱回到第一步", async ({ page, app, backend, t }) => {
        const m = t.ui.account.mail;
        backend.on(START, codeMailed);
        await app.open(paths.setPassword());
        await page.getByLabel(m.address).fill(EMAIL);
        await page.getByRole("button", { name: m.send }).click();
        await expect(page.getByRole("button", { name: fill(m.resendIn, { n: 60 }) })).toBeDisabled();
        const at = (seconds: number) => page.clock.setFixedTime(new Date(new Date(NOW).getTime() + seconds * 1000));
        await at(12);
        await page.reload();
        await app.settled();
        await expect(page.getByRole("button", { name: fill(m.resendIn, { n: 48 }) })).toBeDisabled();
        expect(JSON.stringify(await page.evaluate(() => ({ ...sessionStorage }))), "只记寄到哪、什么时候寄的").toMatch(/chen@example\.com/);
        await at(60);
        await page.getByRole("button", { name: m.resend, exact: true }).click();
        await expect(page.getByText(m.resent)).toBeVisible();
        await expect(page.getByRole("button", { name: fill(m.resendIn, { n: 60 }) })).toBeDisabled();
        expect(backend.callsTo(START)).toHaveLength(2);
        await page.getByRole("button", { name: m.otherEmail }).click();
        await expect(page.getByLabel(m.address)).toHaveValue(EMAIL);
        await expect(codeField(page)).toHaveCount(0);
      });

      test("凭链接：邮箱带好、改不了，码从地址栏去掉，不自动提交；用过了说找管理员再要一条；设好就登录进去", async ({ page, app, backend, consoleErrors, t }) => {
        const a = t.ui.account;
        backend.on("GET /api/v2/auth/account-rules", accountRules({ canMailCode: false }));
        await app.open(`${paths.setPassword()}#code=${CODE}&username=${encodeURIComponent(EMAIL)}`);
        expect(page.url(), "读完就从地址栏去掉").not.toContain("#");
        await expect(page.getByLabel(a.email, { exact: true })).toHaveValue(EMAIL);
        await expect(page.getByLabel(a.email, { exact: true })).not.toBeEditable();
        await expect(page.getByText(fill(a.setup.byLink, { hours: 24 }))).toBeVisible();
        await expect(page.getByText(CODE)).toHaveCount(0);
        await expectFits(page);
        expect(backend.callsTo(LINK), "打开链接不算交").toHaveLength(0);
        const submit = page.getByRole("button", { name: a.setup.submit });
        await newPassword(page, "a brand new password");
        backend.on(LINK, () => new Failure(400, { error: "x", code: "setup_code_invalid" }));
        await submit.click();
        await expect(page.getByText(a.failures.linkInvalid)).toBeVisible();
        await expect(page.getByText(a.maybeDone), "一上来就不对的，不说可能已经设好了").toHaveCount(0);
        await expectFits(page);
        backend.on(LINK, setsPassword(backend));
        await submit.click();
        await expect(page).toHaveURL(paths.home());
        expect(backend.callsTo(LINK).at(-1)?.body).toEqual({ username: EMAIL, code: CODE, password: "a brand new password" });
        consoleErrors.length = 0;
      });

      test("没配发信、又没有链接（或刷新掉了）：没有要填的，写明去哪里找", async ({ page, app, backend, t }) => {
        backend.on("GET /api/v2/auth/account-rules", accountRules({ canMailCode: false }));
        await app.open(paths.setPassword());
        await expect(page.getByText(t.ui.account.setup.noMail)).toBeVisible();
        await expect(page.locator("main input")).toHaveCount(0);
        await expect(page.getByRole("link", { name: t.ui.account.setup.backToLogin })).toHaveAttribute("href", paths.login("/"));
        await expectFits(page);
      });

      test("以前的登录没退出成时留在这一页，再退出一次；这台没登录上时说登录之后去哪里退", async ({ page, app, backend, t }) => {
        const a = t.ui.account;
        backend.on(START, codeMailed);
        const toSecondStep = async () => {
          await app.open(paths.setPassword());
          await page.getByLabel(a.mail.address).fill(EMAIL);
          await page.getByRole("button", { name: a.mail.send }).click();
          await codeField(page).fill("482913");
          await newPassword(page, "a brand new password");
        };
        await toSecondStep();
        backend.on(FINISH, { message: "ok", data: null, sessionsKept: true, programsKept: false });
        await page.getByRole("button", { name: a.setup.submit }).click();
        await expect(page.getByText(a.sessionsKept.afterSignIn)).toBeVisible();
        await expect(page.getByRole("link", { name: a.signIn })).toHaveAttribute("href", paths.login("/"));
        await expectFits(page);
        await toSecondStep();
        backend.on(FINISH, setsPassword(backend, { sessionsKept: true }));
        backend.on("POST /api/v2/auth/account/end-other-logins", { message: "ok", data: { endedSessions: 1, programsKept: false } });
        await page.getByRole("button", { name: a.setup.submit }).click();
        await page.getByRole("button", { name: a.sessionsKept.again }).click();
        await expect(page.getByText(a.sessionsKept.done)).toBeVisible();
      });
    });
  }
}

test("交上去、回答丢了：说可能已经设好了；再交一次说码不对时也这样说", async ({ page, app, backend, consoleErrors, t }) => {
  const a = t.ui.account;
  await app.open(`${paths.setPassword()}#code=${CODE}&username=${encodeURIComponent(EMAIL)}`);
  await newPassword(page, "a brand new password");
  const submit = page.getByRole("button", { name: a.setup.submit });
  await page.route("**/api/v2/auth/setup", (route) => route.abort("connectionreset"));
  await submit.click();
  await expect(page.getByText(a.maybeDone)).toBeVisible();
  await page.unroute("**/api/v2/auth/setup");
  backend.on(LINK, () => new Failure(400, { error: "x", code: "setup_code_invalid" }));
  await submit.click();
  await expect(page.getByText(a.failures.linkInvalid)).toBeVisible();
  await expect(page.getByText(a.maybeDone)).toBeVisible();
  consoleErrors.length = 0;
});

test.describe("这个浏览器登录着另一个人", () => {
  test.use({ viewer: "viewer" });
  test("设之前说一声会换掉", async ({ page, app, t }) => {
    await app.open(`${paths.setPassword()}#code=${CODE}&username=${encodeURIComponent(EMAIL)}`);
    await expect(page.getByText(fill(t.ui.account.setup.otherSignedIn, { name: "Carol" }))).toBeVisible();
  });
});
