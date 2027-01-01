/**
 * 用密码登录：登录没成的说法、第一次来与忘了密码的入口；成员页上先确认是本人的小窗（设密码在 set-password.spec.ts，改密码在 change-password.spec.ts）。
 */
import type { components } from "@/types/api.gen";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { accountRules, codeMailed, me } from "./data/session";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { Broken, Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

type Schemas = components["schemas"];

const ADD = "POST /api/v2/user/add";
const RULES = { attempts: 10, minutes: 55 };
const sessionOf = (user: Schemas["AuthMeUser"]) => ({ accessToken: "placeholder-access-token", expiresIn: 900, user });
const reauth = (over: Partial<Schemas["ReauthFailure"]> = {}) => () => new Failure(403, { error: "confirm first", code: "reauth_required", method: "password", ...over });
const wrongPassword = (status: 401 | 403) => () => new Failure(status, { error: "x", code: "bad_credentials", lockThreshold: 10, maxLockMinutes: 55 });

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 900 } });
      test.beforeEach(({ page }) => addProbe(page));

      test.describe("没登录", () => {
        test.use({ viewer: "guest" });

        test("登录没成：每种原因各有说法，规则与等多久来自后端", async ({ page, app, backend, consoleErrors, t }) => {
          const l = t.ui.login;
          const f = t.ui.account.failures;
          await app.open(paths.login());
          await page.getByLabel(l.username).fill("alice");
          for (const [failure, text] of [
            [wrongPassword(401), fill(l.wrongWithLock, RULES)],
            [() => new Failure(429, { error: "x", code: "account_locked", retryAfterSeconds: 3000 }), fill(f.locked, { minutes: 50 })],
            [() => new Failure(429, { error: "x", code: "source_locked", retryAfterSeconds: 300 }), fill(f.sourceLocked, { minutes: 5 })],
            [() => new Failure(429, { error: "x", code: "rate_limited", retryAfterSeconds: 5 }), f.busy],
            [() => new Failure(403, { error: "x", code: "account_disabled" }), f.disabled],
          ] as const) {
            backend.on("POST /api/v2/user/login", failure);
            await page.getByLabel(l.password).fill("placeholder-password");
            await page.getByRole("button", { name: l.submit, exact: true }).click();
            await expect(page.getByText(text)).toBeVisible();
            await expectFits(page);
          }
          consoleErrors.length = 0; // 浏览器自己会报那几次失败
        });

        test("第一次来、忘了密码是同一个入口，填过的邮箱带过去；没配发信时没有这个入口，写找管理员", async ({ page, app, backend, t }) => {
          const l = t.ui.login;
          await app.open(paths.login("/slo"));
          await expectFits(page);
          await page.getByLabel(l.username).fill("chen@example.com");
          await page.getByRole("link", { name: l.firstOrForgot }).click();
          await expect(page).toHaveURL(paths.setPassword("/slo"));
          await expect(page.getByLabel(t.ui.account.mail.address)).toHaveValue("chen@example.com");
          backend.on("GET /api/v2/auth/account-rules", accountRules({ canMailCode: false }));
          await app.open(paths.login());
          await expect(page.getByText(l.forgotAskAdmin)).toBeVisible();
          await expect(page.getByRole("link", { name: l.firstOrForgot })).toHaveCount(0);
          await expectFits(page);
        });
      });

      test("加管理员要先确认是本人：小窗填错说清、确认完接着加，填过的不用重填", async ({ page, app, backend, consoleErrors, t }) => {
        const m = t.ui.members;
        const r = t.ui.account.reauth;
        backend.on(ADD, reauth());
        await app.open(paths.settings("members"));
        await page.getByRole("button", { name: m.addMembers }).click();
        const form = page.getByRole("dialog", { name: m.add.title });
        await form.locator("textarea").fill("alice@example.com");
        await form.getByLabel(m.level).selectOption("3");
        await form.getByRole("button", { name: fill(m.add.confirm, { n: 1 }), exact: true }).click();
        const ask = page.getByRole("dialog", { name: r.title });
        await expect(ask.getByText(r.body)).toBeVisible();
        await expect(form.getByText(m.failures.unknown), "要确认不算没加成").toHaveCount(0);
        await expectFits(page);
        backend.on("POST /api/v2/auth/session/confirm", wrongPassword(403));
        await ask.getByLabel(r.password).fill("wrong");
        await ask.getByRole("button", { name: r.confirm }).click();
        await expect(ask.getByText(fill(t.ui.account.failures.wrongWithLock, RULES))).toBeVisible();
        backend.on("POST /api/v2/auth/session/confirm", () => {
          backend.on(ADD, { message: "ok", data: [{ email: "alice@example.com", result: "added" }] });
          return { message: "ok", data: sessionOf(ACCOUNTS.admin!) };
        });
        await ask.getByLabel(r.password).fill("the right one");
        await ask.getByRole("button", { name: r.confirm }).click();
        await expect(page.getByText(fill(m.add.done, { n: 1 }))).toBeVisible();
        await expect(form).toHaveCount(0);
        expect(backend.callsTo(ADD).at(-1)?.body).toEqual({ emails: ["alice@example.com"], role: 3 });
        consoleErrors.length = 0;
      });
    });
  }
}

