/** 设置 · AI 的白名单：写了不会生效的命名空间，填的时候与存下之后都写明 */
import { mockAutonomy } from "@/mock/ai-settings/data";
import { fill } from "@/lib/format/template";
import { expect, test } from "./support/test";

test("系统与 AtlHyper 自己的命名空间写进白名单时提示不会生效，去掉就不提示；别的命名空间不提示", async ({ page, app, backend, t }) => {
  const m = t.ui.ai.allowlistModal;
  const inert = fill(m.inert, { list: "kube-system" });
  backend.on("GET /api/v2/ai/autonomy", { ...mockAutonomy, allowlist: [{ change: "restart", targetKinds: ["Deployment"], namespaces: ["shop", "kube-system"] }] });
  await app.open("/settings/ai");
  await expect(page.getByText(inert)).toBeVisible();
  await page.getByRole("button", { name: t.ui.ai.limits.edit }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("kube-*", { exact: false })).toBeVisible();
  await expect(dialog.getByText(inert)).toBeVisible();
  await dialog.getByRole("button", { name: /kube-system/ }).click();
  await expect(dialog.getByText(inert)).toHaveCount(0);
  await dialog.getByRole("textbox", { name: m.namespaces }).fill("atlhyper-dev");
  await dialog.getByRole("textbox", { name: m.namespaces }).press("Enter");
  await expect(dialog.getByText(fill(m.inert, { list: "atlhyper-dev" }))).toBeVisible();
});

test("一条规则的三项各写着是什么，上沿对齐；去掉在下面", async ({ page, app, backend, t }) => {
  const m = t.ui.ai.allowlistModal;
  backend.on("GET /api/v2/ai/autonomy", { ...mockAutonomy, allowlist: [{ change: "restart", targetKinds: ["Deployment"], namespaces: ["shop"] }] });
  await app.open("/settings/ai");
  await page.getByRole("button", { name: t.ui.ai.limits.edit }).click();
  const rule = page.getByRole("dialog").locator(".rule");
  const tops = await Promise.all([m.change, m.targetKinds, m.namespaces].map(async (name) => (await rule.getByText(name, { exact: true }).boundingBox())!.y));
  expect(Math.max(...tops) - Math.min(...tops)).toBeLessThanOrEqual(2);
  expect((await rule.getByRole("button", { name: m.remove, exact: true }).boundingBox())!.y).toBeGreaterThan(tops[0] + 40);
});
