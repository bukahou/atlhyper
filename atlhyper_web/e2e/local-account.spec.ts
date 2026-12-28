/**
 * 本地账号的几处页面：登录没成的说法、凭设定码设密码、我的账号（改密码）、成员页给设定码与解锁、先确认是本人的小窗。
 */
import type { Locator, Page } from "@playwright/test";
import type { components } from "@/types/api.gen";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { me } from "./data/session";
import { ago, HOUR } from "./data/time";
import type { FakeBackend } from "./support/backend";
import { addProbe } from "./support/page-checks";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

type Schemas = components["schemas"];

const RULES = { hours: 24, min: 12, attempts: 10, minutes: 55 };
const CODE = "7K2M-9QXD-4WTR-B8NP";
const setupCode = (over: Partial<Schemas["SetupCode"]> = {}): Schemas["SetupCode"] => ({
  username: "alice", code: CODE, link: `https://atlhyper.example.com/set-password#code=${CODE}&username=alice`, expiresAt: ago(-24 * HOUR), endedSessions: 0, sessionsKept: false, programsKept: false, ...over,
});
const alice: Schemas["AuthMeUser"] = { id: 9, name: "Alice", username: "alice", displayName: "Alice", email: "", role: 1, kind: "local" };
const sessionOf = (user: Schemas["AuthMeUser"]) => ({ accessToken: "placeholder-access-token", expiresIn: 900, user });
const reauth = (over: Partial<Schemas["ReauthFailure"]> = {}) => () => new Failure(403, { error: "confirm first", code: "reauth_required", method: "password", ...over });
const wrongPassword = (status: 401 | 403) => () => new Failure(status, { error: "x", code: "bad_credentials", lockThreshold: 10, maxLockMinutes: 55 });

/** 横着不滚、没有字被切掉、不互相盖住 */
async function expectFits(page: Page) {
  const layout = await page.evaluate(() => {
    const p = window.pageProbe;
    return { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping() };
  });
  expect.soft(layout, "放得下").toEqual({ sideways: [], cut: [], spilling: [], overlapping: [] });
}

/** 新密码的两格（标签里连着规则，按顺序取） */
const newPassword = (page: Page, nth: 0 | 1 = 0) => page.locator('input[autocomplete="new-password"]').nth(nth);

/** 表格里的这段字被省略号截掉了没有 */
const cutOff = (text: Locator) =>
  text.evaluate((el) => {
    for (let n: Element | null = el; n && !n.matches("[role=row]"); n = n.parentElement) if (n.clientWidth > 0 && n.scrollWidth > n.clientWidth) return true;
    return false;
  });