test.describe("用外部账号登录的管理员", () => {
  const dana: Schemas["AuthMeUser"] = { id: 4, name: "Dana (google)", username: "", displayName: "Dana", email: "dana@example.com", role: 3, kind: "social", upstream: "google" };

  test.beforeEach(async ({ page, backend }) => {
    signInAs(backend, "admin");
    backend.on("GET /api/v2/auth/me", me(dana));
    backend.on("POST /api/v2/auth/session/refresh", { message: "ok", data: sessionOf(dana) });
    await page.addInitScript((user) => localStorage.setItem("user", JSON.stringify(user)), dana);
  });

  test("我的账号：写明密码在 Google 那边管，没有表单", async ({ page, app, t }) => {
    const a = t.ui.account;
    await app.open(paths.account());
    await expect(page.getByText(fill(a.managedElsewhere, { name: "Google" }))).toBeVisible();
    await expect(page.getByText(fill(a.withProvider, { name: "Google" }), { exact: true })).toBeVisible();
    await expect(page.getByText(fill(a.emailByProvider, { name: "Google" }), { exact: false })).toBeVisible();
    await expect(page.locator("input[type=password]")).toHaveCount(0);
    await expect(page.getByRole("button", { name: a.rename, exact: true }), "名字也以那边的为准").toHaveCount(0);
  });

  test("把人改成管理员：去那边再登录一次，回来弹窗还在，点一下就接着做", async ({ page, app, backend, consoleErrors, t }) => {
    const m = t.ui.members;
    const r = t.ui.account.reauth;
    backend.on("POST /api/v2/user/update-role", reauth({ method: "external", provider: "google" }));
    await page.route("**/api/v2/auth/federation/**", (route) => {
      expect(new URL(route.request().url()).searchParams.get("next")).toBe(paths.settings("members"));
      // 那边登录完，主控建好新的登录、送回页面的回调页
      return route.fulfill({ status: 302, headers: { Location: `/auth/callback#ok=1&next=${encodeURIComponent(paths.settings("members"))}` } });
    });
    await app.open(paths.settings("members"));
    await page.getByRole("row").filter({ hasText: "Ops Lead" }).getByRole("combobox").selectOption("3");
    await page.getByRole("dialog").getByRole("button", { name: t.ui.common.save }).click();
    const ask = page.getByRole("dialog", { name: r.title });
    await expect(ask.getByText(fill(r.external, { name: "Google" }))).toBeVisible();
    backend.on("POST /api/v2/user/update-role", { message: "ok" });
    await ask.getByRole("button", { name: fill(r.goExternal, { name: "Google" }) }).click();
    await expect(page.getByText(r.resumed)).toBeVisible();
    const resumed = page.getByRole("dialog", { name: m.roleChangeTitle });
    await resumed.getByRole("button", { name: t.ui.common.save }).click();
    await expect(resumed).toHaveCount(0);
    expect(backend.callsTo("POST /api/v2/user/update-role").at(-1)?.body).toEqual({ userId: 2, role: 3 });
    expect(await page.evaluate(() => sessionStorage.length), "取出来就删").toBe(0);
    consoleErrors.length = 0;
  });
});

