/** 审计里和成员有关的记录：改了邮箱、没登录上的原因写成话；批准与预先批准已经没有了，以前的记录照样看得懂 */
import { paths } from "@/lib/paths";
import { ago, MINUTE } from "./data/time";
import type { Schemas } from "./support/routes";
import { expect, test } from "./support/test";

const record = (id: number, over: Partial<Schemas["AuditLog"]>): Schemas["AuditLog"] => ({
  id, timestamp: ago(id * MINUTE), userId: 1, username: "admin", role: 3, source: "web", action: "update", resource: "user", method: "POST", path: "/api/v2/user/change-email", status: 200, success: true, ip: "192.0.2.44", durationMs: 12, target: { kind: "user", namespace: "", name: "Alice" }, ...over,
});
const refused = (id: number, errorMessage: string) => record(id, { userId: 0, username: "", role: 0, action: "login", success: false, status: 302, method: "GET", path: "/api/v2/auth/federation/google/callback", errorMessage, target: null });

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language });

    test("改了成员的邮箱、寄验证码；以前的批准与预先批准", async ({ page, app, backend, t }) => {
      const a = t.ui.audit;
      const [actions, resources]: Record<string, string>[] = [a.actions, a.resources];
      const data = [
        record(1, { action: "change_email" }), record(2, { action: "create", resource: "mail_code" }), record(3, { action: "approve", resource: "application" }), record(4, { action: "expire", resource: "application", source: "system" }), record(5, { action: "create", resource: "preapproved_email" }), record(6, { action: "reregister" }),
      ];
      backend.on("GET /api/v2/audit/logs", { message: "ok", total: data.length, retentionDays: 90, data });
      await app.open(paths.settings("audit"));
      const rows = page.getByRole("table", { name: a.title }).locator(".tr-btn");
      await expect(rows).toHaveCount(6);
      await expect(rows.nth(0).getByText(a.actions.change_email, { exact: true })).toBeVisible();
      await expect(rows.nth(5).getByText(a.actions.reregister, { exact: true })).toBeVisible();
      for (const [i, { action, resource }] of data.entries()) {
        if (i > 0 && i < 5) for (const text of [actions[action], resources[resource].trim()]) await expect(rows.nth(i)).toContainText(text);
      }
    });

    test("用外部账号没登录上的原因，现在的与以前的都写成话", async ({ page, app, backend, t }) => {
      const reasons = t.ui.audit.externalLogin;
      const codes = ["not_listed", "registered_with_password", "registered_with_external", "email_changed", "awaiting_approval", "too_many_applicants"] as const;
      backend.on("GET /api/v2/audit/logs", { message: "ok", total: codes.length, retentionDays: 90, data: codes.map((code, i) => refused(i + 1, code)) });
      await app.open(paths.settings("audit"));
      const rows = page.getByRole("table", { name: t.ui.audit.title }).locator(".tr-btn");
      for (const [i, code] of codes.entries()) {
        await rows.nth(i).click();
        await expect(page.locator(".auditd").getByText(reasons[code], { exact: true })).toBeVisible();
      }
    });
  });
}
