/** Secret 抽屉里的「内容」：AtlHyper 自己用的谁都不给看，写明原因、键名照给；别的应用的照旧按权限 */
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { APP_SECRET, OWN_SECRET } from "./data/infra";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { signInAs } from "./support/viewer";

for (const viewer of ["operator", "admin"] as const) {
  test(`${viewer}：自己用的 Secret 写明不给看，没有「显示」；别的应用的管理员能看，操作员上锁`, async ({ page, app, backend, t }) => {
    signInAs(backend, viewer);
    const d = t.ui.resources.drawer;
    await app.open(paths.resources("secret", { namespace: "platform", name: OWN_SECRET }));
    const drawer = page.getByRole("dialog");
    await expect(drawer.getByText(t.ui.credentials.own.content)).toBeVisible();
    await expect(drawer.getByText("MASTER_ENCRYPTION_KEY")).toBeVisible();
    await expect(drawer.getByRole("button", { name: d.reveal })).toHaveCount(0);

    backend.on("POST /api/v2/ops/secrets/data", { message: "ok", data: { password: "placeholder-value" } });
    await app.open(paths.resources("secret", { namespace: "data", name: APP_SECRET }));
    await expect(drawer.getByText(t.ui.credentials.own.content)).toHaveCount(0);
    await expect(drawer.getByText("password")).toBeVisible(); // 键名两级都看得到
    if (viewer === "operator") {
      await expect(drawer.getByText(fill(t.ui.states.lockedNeedSee, { level: t.ui.levels.names[3] }))).toBeVisible();
      await expect(drawer.getByRole("button", { name: d.reveal })).toHaveCount(0);
      return;
    }
    await drawer.getByRole("button", { name: d.reveal }).click();
    await expect(drawer.getByText("placeholder-value")).toBeVisible();
  });
}

test("打开抽屉之后才变成不给看的：点「显示」写明原因", async ({ page, app, backend, consoleErrors, t }) => {
  backend.on("POST /api/v2/ops/secrets/data", () => new Failure(409, { error: "withheld", code: "withheld" }));
  await app.open(paths.resources("secret", { namespace: "data", name: APP_SECRET }));
  const drawer = page.getByRole("dialog");
  await drawer.getByRole("button", { name: t.ui.resources.drawer.reveal }).click();
  await expect(drawer.getByText(t.ui.ops.failed.withheld)).toBeVisible();
  consoleErrors.length = 0; // 浏览器自己会报那次 409
});
