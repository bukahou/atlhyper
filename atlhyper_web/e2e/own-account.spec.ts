/**
 * 我的账号：名字、邮箱、等级，改名字；没有邮箱的老账号补一个（先确认是本人，再凭验证码），以前填的邮箱确认一次。改密码在 change-password.spec.ts。
 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { accountRules, codeMailed, me } from "./data/session";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { Broken, Failure, type Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS } from "./support/viewer";

const ME = "GET /api/v2/auth/me";
const RENAME = "POST /api/v2/auth/account/name";
const START = "POST /api/v2/auth/account/email/start";
const FINISH = "POST /api/v2/auth/account/email/finish";
const admin = ACCOUNTS.admin!;
const fallback: Schemas["AuthMeUser"] = { id: 1, name: "fallback", username: "fallback", displayName: "", email: "", role: 3, kind: "local" };

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 1000 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("改名字：不合格的写在那一格下面，改好了这一页与侧栏都跟着变；管理员的邮箱写明别人改不了", async ({ page, app, backend, consoleErrors, t }) => {
        const a = t.ui.account;
        await app.open(paths.account());
        await expect(page.getByText(a.withEmail)).toBeVisible();
        await expect(page.getByText(a.emailOfAdmin, { exact: false })).toBeVisible();
        await page.getByRole("button", { name: a.rename, exact: true }).click();
        const dialog = page.getByRole("dialog", { name: a.renameTitle });
        const save = dialog.getByRole("button", { name: t.ui.common.save, exact: true });
        await dialog.getByLabel(a.name).fill("Lin");
        backend.on(RENAME, () => new Failure(400, { error: "x", code: "invalid_params", field: "name", problem: "too_long", params: { max: 40 } }));
        await save.click();
        await expect(dialog.getByText(fill(a.nameProblems.too_long, { max: 40 }))).toBeVisible();
        for (const problem of ["reserved", "taken"]) {
          backend.on(RENAME, () => new Failure(400, { error: "x", code: "invalid_params", field: "name", problem }));
          await save.click();
          await expect(dialog.getByText(a.nameProblems[problem])).toBeVisible();
        }
        await expectFits(page);
        backend.on(RENAME, () => {
          backend.on(ME, me({ ...admin, name: "Lin", displayName: "Lin" }));
          return { message: "ok" };
        });
        await save.click();
        await expect(page.getByText(a.renamed)).toBeVisible();
        await expect(page.getByRole("heading", { name: "Lin" })).toBeVisible();
        if (width > 600) await expect(page.locator("button.user").first()).toContainText("Lin");
        expect(backend.callsTo(RENAME).at(-1)?.body).toEqual({ name: "Lin" });
        consoleErrors.length = 0;
      });

      test("没有邮箱的补一个：写明不补会怎样；先确认是本人；补上之后改密码凭验证码", async ({ page, app, backend, consoleErrors, t }) => {
        const a = t.ui.account;
        backend.on(ME, me(fallback));
        backend.on("POST /api/v2/auth/session/refresh", { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: fallback } });
        backend.on(START, () => new Failure(403, { error: "x", code: "reauth_required", method: "password" }));
        await app.open(paths.account());
        await expect(page.getByText(a.addEmail.why)).toBeVisible();
        await expect(page.getByText(a.byCurrent)).toBeVisible();
        await expect(page.getByText(a.withUsername)).toBeVisible();
        await expectFits(page);
        await page.getByLabel(a.mail.address).fill("lin@example.com");
        await page.getByRole("button", { name: a.mail.send }).click();
        const ask = page.getByRole("dialog", { name: a.reauth.title });
        backend.on("POST /api/v2/auth/session/confirm", { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: fallback } });
        await ask.getByLabel(a.reauth.password).fill("the current one");
        backend.on(START, () => new Failure(409, { error: "x", code: "email_taken" }));
        await ask.getByRole("button", { name: a.reauth.confirm }).click();
        await expect(page.getByText(a.failures.emailTaken)).toBeVisible();
        backend.on(START, codeMailed);
        await page.getByRole("button", { name: a.mail.send }).click();
        await expect(page.getByText(fill(a.addEmail.sent, { email: "lin@example.com", minutes: 10 }))).toBeVisible();
        expect(backend.callsTo(START).at(-1)?.body).toEqual({ email: "lin@example.com", language });
        await expectFits(page);
        await page.locator('input[autocomplete="one-time-code"]').fill("482913");
        const confirm = page.getByRole("button", { name: a.addEmail.confirm });
        backend.on(FINISH, () => new Failure(400, { error: "x", code: "mail_code_invalid" }));
        await confirm.click();
        await expect(page.getByText(a.failures.mailCodeInvalid)).toBeVisible();
        backend.on(FINISH, () => {
          backend.on(ME, me({ ...fallback, email: "lin@example.com" }));
          return { message: "ok" };
        });
        await confirm.click();
        await expect(page.getByText(a.addEmail.done)).toBeVisible();
        await expect(page.getByText(a.addEmail.why)).toHaveCount(0);
        await expect(page.getByText(fill(a.byCode, { email: "lin@example.com" }))).toBeVisible();
        expect(backend.callsTo(FINISH).at(-1)?.body).toEqual({ email: "lin@example.com", code: "482913" });
        expect(await page.evaluate(() => sessionStorage.length), "用掉了就不留着").toBe(0);
        await expectFits(page);
        consoleErrors.length = 0;
      });

      test("以前填的邮箱还没确认过：写明现在用什么登录、改密码凭什么；预先填好，确认之后和别人一样", async ({ page, app, backend, t }) => {
        const a = t.ui.account;
        const old = { ...fallback, email: "lin@example.com" };
        backend.on(ME, me(old, { unconfirmed: true, suggested: "lin@example.com" }));
        backend.on(START, codeMailed);
        await app.open(paths.account());
        await expect(page.getByText(a.addEmail.unconfirmed)).toBeVisible();
        await expect(page.getByText(a.withUsername)).toBeVisible();
        await expect(page.getByText(a.byCurrent)).toBeVisible();
        const profile = page.locator(".kv", { hasText: a.email }).first();
        await expect(profile).toContainText(`lin@example.com${fill(t.ui.join.paren, { text: a.emailUnconfirmed })}`);
        await expect(page.getByLabel(a.mail.address)).toHaveValue("lin@example.com");
        await expectFits(page);
        await page.getByRole("button", { name: a.mail.send }).click();
        await page.locator('input[autocomplete="one-time-code"]').fill("482913");
        backend.on(FINISH, () => {
          backend.on(ME, me(old));
          return { message: "ok" };
        });
        await page.getByRole("button", { name: a.addEmail.confirmIt }).click();
        await expect(page.getByText(a.addEmail.confirmed)).toBeVisible();
        await expect(page.getByText(a.addEmail.unconfirmed)).toHaveCount(0);
        await expect(page.getByText(a.withEmail)).toBeVisible();
        expect(backend.callsTo(FINISH).at(-1)?.body).toEqual({ email: "lin@example.com", code: "482913" });
      });
    });
  }
}

test("没有邮箱、也没配发信：不给填，写明忘了密码怎么办", async ({ page, app, backend, t }) => {
  const a = t.ui.account;
  backend.on(ME, me(fallback, { mail: false }));
  backend.on("GET /api/v2/auth/account-rules", accountRules({ canMailCode: false }));
  await app.open(paths.account());
  await expect(page.getByText(a.addEmail.whyNoMail)).toBeVisible();
  await expect(page.getByLabel(a.mail.address)).toHaveCount(0);
});

test.describe("不是管理员", () => {
  test.use({ viewer: "operator" });
  const old = { ...ACCOUNTS.operator!, email: "" };

  test("换邮箱找管理员；没有邮箱的，忘了密码也是找管理员", async ({ page, app, backend, t }) => {
    const a = t.ui.account;
    await app.open(paths.account());
    await expect(page.getByText(a.emailByAdmin, { exact: false })).toBeVisible();
    backend.on(ME, me(old));
    await app.open(paths.account());
    await expect(page.getByText(a.addEmail.whyForMember)).toBeVisible();
    backend.on(ME, me(old, { mail: false }));
    await app.open(paths.account());
    await expect(page.getByText(a.addEmail.whyNoMailForMember)).toBeVisible();
    backend.on(ME, me(ACCOUNTS.operator, { mail: false }));
    await app.open(paths.account());
    await expect(page.getByText(a.forgot, { exact: true })).toBeVisible();
  });
});

test("管理员忘了现在的密码：别人让不了他重新注册，写明怎么办", async ({ page, app, backend, t }) => {
  backend.on(ME, me(admin, { mail: false }));
  await app.open(paths.account());
  await expect(page.getByText(t.ui.account.forgotAsAdmin, { exact: true })).toBeVisible();
});

test("寄出验证码之后，光标就在要填的那一格里", async ({ page, app, backend, t }) => {
  backend.on("POST /api/v2/auth/account/password/code", codeMailed);
  await app.open(paths.account());
  await page.getByRole("button", { name: t.ui.account.mail.sendMine }).click();
  await expect(page.locator('input[autocomplete="one-time-code"]')).toBeFocused();
});

test("没填名字、也没有账号名：写明别人看到的是邮箱", async ({ page, app, backend, t }) => {
  const nameless: Schemas["AuthMeUser"] = { id: 5, name: "lin@example.com", username: "", displayName: "", email: "lin@example.com", role: 1, kind: "local" };
  backend.on(ME, me(nameless));
  await app.open(paths.account());
  await expect(page.getByRole("heading", { name: "lin@example.com" })).toBeVisible();
  await expect(page.getByText(t.ui.account.noNameShowsEmail)).toBeVisible();
});

test("以前填的不是邮箱：照原样写出来、不预先填；没配发信时不给填，写明等配好了再确认", async ({ page, app, backend, t }) => {
  const a = t.ui.account;
  backend.on(ME, me({ ...fallback, email: "n/a" }, { unconfirmed: true }));
  await app.open(paths.account());
  await expect(page.getByText(`n/a${fill(t.ui.join.paren, { text: a.emailUnconfirmed })}`)).toBeVisible();
  await expect(page.getByLabel(a.mail.address)).toHaveValue("");
  backend.on(ME, me({ ...fallback, email: "n/a" }, { unconfirmed: true, mail: false }));
  backend.on("GET /api/v2/auth/account-rules", accountRules({ canMailCode: false }));
  await app.open(paths.account());
  await expect(page.getByText(a.addEmail.unconfirmedNoMail)).toBeVisible();
  await expect(page.getByLabel(a.mail.address)).toHaveCount(0);
});

test("改密码该凭哪样没取到：说没取到，不一直转圈，也不给填", async ({ page, app, backend, consoleErrors, t }) => {
  backend.on(ME, () => new Broken());
  await app.open(paths.account(), { showsLoading: true });
  const card = page.locator(".card", { hasText: t.ui.account.changeTitle }).last();
  await expect(card.getByText(t.ui.states.connection.accessUnknown)).toBeVisible();
  await expect(card.locator("input")).toHaveCount(0);
  consoleErrors.length = 0;
});
