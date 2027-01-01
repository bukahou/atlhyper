/** 设置 → 通知的发件设置：登录的验证码也用它寄，所以只有管理员能改、改之前先确认是本人；由部署配置给的只能看；最近给成员寄的信寄成没有；没配时写明哪几件事做不了 */
import type { Page } from "@playwright/test";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { settingsData } from "./data/settings";
import { ago, HOUR, MINUTE } from "./data/time";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { me } from "./data/session";
import { Failure, type Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

const SMTP = "GET /api/v2/notify/smtp";
const SAVE = "PUT /api/v2/notify/smtp";
const CONFIRM = "POST /api/v2/auth/session/confirm";
const saved = settingsData[SMTP].data;
const deployed: Schemas["NotifySMTP"] = { ...saved, fromDeployment: true, user: "", fromAddress: "noreply@example.com", updatedAt: null, accountMails: [] };
const smtpCard = (page: Page, title: string) => page.locator(".card", { has: page.getByRole("heading", { name: title }) });
const reauth = (over: Partial<Schemas["ReauthFailure"]> = {}) => () => new Failure(403, { error: "confirm first", code: "reauth_required", method: "password", ...over });
const session = (user: Schemas["AuthMeUser"]) => ({ message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user } });
const mail = (minutes: number, kind: Schemas["AccountMail"]["kind"], errorKind: Schemas["AccountMail"]["errorKind"] = ""): Schemas["AccountMail"] => ({ sentAt: ago(minutes * MINUTE), kind, status: errorKind ? "failed" : "success", errorKind });

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 1000 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("最近寄的几封：哪种信、寄成没有、为什么没寄成；多的收着", async ({ page, app, backend, t }) => {
        const u = t.ui.notify;
        const mails = [mail(5, "forgot_password"), mail(9, "first_password", "hourly_limit"), mail(20, "change_password", "auth"), mail(40, "add_email"), mail(HOUR / MINUTE, "email_changed")];
        backend.on(SMTP, { message: "ok", data: { ...saved, accountMails: mails } });
        await app.open(paths.notify("recv"));
        await expect(page.getByText(u.smtpForCodes)).toBeVisible();
        const rows = page.locator(".account-mails li");
        await expect(rows).toHaveCount(3);
        await expect(rows.nth(1)).toContainText(u.accountMails.kinds.first_password);
        await expect(rows.nth(1)).toContainText(u.accountMails.errors.hourly_limit);
        await expect(rows.nth(2)).toContainText(u.accountMails.errors.auth);
        await expectFits(page);
        await page.locator(".account-mails .more-rows").click();
        await expect(rows).toHaveCount(5);
      });

      test("没配：写明成员收不了验证码，邮件接收人也收不到", async ({ page, app, backend, t }) => {
        const u = t.ui.notify;
        backend.on(SMTP, { message: "ok", data: { ...saved, configured: false, host: "", user: "", passwordConfigured: false, updatedAt: null, accountMails: [] } });
        await app.open(paths.notify("recv"));
        await expect(page.getByText(u.smtpMissingCodes)).toBeVisible();
        await expect(page.getByText(t.notifications.smtp.notConfiguredHint)).toBeVisible();
        await expect(page.getByText(u.accountMails.none)).toBeVisible();
        await expect(page.getByRole("button", { name: t.notifications.smtp.configure, exact: true })).toBeVisible();
        await expectFits(page);
      });

      test("由部署配置给的：看得到从哪里寄、寄成没有，写明网页上改不了，没有能点的「修改」", async ({ page, app, backend, t }) => {
        const u = t.ui.notify;
        backend.on(SMTP, { message: "ok", data: { ...deployed, accountMails: [mail(5, "first_password"), mail(9, "forgot_password", "auth")] } });
        await app.open(paths.notify("recv"));
        const card = smtpCard(page, t.notifications.smtp.title);
        await expect(card).toContainText(`${deployed.host}:${deployed.port} · TLS`);
        await expect(card.getByText(deployed.fromAddress)).toBeVisible();
        await expect(card.getByText(u.smtpDeployed)).toBeVisible();
        await expect(card.getByText(u.smtpDeployedAccount)).toBeVisible();
        await expect(card.locator(".account-mails li")).toHaveCount(2);
        await expect(card.getByText(u.modify, { exact: true })).toHaveCount(0);
        await expect(card.getByText(u.smtpAdminsOnly)).toHaveCount(0);
        await expectFits(page);
      });

      test("改之前先确认是本人，确认完接着存，填过的不用重填", async ({ page, app, backend, consoleErrors, t }) => {
        const n = t.notifications.smtp;
        const r = t.ui.account.reauth;
        backend.on(SAVE, reauth());
        await app.open(paths.notify("recv"));
        await page.locator("section.card", { has: page.getByRole("heading", { name: n.title }) }).getByRole("button", { name: t.ui.notify.modify, exact: true }).click();
        const form = page.getByRole("dialog", { name: n.title });
        await form.locator("input[type=password]").fill("placeholder-password");
        await form.getByRole("button", { name: t.ui.common.save }).click();
        const ask = page.getByRole("dialog", { name: r.title });
        await ask.getByRole("button", { name: t.ui.common.cancel }).click();
        await expect(page.getByText(n.savedToast)).toHaveCount(0);
        await form.getByRole("button", { name: t.ui.common.save }).click();
        backend.on(CONFIRM, session(ACCOUNTS.admin!));
        await ask.getByLabel(r.password).fill("the current one");
        backend.on(SAVE, { message: "ok", data: saved });
        await ask.getByRole("button", { name: r.confirm }).click();
        await expect(page.getByText(n.savedToast)).toBeVisible();
        await expect(form).toHaveCount(0);
        expect(backend.callsTo(SAVE).map((c) => (c.body as { password: string }).password)).toEqual(Array(3).fill("placeholder-password"));
        consoleErrors.length = 0; // 浏览器自己会报那几次 403
      });
    });
  }

  test.describe(`${language} · 2 级`, () => {
    test.use({ language, viewer: "operator" });

    test("看得到发件设置，改不了，写明为什么；接收人照样能改", async ({ page, app, t }) => {
      const u = t.ui.notify;
      await app.open(paths.notify("recv"));
      const card = smtpCard(page, t.notifications.smtp.title);
      await expect(card.getByText(saved.host)).toBeVisible();
      await expect(card.getByText(u.smtpAdminsOnly)).toBeVisible();
      await expect(card.getByRole("button", { name: u.modify, exact: true })).toHaveCount(0);
      await expect(card.locator(".locked", { hasText: u.modify })).toHaveAttribute("title", fill(t.ui.states.lockedNeedDo, { level: t.ui.levels.names[3] }));
      await expect(page.getByRole("button", { name: t.notifications.receivers.test, exact: true }).first()).toBeEnabled();
    });

    test("由部署配置给的：同样写明改不了，不说「只有管理员能改」", async ({ page, app, backend, t }) => {
      const u = t.ui.notify;
      backend.on(SMTP, { message: "ok", data: deployed });
      await app.open(paths.notify("recv"));
      const card = smtpCard(page, t.notifications.smtp.title);
      await expect(card.getByText(u.smtpDeployed)).toBeVisible();
      await expect(card.getByText(u.smtpAdminsOnly)).toHaveCount(0);
      await expect(card.locator(".locked")).toHaveCount(0);
    });
  });
}