test.describe("没取到登录的规则", () => {
  test.use({ viewer: "guest" });

  test("照常能登录；第一次来的入口留着，不说成没配发信；去了照常能寄", async ({ page, app, backend, consoleErrors, t }) => {
    const l = t.ui.login;
    backend.on("GET /api/v2/auth/account-rules", () => new Broken());
    await app.open(paths.login());
    await expect(page.getByText(l.forgotAskAdmin)).toHaveCount(0);
    await expect(page.getByLabel(l.password)).toBeVisible();
    await page.getByRole("link", { name: l.firstOrForgot }).click();
    await expect(page).toHaveURL(paths.setPassword());
    backend.on("POST /api/v2/auth/password/start", codeMailed);
    await page.getByLabel(t.ui.account.mail.address).fill("chen@example.com");
    await page.getByRole("button", { name: t.ui.account.mail.send }).click();
    await expect(page.getByLabel(t.ui.account.mail.anyCode, { exact: true })).toBeVisible();
    consoleErrors.length = 0;
  });
});

test("改邮箱去外部登录那边确认身份：回来填过的新邮箱还在，点一下接着改", async ({ page, app, backend, consoleErrors, t }) => {
  const c = t.ui.members.changeEmail;
  const CHANGE = "POST /api/v2/user/change-email";
  backend.on(CHANGE, reauth({ method: "external", provider: "google" }));
  await page.route("**/api/v2/auth/federation/**", (route) => route.fulfill({ status: 302, headers: { Location: `/auth/callback#ok=1&next=${encodeURIComponent(paths.settings("members"))}` } }));
  await app.open(paths.settings("members"));
  await page.getByRole("button", { name: fill(t.ui.members.menu.open, { name: "Ops Lead" }) }).click();
  await page.getByRole("button", { name: t.ui.members.menu.change_email }).click();
  const dialog = page.getByRole("dialog", { name: fill(c.title, { name: "Ops Lead" }) });
  await dialog.getByRole("textbox").fill("lead.new@example.com");
  await dialog.getByRole("button", { name: c.confirm, exact: true }).click();
  await page.getByRole("dialog", { name: t.ui.account.reauth.title }).getByRole("button", { name: fill(t.ui.account.reauth.goExternal, { name: "Google" }) }).click();
  await expect(dialog.getByRole("textbox")).toHaveValue("lead.new@example.com");
  backend.on(CHANGE, { message: "ok" });
  await dialog.getByRole("button", { name: c.confirm, exact: true }).click();
  await expect(page.getByText(c.done)).toBeVisible();
  expect(backend.callsTo(CHANGE).at(-1)?.body).toEqual({ userId: 2, email: "lead.new@example.com" });
  consoleErrors.length = 0;
});

test("几个标签页：一个在确认身份时，另一个的续期排在后面，用的是新的那张", async ({ page, context, app, backend, consoleErrors, t }) => {
  const m = t.ui.members;
  const order: string[] = [];
  backend.on(ADD, reauth());
  await app.open(paths.settings("members"));
  const other = await context.newPage();
  await other.goto(paths.home());
  await other.waitForLoadState("networkidle");
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  backend.on("POST /api/v2/auth/session/confirm", async () => {
    order.push("confirm begins");
    await held;
    backend.on(ADD, { message: "ok", data: [{ email: "alice@example.com", result: "added" }] });
    order.push("confirm done");
    return { message: "ok", data: sessionOf(ACCOUNTS.admin!) };
  });
  backend.on("POST /api/v2/auth/session/refresh", () => {
    order.push("refresh");
    return { message: "ok", data: sessionOf(ACCOUNTS.admin!) };
  });
  await page.getByRole("button", { name: m.addMembers }).click();
  await page.getByRole("dialog").locator("textarea").fill("alice@example.com");
  await page.getByRole("dialog").getByRole("button", { name: fill(m.add.confirm, { n: 1 }), exact: true }).click();
  const ask = page.getByRole("dialog", { name: t.ui.account.reauth.title });
  await ask.getByLabel(t.ui.account.reauth.password).fill("the right one");
  order.length = 0;
  await ask.getByRole("button", { name: t.ui.account.reauth.confirm }).click();
  await expect.poll(() => order).toEqual(["confirm begins"]);
  // 另一个标签页重新打开：要先续期，这时得等
  const reloading = other.reload();
  await page.waitForTimeout(800);
  expect(order).toEqual(["confirm begins"]);
  release();
  await reloading;
  await expect.poll(() => order).toEqual(["confirm begins", "confirm done", "refresh"]);
  await expect(page.getByText(fill(m.add.done, { n: 1 }))).toBeVisible();
  consoleErrors.length = 0; // 浏览器自己会报那次「要先确认」
});

