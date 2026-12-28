/**
 * 成员页上要「先确认是本人」的另外几件：重新启用一个管理员。接口说要才弹小窗；要去外部登录那边确认的，回来接着做。
 */
import type { components } from "@/types/api.gen";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { me } from "./data/session";
import { ago, DAY } from "./data/time";
import { addProbe } from "./support/page-checks";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

type Schemas = components["schemas"];

const reauth = (over: Partial<Schemas["ReauthFailure"]> = {}) => () => new Failure(403, { error: "confirm first", code: "reauth_required", method: "password", ...over });
const session = (user: Schemas["AuthMeUser"]) => ({ message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user } });
const formerAdmin: Schemas["UserListItem"] = { id: 8, name: "Former Admin", username: "former-admin", displayName: "Former Admin", email: "former@example.com", role: 3, status: 0, createdAt: ago(90 * DAY), kind: "local", lastActiveAdmin: false, passwordSet: true, canIssueSetupCode: false, canEndLogins: false };

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(language, () => {
    test.use({ language, viewport: { width: 400, height: 900 } });
    test.beforeEach(({ page }) => addProbe(page));

    test("重新启用一个管理员：先确认是本人，确认完接着启用；取消就不启用", async ({ page, app, backend, consoleErrors, t }) => {
      const m = t.ui.members;
      const r = t.ui.account.reauth;
      backend.on("GET /api/v2/user/list", { message: "ok", data: [formerAdmin] });
      backend.on("POST /api/v2/user/update-status", reauth());
      await app.open(paths.settings("members"));
      const enable = page.getByRole("switch");
      await enable.click();
      const ask = page.getByRole("dialog", { name: r.title });
      await ask.getByRole("button", { name: t.ui.common.cancel }).click();
      await expect(ask).toHaveCount(0);
      await expect(page.getByText(m.userSaved)).toHaveCount(0);
      await enable.click();
      const layout = await page.evaluate(() => ({ sideways: window.pageProbe.sideways(), cut: window.pageProbe.cut() }));
      expect(layout).toEqual({ sideways: [], cut: [] });
      backend.on("POST /api/v2/auth/session/confirm", session(ACCOUNTS.admin!));
      await ask.getByLabel(r.password).fill("the current one");
      backend.on("POST /api/v2/user/update-status", { message: "ok" });
      await ask.getByRole("button", { name: r.confirm }).click();
      await expect(page.getByText(m.userSaved)).toBeVisible();
      expect(backend.callsTo("POST /api/v2/user/update-status").map((c) => c.body)).toEqual(Array(3).fill({ userId: 8, status: 1 }));
      consoleErrors.length = 0;
    });
  });
}

test.describe("用外部账号登录的管理员", () => {
  const dana: Schemas["AuthMeUser"] = { id: 4, name: "Dana (google)", username: "", displayName: "Dana", email: "dana@example.com", role: 3, kind: "social", upstream: "google" };

  test.beforeEach(async ({ page, backend }) => {
    signInAs(backend, "admin");
    backend.on("GET /api/v2/auth/me", me(dana));
    backend.on("POST /api/v2/auth/session/refresh", session(dana));
    await page.addInitScript((user) => localStorage.setItem("user", JSON.stringify(user)), dana);
    await page.route("**/api/v2/auth/federation/**", (route) =>
      route.fulfill({ status: 302, headers: { Location: `/auth/callback#ok=1&next=${encodeURIComponent(paths.settings("members"))}` } }),
    );
  });

  test("重新启用一个管理员：去那边再登录一次，回来点一下就启用", async ({ page, app, backend, consoleErrors, t }) => {
    const m = t.ui.members;
    const r = t.ui.account.reauth;
    backend.on("GET /api/v2/user/list", { message: "ok", data: [formerAdmin] });
    backend.on("POST /api/v2/user/update-status", reauth({ method: "external", provider: "google" }));
    await app.open(paths.settings("members"));
    await page.getByRole("switch").click();
    await page.getByRole("dialog", { name: r.title }).getByRole("button", { name: fill(r.goExternal, { name: "Google" }) }).click();
    const resumed = page.getByRole("dialog", { name: fill(m.enableTitle, { name: "Former Admin" }) });
    await expect(resumed).toContainText(m.enableBody);
    backend.on("POST /api/v2/user/update-status", { message: "ok" });
    await resumed.getByRole("button", { name: m.enable }).click();
    await expect(resumed).toHaveCount(0);
    expect(backend.callsTo("POST /api/v2/user/update-status").at(-1)?.body).toEqual({ userId: 8, status: 1 });
    consoleErrors.length = 0;
  });
});