test("填的时候改成由部署配置给了：写明为什么没存，弹窗收起，那一块换成只能看的", async ({ page, app, backend, consoleErrors, t }) => {
  const u = t.ui.notify;
  await app.open(paths.notify("recv"));
  await page.getByRole("button", { name: u.modify, exact: true }).first().click();
  const form = page.getByRole("dialog", { name: t.notifications.smtp.title });
  await form.locator("input[type=password]").fill("placeholder-password");
  backend.on(SAVE, () => new Failure(409, { error: "x", code: "mail_server_deployed" }));
  backend.on(SMTP, { message: "ok", data: deployed });
  await form.getByRole("button", { name: t.ui.common.save }).click();
  await expect(page.getByText(t.ui.states.viewErrors.mail_server_deployed)).toBeVisible();
  await expect(form).toHaveCount(0);
  await expect(page.getByText(u.smtpDeployed)).toBeVisible();
  consoleErrors.length = 0; // 浏览器自己会报那次 409
});

test("用外部账号登录的管理员：去那边再登录一次，回来填过的还在，密码要重新填", async ({ page, app, backend, consoleErrors, t }) => {
  const n = t.notifications.smtp;
  const r = t.ui.account.reauth;
  const dana: Schemas["AuthMeUser"] = { id: 4, name: "Dana (google)", username: "", displayName: "Dana", email: "dana@example.com", role: 3, kind: "social", upstream: "google" };
  signInAs(backend, "admin");
  backend.on("GET /api/v2/auth/me", me(dana));
  backend.on("POST /api/v2/auth/session/refresh", session(dana));
  await page.addInitScript((user) => localStorage.setItem("user", JSON.stringify(user)), dana);
  await page.route("**/api/v2/auth/federation/**", (route) =>
    route.fulfill({ status: 302, headers: { Location: `/auth/callback#ok=1&next=${encodeURIComponent(paths.notify("recv"))}` } }),
  );
  backend.on(SAVE, reauth({ method: "external", provider: "google" }));
  await app.open(paths.notify("recv"));
  await page.locator("section.card", { has: page.getByRole("heading", { name: n.title }) }).getByRole("button", { name: t.ui.notify.modify, exact: true }).click();
  const form = page.getByRole("dialog", { name: n.title });
  await form.getByRole("spinbutton").fill("2525");
  await form.locator("input[type=password]").fill("placeholder-password");
  await form.getByRole("button", { name: t.ui.common.save }).click();
  await page.getByRole("dialog", { name: r.title }).getByRole("button", { name: fill(r.goExternal, { name: "Google" }) }).click();
  await expect(form.getByRole("spinbutton")).toHaveValue("2525");
  await expect(form.locator("input[type=password]")).toHaveValue("");
  await expect(form.getByText(t.ui.notify.smtpTypePasswordAgain)).toBeVisible();
  expect(await page.evaluate(() => JSON.stringify(sessionStorage))).not.toContain("placeholder-password");
  backend.on(SAVE, { message: "ok", data: saved });
  const before = backend.callsTo(SAVE).length;
  await form.getByRole("button", { name: t.ui.common.save }).click();
  await expect(form.locator(".mnote.crit")).toHaveText(t.ui.notify.smtpTypePasswordAgain);
  expect(backend.callsTo(SAVE).length).toBe(before);
  await form.locator("input[type=password]").fill("placeholder-password");
  await form.getByRole("button", { name: t.ui.common.save }).click();
  await expect(form).toHaveCount(0);
  expect(backend.callsTo(SAVE).at(-1)?.body).toMatchObject({ port: 2525, password: "placeholder-password" });
  consoleErrors.length = 0;
});
