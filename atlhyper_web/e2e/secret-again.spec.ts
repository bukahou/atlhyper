/** 换了地址要重新填密钥：规则在后端，页面把原因写在那一项下面，填了就能存 */
import { paths } from "@/lib/paths";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";

test("发件设置换了服务器没填密码：写明为什么，弹窗留着；填了就存下", async ({ page, app, backend, consoleErrors, t }) => {
  const n = t.notifications;
  backend.on("PUT /api/v2/notify/smtp", ({ body }) => (body.password ? { message: "ok" } : new Failure(400, { error: "password", code: "invalid_params", field: "password", problem: "secret_again" })));
  await app.open(paths.notify("recv"));
  await page.getByRole("button", { name: new RegExp(`^(${t.ui.notify.modify}|${n.smtp.configure})$`) }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("spinbutton").fill("2525");
  await dialog.getByRole("button", { name: t.ui.common.save }).click();
  await expect(dialog.getByText(n.errors.problems.secret_again.replace("{field}", n.errors.fields.password))).toBeVisible();
  await dialog.locator("input[type=password]").fill("placeholder-password");
  await dialog.getByRole("button", { name: t.ui.common.save }).click();
  await expect(dialog).toHaveCount(0);
  consoleErrors.length = 0; // 浏览器自己会报那次 400
});