/** 以 alice 登录好了：之后每个接口都把她当成登录着的人 */
function becomes(backend: FakeBackend, user: Schemas["AuthMeUser"]) {
  signInAs(backend, "viewer");
  backend.on("GET /api/v2/auth/me", me(user));
  backend.on("POST /api/v2/auth/session/refresh", { message: "ok", data: sessionOf(user) });
}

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
          await expect(page.getByRole("link", { name: l.setupLink })).toHaveAttribute("href", paths.setPassword());
          consoleErrors.length = 0; // 浏览器自己会报那几次失败
        });

        test("设密码：地址里的登录名与码填好、从地址栏去掉、不自动提交；不合要求时能换一个再交；设好就登录进去", async ({ page, app, backend, consoleErrors, t }) => {
          const a = t.ui.account;
          await app.open(`${paths.setPassword()}#code=${CODE}&username=alice`);
          expect(page.url(), "读完就从地址栏去掉").not.toContain("#");
          await expect(page.getByLabel(a.username, { exact: true })).toHaveValue("alice");
          await expect(page.getByLabel(a.setup.code)).toHaveValue(CODE);
          await expect(page.getByText(fill(a.setup.desc, RULES))).toBeVisible();
          await expectFits(page);
          expect(backend.callsTo("POST /api/v2/auth/setup"), "打开链接不算交").toHaveLength(0);
          const submit = page.getByRole("button", { name: a.setup.submit });
          const type = async (next: string, again: string) => {
            await newPassword(page).fill(next);
            await newPassword(page, 1).fill(again);
          };
          await type("a brand new password", "a brand new passwerd");
          await expect(page.getByText(a.mismatch)).toBeVisible();
          await expect(submit).toBeDisabled();
          for (const [problem, params] of [["common", {}], ["too_short", { min: 12 }], ["same_as_identifier", {}]] as const) {
            backend.on("POST /api/v2/auth/setup", () => new Failure(400, { error: "x", code: "invalid_params", field: "password", problem, params }));
            await type("password1234", "password1234");
            await submit.click();
            await expect(page.getByText(fill(a.passwordProblems[problem], params))).toBeVisible();
          }
          await expectFits(page);
          backend.on("POST /api/v2/auth/setup", () => {
            becomes(backend, alice);
            return { message: "ok", data: sessionOf(alice), endedSessions: 0, sessionsKept: false, programsKept: false };
          });
          await type("a brand new password", "a brand new password");
          await submit.click();
          await expect(page).toHaveURL(paths.home());
          expect(backend.callsTo("POST /api/v2/auth/setup").at(-1)?.body).toEqual({ username: "alice", code: CODE, password: "a brand new password" });
          consoleErrors.length = 0;
        });
      });

      test("我的账号：改密码，填错说清规则，改好写明别处退出了几处", async ({ page, app, backend, consoleErrors, t }) => {
        const a = t.ui.account;
        if (width > 600) {
          await app.open(paths.home());
          await page.locator("button.user").first().click();
          await page.getByRole("link", { name: t.ui.pops.account }).click();
          await expect(page).toHaveURL(paths.account());
        } else await app.open(paths.account());
        await expect(page.getByText(a.withPassword)).toBeVisible();
        await expectFits(page);
        const send = async () => {
          await page.getByLabel(a.current).fill("the current one");
          await newPassword(page).fill("a brand new password");
          await newPassword(page, 1).fill("a brand new password");
          await page.getByRole("button", { name: a.change, exact: true }).click();
        };
        backend.on("POST /api/v2/auth/account/password", wrongPassword(403));
        await send();
        await expect(page.getByText(fill(a.failures.wrongWithLock, RULES))).toBeVisible();
        backend.on("POST /api/v2/auth/account/password", { message: "ok", data: sessionOf(ACCOUNTS.admin!), endedSessions: 2, sessionsKept: false, programsKept: false });
        await send();
        await expect(page.getByText(fill(a.changedEnded, { n: 2 }))).toBeVisible();
        await expect(page.getByLabel(a.current)).toHaveValue("");
        await expectFits(page);
        consoleErrors.length = 0;
      });

      test("成员页：锁着的、还没设密码的写出来；重置分两种；给出的地址只显示一次", async ({ page, app, backend, t }) => {
        const m = t.ui.members;
        backend.on("POST /api/v2/user/setup-code", ({ body }) => ({ message: "ok", data: setupCode({ username: "ops-lead", endedSessions: body.revokeNow ? 3 : 0 }) }));
        backend.on("POST /api/v2/user/unlock", { message: "ok" });
        await app.open(paths.settings("members"));
        const row = (name: string) => page.getByRole("row").filter({ hasText: name });
        await expect(row("New Colleague")).toContainText(m.passwordNotSet);
        if (width > 600) {
          await page.setViewportSize({ width, height: 1600 }); // 上面还有别的几栏：拉高了只看横着有没有被切掉
          for (const button of await row("Night Shift").getByRole("button").all()) await expect(button, "按钮不被表格切掉").toBeInViewport({ ratio: 0.99 });
          expect(await cutOff(row("New Colleague").getByText(m.neverLoggedIn)), "「没登录过」写全").toBe(false);
        }
        expect(await cutOff(row("Night Shift").locator("small").last()), "锁到什么时候写全").toBe(false);
        await expect(row("New Colleague").getByRole("button", { name: m.giveSetupCode })).toBeVisible();
        await expect(row("SRE Viewer (google)").getByRole("button", { name: m.resetPassword })).toHaveCount(0);
        await row("Ops Lead").getByRole("button", { name: m.resetPassword }).click();
        const dialog = page.getByRole("dialog");
        await expect(dialog.getByText(m.forgottenBody)).toBeVisible();
        await dialog.getByRole("button", { name: m.stolen }).click();
        await expect(dialog.getByText(m.stolenBody)).toBeVisible();
        await expectFits(page);
        await dialog.getByRole("button", { name: m.issue }).click();
        await expect(dialog.getByText(m.setupCode.warning)).toBeVisible();
        await expect(dialog.getByText(CODE, { exact: true })).toBeVisible();
        await expect(dialog.getByText(fill(m.setupCode.ended, { n: 3 }))).toBeVisible();
        await expectFits(page);
        expect(backend.callsTo("POST /api/v2/user/setup-code")[0].body).toEqual({ userId: 2, revokeNow: true });
        await page.keyboard.press("Escape");
        await expect(dialog, "只能点底部的按钮关").toBeVisible();
        await dialog.getByRole("button", { name: m.setupCode.close }).click();
        await expect(page.getByText(CODE)).toHaveCount(0);
        await row("Night Shift").getByRole("button", { name: m.unlock }).click();
        await expect(page.getByText(m.unlocked)).toBeVisible();
      });

      test("新建用户要先确认是本人：小窗填错说清、确认完接着建，填过的不用重填", async ({ page, app, backend, consoleErrors, t }) => {
        const m = t.ui.members;
        const r = t.ui.account.reauth;
        backend.on("POST /api/v2/user/register", reauth());
        await app.open(paths.settings("members"));
        await page.getByRole("button", { name: m.newUser }).click();
        await page.getByRole("dialog").getByLabel(m.username, { exact: true }).fill("alice");
        await page.getByRole("dialog").getByLabel(m.displayName).fill("Alice");
        await expect(page.getByRole("dialog").getByText(m.noPasswordHint)).toBeVisible();
        await page.getByRole("dialog").getByRole("button", { name: t.ui.common.create }).click();
        const ask = page.getByRole("dialog", { name: r.title });
        await expect(ask.getByText(r.body)).toBeVisible();
        await expectFits(page);
        backend.on("POST /api/v2/auth/session/confirm", wrongPassword(403));
        await ask.getByLabel(r.password).fill("wrong");
        await ask.getByRole("button", { name: r.confirm }).click();
        await expect(ask.getByText(fill(t.ui.account.failures.wrongWithLock, RULES))).toBeVisible();
        backend.on("POST /api/v2/auth/session/confirm", () => {
          backend.on("POST /api/v2/user/register", { message: "ok", data: { userId: 9, setupCode: setupCode() } });
          return { message: "ok", data: sessionOf(ACCOUNTS.admin!) };
        });
        await ask.getByLabel(r.password).fill("the right one");
        await ask.getByRole("button", { name: r.confirm }).click();
        await expect(page.getByRole("dialog", { name: m.setupCode.created })).toBeVisible();
        expect(backend.callsTo("POST /api/v2/user/register").at(-1)?.body).toEqual({ username: "alice", displayName: "Alice", role: 0 });
        await expectFits(page);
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
    await expect(page.locator("input[type=password]")).toHaveCount(0);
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

test.describe("没收到回答", () => {
  test.use({ viewer: "guest" });

  test("设密码交上去、回答丢了：说可能已经设好了；再交一次说码不对时也这样说", async ({ page, app, backend, consoleErrors, t }) => {
    const a = t.ui.account;
    await app.open(`${paths.setPassword()}#code=${CODE}&username=alice`);
    await newPassword(page).fill("a brand new password");
    await newPassword(page, 1).fill("a brand new password");
    const submit = page.getByRole("button", { name: a.setup.submit });
    await page.route("**/api/v2/auth/setup", (route) => route.abort("connectionreset"));
    await submit.click();
    await expect(page.getByText(a.maybeDone)).toBeVisible();
    await page.unroute("**/api/v2/auth/setup");
    backend.on("POST /api/v2/auth/setup", () => new Failure(400, { error: "x", code: "setup_code_invalid" }));
    await submit.click();
    await expect(page.getByText(a.failures.codeInvalid)).toBeVisible();
    await expect(page.getByText(a.maybeDone)).toBeVisible();
    consoleErrors.length = 0;
  });

  test("一上来就是码不对：不说可能已经设好了", async ({ page, app, backend, consoleErrors, t }) => {
    const a = t.ui.account;
    backend.on("POST /api/v2/auth/setup", () => new Failure(400, { error: "x", code: "setup_code_invalid" }));
    await app.open(paths.setPassword());
    await page.getByLabel(a.username, { exact: true }).fill("alice");
    await page.getByLabel(a.setup.code).fill("AAAA-BBBB");
    await newPassword(page).fill("a brand new password");
    await newPassword(page, 1).fill("a brand new password");
    await page.getByRole("button", { name: a.setup.submit }).click();
    await expect(page.getByText(a.failures.codeInvalid)).toBeVisible();
    await expect(page.getByText(a.maybeDone)).toHaveCount(0);
    consoleErrors.length = 0;
  });
});

test("没权限的人看到的成员页是演示数据，跟着新的样子走：按钮锁着", async ({ page, app, backend, t }) => {
  const m = t.ui.members;
  signInAs(backend, "viewer");
  await page.addInitScript((user) => localStorage.setItem("user", JSON.stringify(user)), ACCOUNTS.viewer);
  await app.open(paths.settings("members"));
  const row = page.getByRole("row").filter({ hasText: "New Colleague" });
  await expect(row).toContainText(m.passwordNotSet);
  await expect(row.getByRole("button", { name: m.giveSetupCode })).toHaveCount(0);
  await expect(row).toContainText(m.giveSetupCode);
});

test("几个标签页：一个在确认身份时，另一个的续期排在后面，用的是新的那张", async ({ page, context, app, backend, consoleErrors, t }) => {
  const m = t.ui.members;
  const order: string[] = [];
  backend.on("POST /api/v2/user/setup-code", reauth());
  await app.open(paths.settings("members"));
  const other = await context.newPage();
  await other.goto(paths.home());
  await other.waitForLoadState("networkidle");
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  backend.on("POST /api/v2/auth/session/confirm", async () => {
    order.push("confirm begins");
    await held;
    backend.on("POST /api/v2/user/setup-code", { message: "ok", data: setupCode() });
    order.push("confirm done");
    return { message: "ok", data: sessionOf(ACCOUNTS.admin!) };
  });
  backend.on("POST /api/v2/auth/session/refresh", () => {
    order.push("refresh");
    return { message: "ok", data: sessionOf(ACCOUNTS.admin!) };
  });
  await page.getByRole("row").filter({ hasText: "Ops Lead" }).getByRole("button", { name: m.resetPassword }).click();
  await page.getByRole("dialog").getByRole("button", { name: m.issue }).click();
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
  await expect(page.getByText(m.setupCode.warning)).toBeVisible();
  consoleErrors.length = 0; // 浏览器自己会报那次「要先确认」
});

