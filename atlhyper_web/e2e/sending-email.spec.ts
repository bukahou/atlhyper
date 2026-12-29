/** 设置 → 通知的发件设置：登录的验证码也用它寄；最近给成员寄的信寄成没有；没配时写明哪几件事做不了 */
import { paths } from "@/ui/paths";
import { settingsData } from "./data/settings";
import { ago, HOUR, MINUTE } from "./data/time";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";

const SMTP = "GET /api/v2/notify/smtp";
const saved = settingsData[SMTP].data;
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
    });
  }
}
