/**
 * 退出登录：我的账号里退出别处的（两种账号都有），成员页退出一个用外部账号登录的成员的全部。没做成、没做干净时照实说，按钮留着再点一次。
 */
import type { Page } from "@playwright/test";
import type { components } from "@/types/api.gen";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { me } from "./data/session";
import { ago, HOUR } from "./data/time";
import { addProbe } from "./support/page-checks";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

type Schemas = components["schemas"];

const ended = (endedSessions: number, programsKept = false): Schemas["EndedLoginsResponse"] => ({ message: "ok", data: { endedSessions, programsKept } });
const sessionsKept = () => new Failure(503, { error: "x", code: "sessions_kept" });
const bobby: Schemas["AuthMeUser"] = { id: 9, name: "Bobby (google)", username: "", displayName: "Bobby", email: "bobby@example.com", role: 1, kind: "social", upstream: "google" };

const signedIn = { accessToken: "placeholder-access-token", expiresIn: 900, user: ACCOUNTS.admin! };
const newPassword = async (page: Page) => {
  for (const nth of [0, 1]) await page.locator('input[autocomplete="new-password"]').nth(nth).fill("a brand new password");
};

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 900 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("我的账号：退出别处的登录，说清会断开外部程序；没退出成就再点一次", async ({ page, app, backend, consoleErrors, t }) => {
        const o = t.ui.account.otherLogins;
        signInAs(backend, "viewer");
        backend.on("GET /api/v2/auth/me", me(bobby)); // 没有密码的人也有
        await app.open(paths.account());
        await expect(page.getByText(o.body)).toBeVisible();
        const button = page.getByRole("button", { name: o.end });
        backend.on("POST /api/v2/auth/account/end-other-logins", sessionsKept);
        await button.click();
        await expect(page.getByText(o.kept)).toBeVisible();
        backend.on("POST /api/v2/auth/account/end-other-logins", ended(2, true));
        await button.click();
        await expect(page.getByText(fill(o.ended, { n: 2 }))).toBeVisible();
        await expect(page.getByText(o.kept)).toBeHidden();
        await expect(page.getByText(t.ui.programs.afterPassword.kept)).toBeVisible();
        const layout = await page.evaluate(() => ({ sideways: window.pageProbe.sideways(), cut: window.pageProbe.cut(), overlapping: window.pageProbe.overlapping() }));
        expect(layout).toEqual({ sideways: [], cut: [], overlapping: [] });
        backend.on("POST /api/v2/auth/account/end-other-logins", ended(0));
        await button.click();
        await expect(page.getByText(o.none)).toBeVisible();
        await expect(page.getByText(t.ui.programs.afterPassword.kept)).toBeHidden();
        consoleErrors.length = 0;
      });

      test("成员页：用外部账号登录的给「退出他的登录」，没做干净时小窗留着再点一次", async ({ page, app, backend, consoleErrors, t }) => {
        const m = t.ui.members;
        await app.open(paths.settings("members"));
        const open = page.getByRole("button", { name: m.endLogins });
        await expect(open).toHaveCount(1); // 本地账号怀疑被盗时用设定码
        await open.click();
        const dialog = page.getByRole("dialog");
        await expect(dialog).toContainText(fill(m.endLoginsTitle, { name: "SRE Viewer (google)" }));
        const confirm = dialog.getByRole("button", { name: m.endAll });
        backend.on("POST /api/v2/user/end-logins", sessionsKept);
        await confirm.click();
        await expect(dialog).toContainText(m.failures.sessionsKept);
        backend.on("POST /api/v2/user/end-logins", ended(3, true));
        await confirm.click();
        await expect(dialog).toContainText(m.failures.programsKept);
        await expect(dialog).not.toContainText(m.failures.sessionsKept);
        const layout = await page.evaluate(() => ({ sideways: window.pageProbe.sideways(), cut: window.pageProbe.cut() }));
        expect(layout).toEqual({ sideways: [], cut: [] });
        backend.on("POST /api/v2/user/end-logins", ({ body }) => (expect(body).toEqual({ userId: 3 }), ended(3)));
        await confirm.click();
        await expect(dialog).toBeHidden();
        await expect(page.getByText(fill(m.loginsEnded, { n: 3 }))).toBeVisible();
        consoleErrors.length = 0;
      });

      test("改密码：以前的登录没退出成时说清楚，再退出一次", async ({ page, app, backend, consoleErrors, t }) => {
        const k = t.ui.account.sessionsKept;
        await app.open(paths.account());
        backend.on("POST /api/v2/auth/account/password", { message: "ok", data: signedIn, endedSessions: 0, sessionsKept: true, programsKept: true });
        await page.getByLabel(t.ui.account.current).fill("the current one");
        await newPassword(page);
        await page.getByRole("button", { name: t.ui.account.change, exact: true }).click();
        await expect(page.getByText(k.kept)).toBeVisible();
        await expect(page.getByText(t.ui.programs.afterPassword.kept)).toBeHidden(); // 再退一次会连程序一起断，不用说两遍
        backend.on("POST /api/v2/auth/account/end-other-logins", sessionsKept);
        await page.getByRole("button", { name: k.again }).click();
        await expect(page.getByText(k.still)).toBeVisible();
        const layout = await page.evaluate(() => ({ sideways: window.pageProbe.sideways(), cut: window.pageProbe.cut() }));
        expect(layout).toEqual({ sideways: [], cut: [] });
        backend.on("POST /api/v2/auth/account/end-other-logins", ended(1, true));
        await page.getByRole("button", { name: k.again }).click();
        await expect(page.getByText(k.done)).toBeVisible();
        await expect(page.getByText(t.ui.programs.afterPassword.kept)).toBeVisible();
        consoleErrors.length = 0;
      });

      test("凭设定码设密码：以前的登录没退出成、这台又没登录上时，说登录之后去哪里退", async ({ page, app, backend, t }) => {
        const k = t.ui.account.sessionsKept;
        await app.open(`${paths.setPassword()}#code=7K2M-9QXD&username=alice`);
        await newPassword(page);
        backend.on("POST /api/v2/auth/setup", { message: "ok", data: null, endedSessions: 0, sessionsKept: true, programsKept: false });
        await page.getByRole("button", { name: t.ui.account.setup.submit }).click();
        await expect(page.getByText(k.afterSignIn)).toBeVisible();
        await expect(page.getByRole("button", { name: k.again })).toBeHidden();
      });

      test("凭设定码设密码：以前的登录没退出成时留在这一页，再退出一次", async ({ page, app, backend, t }) => {
        const k = t.ui.account.sessionsKept;
        await app.open(`${paths.setPassword()}#code=7K2M-9QXD&username=alice`);
        await newPassword(page);
        backend.on("POST /api/v2/auth/setup", { message: "ok", data: signedIn, endedSessions: 0, sessionsKept: true, programsKept: false });
        backend.on("POST /api/v2/auth/account/end-other-logins", ended(1));
        await page.getByRole("button", { name: t.ui.account.setup.submit }).click();
        await page.getByRole("button", { name: k.again }).click();
        await expect(page.getByText(k.done)).toBeVisible();
      });

      test("成员页按被盗重置：以前的登录没退出成时，在给地址的小窗里再退一次，不用重新发码", async ({ page, app, backend, consoleErrors, t }) => {
        const m = t.ui.members;
        await app.open(paths.settings("members"));
        backend.on("POST /api/v2/user/setup-code", { message: "ok", data: { username: "ops-lead", code: "7K2M-9QXD", link: "/set-password#code=7K2M-9QXD&username=ops-lead", expiresAt: ago(-24 * HOUR), endedSessions: 0, sessionsKept: true, programsKept: false } });
        await page.getByRole("button", { name: m.resetPassword }).first().click();
        await page.getByText(m.stolen, { exact: true }).click();
        await page.getByRole("dialog").getByRole("button", { name: m.issue }).click();
        const dialog = page.getByRole("dialog");
        await expect(dialog).toContainText(m.setupCode.sessionsKept);
        const again = dialog.getByRole("button", { name: m.setupCode.endAgain });
        backend.on("POST /api/v2/user/end-logins", sessionsKept);
        await again.click();
        await expect(dialog).toContainText(m.setupCode.sessionsStillKept);
        backend.on("POST /api/v2/user/end-logins", ({ body }) => (expect(body).toEqual({ userId: 2 }), ended(2)));
        await again.click();
        await expect(dialog).toContainText(m.setupCode.endedNow);
        await expect(dialog).toContainText("7K2M-9QXD");
        consoleErrors.length = 0;
      });
    });
  }
}
