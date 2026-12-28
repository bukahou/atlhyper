/**
 * 外部程序（Claude 这类）连上来的几处页面：允许页，我的账号里「已连接的程序」与「用 Claude 连接」，改密码、设密码、重置时没断干净的说法，
 * 成员页服务账号那一块的地址。
 */
import type { Page } from "@playwright/test";
import type { components } from "@/types/api.gen";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { connectPrompt, sessionData } from "./data/session";
import { ago, HOUR } from "./data/time";
import { addProbe } from "./support/page-checks";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS } from "./support/viewer";

type Schemas = components["schemas"];

const REQUEST = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
const here = paths.connect(REQUEST);
/** 程序的回调地址，在别的网站上（测试里不连外网，由浏览器这边答） */
const CALLBACK = "https://client.example.com/callback";
const answerCallback = (page: Page) => page.route(`${CALLBACK}*`, (route) => route.fulfill({ contentType: "text/plain", body: "back in the program" }));
const refuse = (status: number, code: Schemas["ViewErrorCode"]) => () => new Failure(status, { error: "x", code });
const ownPrograms = sessionData["GET /api/v2/auth/account/programs"];

/** 横着不滚、没有字被切掉、不互相盖住 */
async function expectFits(page: Page) {
  const layout = await page.evaluate(() => {
    const p = window.pageProbe;
    return { sideways: p.sideways(), cut: p.cut(), spilling: p.spilling(), overlapping: p.overlapping() };
  });
  expect.soft(layout, "放得下").toEqual({ sideways: [], cut: [], spilling: [], overlapping: [] });
}

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 1000 } });
      test.beforeEach(({ page }) => addProbe(page));
      test.beforeEach(({ page }) => answerCallback(page));

      test("允许页：写清哪个程序、哪个账号、能看什么、不能做什么、回到哪里；点允许就回到程序", async ({ page, app, backend, t }) => {
        const c = t.ui.programs.connect;
        await app.open(here);
        await expect(page.locator(".connect .asker")).toHaveText("claude.ai");
        await expect(page.getByText(fill(t.ui.programs.claimed, { name: "Claude" }))).toBeVisible();
        await expect(page.getByText(`3 · ${t.ui.levels.names[3]}`)).toBeVisible();
        for (const kind of connectPrompt.canSee) await expect(page.getByText(c.kinds[kind], { exact: true })).toBeVisible();
        await expect(page.getByText(c.kinds.commits, { exact: true }), "看不到的不写").toHaveCount(0);
        await expect(page.getByText(c.cannotBody)).toBeVisible();
        await expect(page.locator(".connect dd.mono")).toHaveText(connectPrompt.returnsTo);
        await expect(page.getByText(c.onlyIfYou)).toBeVisible();
        await expectFits(page);
        backend.on("POST /api/v2/auth/connect/allow", { message: "ok", data: { redirectUrl: `${CALLBACK}?code=placeholder` } });
        await page.getByRole("button", { name: c.allow, exact: true }).click();
        await page.waitForURL(`${CALLBACK}?code=placeholder`);
        expect(backend.callsTo("POST /api/v2/auth/connect/request")[0]?.body).toEqual({ request: REQUEST });
        expect(backend.callsTo("POST /api/v2/auth/connect/allow").map((x) => x.body)).toEqual([{ ticket: connectPrompt.ticket, accountId: connectPrompt.account.id }]);
      });

      test("结果送去本机的程序：写明；点拒绝也回到程序", async ({ page, app, backend, t }) => {
        const c = t.ui.programs.connect;
        backend.on("POST /api/v2/auth/connect/request", { message: "ok", data: { prompt: { ...connectPrompt, returnsTo: "localhost:53682", returnsToThisComputer: true } } });
        await app.open(here);
        await expect(page.getByText(fill(c.thisComputer, { host: "localhost:53682" }))).toBeVisible();
        await expect(page.getByText(c.onlyIfYou)).toBeVisible();
        await expectFits(page);
        backend.on("POST /api/v2/auth/connect/deny", { message: "ok", data: { redirectUrl: `${CALLBACK}?error=access_denied` } });
        await page.getByRole("button", { name: c.deny, exact: true }).click();
        await page.waitForURL(`${CALLBACK}?error=access_denied`);
        expect(backend.callsTo("POST /api/v2/auth/connect/allow")).toHaveLength(0);
      });

      test("停太久、换了账号：重新问一遍并说明为什么；没收到回答能再点；过期了说回到程序里重来", async ({ page, app, backend, consoleErrors, t }) => {
        const c = t.ui.programs.connect;
        await app.open(here);
        const allow = page.getByRole("button", { name: c.allow, exact: true });
        for (const [code, text, name] of [["connect_prompt_changed", c.failures.stale, "Admin"], ["connect_account_changed", c.failures.accountChanged, "Bob"]] as const) {
          backend.on("POST /api/v2/auth/connect/allow", refuse(409, code));
          backend.on("POST /api/v2/auth/connect/request", { message: "ok", data: { prompt: { ...connectPrompt, ticket: `ticket-for-${name}-${code}`, account: { ...connectPrompt.account, name } } } });
          await allow.click();
          await expect(page.getByText(text)).toBeVisible();
          await expect(page.locator(".connect dd b")).toHaveText(name);
          await expect(allow).toBeEnabled();
        }
        await expectFits(page);
        backend.on("POST /api/v2/auth/connect/allow", refuse(503, "internal"));
        await allow.click();
        await expect(page.getByText(c.failures.unknown)).toBeVisible();
        expect(backend.callsTo("POST /api/v2/auth/connect/allow").at(-1)?.body).toMatchObject({ ticket: "ticket-for-Bob-connect_account_changed" });
        backend.on("POST /api/v2/auth/connect/allow", refuse(410, "connect_expired"));
        await allow.click();
        await expect(page.getByText(c.failures.expired)).toBeVisible();
        await expect(allow, "过期了再点也没用").toBeDisabled();
        consoleErrors.length = 0;
      });

      test("走不下去：每种原因各有说法", async ({ page, app, backend, consoleErrors, t }) => {
        const c = t.ui.programs.connect;
        for (const [status, code, text, again] of [
          [410, "connect_expired", c.failures.expired, false],
          [400, "connect_invalid", c.failures.invalid, false],
          [404, "not_found", c.failures.off, false],
          [503, "connect_program_unavailable", c.failures.programUnavailable, true],
        ] as const) {
          backend.on("POST /api/v2/auth/connect/request", refuse(status, code));
          await app.open(here);
          await expect(page.getByText(text)).toBeVisible();
          await expect(page.getByRole("button", { name: c.retry })).toHaveCount(again ? 1 : 0);
          await expectFits(page);
        }
        for (const [address, text] of [[`${paths.connect()}?failed=invalid_request`, c.failures.invalid], [`${paths.connect()}?failed=program_unavailable`, c.failures.programUnavailable], [paths.connect(), c.failures.expired]] as const) {
          await app.open(address);
          await expect(page.getByText(text)).toBeVisible();
        }
        consoleErrors.length = 0;
      });

      test("我的账号：列出程序、断开；没断干净时那一行留在原处，再断开一次", async ({ page, app, backend, consoleErrors, t }) => {
        const p = t.ui.programs;
        await app.open(paths.account());
        const rows = page.locator(".program");
        await expect(rows).toHaveCount(2);
        await expect(rows.first()).toContainText("claude.ai");
        await expect(rows.nth(1)).toContainText(p.list.neverUsed);
        await expect(page.getByText(p.list.aside)).toBeVisible();
        for (const step of [...p.how.webSteps, p.how.codeSteps[1], p.how.others]) await expect(page.getByText(step!)).toBeVisible();
        await expect(page.getByText("claude mcp add --transport http atlhyper https://atlhyper.example.com/mcp")).toBeVisible();
        await expectFits(page);

        backend.on("POST /api/v2/auth/account/programs/disconnect", refuse(503, "programs_kept"));
        backend.on("GET /api/v2/auth/account/programs", { ...ownPrograms, data: { ...ownPrograms.data, programs: ownPrograms.data.programs.slice(1) } });
        await rows.first().getByRole("button", { name: p.list.disconnect }).click();
        const kept = rows.filter({ hasText: "claude.ai" });
        await expect(kept.getByText(p.list.kept)).toBeVisible();
        await expect(rows).toHaveCount(2);
        await expectFits(page);
        backend.on("POST /api/v2/auth/account/programs/disconnect", { message: "ok" });
        await kept.getByRole("button", { name: p.list.again }).click();
        await expect(page.getByText(p.list.disconnected)).toBeVisible();
        await expect(rows).toHaveCount(1);
        expect(backend.callsTo("POST /api/v2/auth/account/programs/disconnect").map((x) => x.body)).toEqual([{ programId: "https://claude.ai/oauth/web" }, { programId: "https://claude.ai/oauth/web" }]);
        consoleErrors.length = 0;
      });

      test("没打开 MCP 入口：我的账号与成员页都照实说；打开时成员页写着令牌用在哪个地址", async ({ page, app, backend, t }) => {
        const p = t.ui.programs;
        await app.open(paths.settings("members"));
        await expect(page.getByText(fill(p.serviceAccounts.endpoint, { url: "https://atlhyper.example.com/mcp" }))).toBeVisible();
        await expectFits(page);
        backend.on("GET /api/v2/auth/account/programs", { message: "ok", data: { enabled: false, endpoint: "", programs: [] } });
        await app.open(paths.account());
        await expect(page.getByText(p.how.off)).toBeVisible();
        await expect(page.getByText(p.list.empty)).toBeVisible();
        await expectFits(page);
        await app.open(paths.settings("members"));
        await expect(page.getByText(p.serviceAccounts.off)).toBeVisible();
      });
    });
  }
}

test("允许页不许被嵌进别的网站；提交之后要跳去程序的网站，所以不限制 form-action", async ({ page, app }) => {
  await app.open(here);
  const headers = (await page.request.get(here)).headers();
  expect(headers["content-security-policy"]).toContain("frame-ancestors 'none'");
  expect(headers["content-security-policy"]).not.toContain("form-action");
  expect(headers["x-frame-options"]).toBe("DENY");
});

test("没登录：先去登录，登录完回到允许页接着走", async ({ page, app, backend, t }) => {
  backend.on("POST /api/v2/auth/connect/request", { message: "ok", data: { prompt: connectPrompt } });
  await page.addInitScript(() => localStorage.clear());
  backend.on("GET /api/v2/auth/me", { message: "ok", data: { user: null, level: 0, permissions: [] } });
  backend.on("POST /api/v2/auth/session/refresh", refuse(401, "session_expired"));
  await app.open(here);
  await expect(page).toHaveURL(paths.login(here));
  // 外部账号的按钮带着同一个地址出发
  await expect(page.getByRole("button", { name: fill(t.ui.login.continueWith, { name: "Google" }) })).toBeVisible();
  await page.getByLabel(t.ui.login.username).fill("alice");
  await page.getByLabel(t.ui.login.password).fill("placeholder-password");
  const user = ACCOUNTS.viewer!;
  backend.on("POST /api/v2/user/login", { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user } });
  backend.on("GET /api/v2/auth/me", { message: "ok", data: { user, level: 1, permissions: [] } });
  await page.getByRole("button", { name: t.ui.login.submit, exact: true }).click();
  await expect(page).toHaveURL(here);
  await expect(page.locator(".connect .asker")).toHaveText("claude.ai");
});

test("换一个账号：退出现在的登录，去登录页，带着这次连接", async ({ page, app, backend, t }) => {
  await app.open(here);
  backend.on("POST /api/v2/auth/session/logout", { message: "ok" });
  await page.getByRole("button", { name: t.ui.programs.connect.switchAccount }).click();
  await expect(page).toHaveURL(paths.login(here));
  expect(backend.callsTo("POST /api/v2/auth/session/logout")).toHaveLength(1);
});

test("没有要问的（请求已经走不下去）：直接回到程序，由它说明", async ({ page, app, backend }) => {
  await answerCallback(page);
  backend.on("POST /api/v2/auth/connect/request", { message: "ok", data: { redirectUrl: `${CALLBACK}?code=again` } });
  await app.open(here).catch(() => {}); // 打开就跳走了
  await page.waitForURL(`${CALLBACK}?code=again`);
});

test("改密码时程序没断干净：照实说，再断开一次", async ({ page, app, backend, consoleErrors, t }) => {
  const a = t.ui.account;
  const p = t.ui.programs.afterPassword;
  await app.open(paths.account());
  backend.on("POST /api/v2/auth/account/password", { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: ACCOUNTS.admin! }, endedSessions: 0, sessionsKept: false, programsKept: true });
  await page.getByLabel(a.current).fill("the current one");
  await page.locator('input[autocomplete="new-password"]').nth(0).fill("a brand new password");
  await page.locator('input[autocomplete="new-password"]').nth(1).fill("a brand new password");
  await page.getByRole("button", { name: a.change, exact: true }).click();
  await expect(page.getByText(a.changed)).toBeVisible();
  await expect(page.getByText(p.kept)).toBeVisible();
  backend.on("POST /api/v2/auth/account/programs/disconnect-all", refuse(503, "programs_kept"));
  await page.getByRole("button", { name: p.disconnectAll }).click();
  await expect(page.getByText(p.stillKept)).toBeVisible();
  backend.on("POST /api/v2/auth/account/programs/disconnect-all", { message: "ok" });
  await page.getByRole("button", { name: p.disconnectAll }).click();
  await expect(page.getByText(p.done)).toBeVisible();
  consoleErrors.length = 0;
});

test("凭设定码设密码时程序没断干净：留在这一页说，断开了再走", async ({ page, app, backend, t }) => {
  const s = t.ui.account.setup;
  await app.open(`${paths.setPassword()}#code=7K2M-9QXD&username=alice`);
  await page.locator('input[autocomplete="new-password"]').nth(0).fill("a brand new password");
  await page.locator('input[autocomplete="new-password"]').nth(1).fill("a brand new password");
  backend.on("POST /api/v2/auth/setup", { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: ACCOUNTS.admin! }, endedSessions: 0, sessionsKept: false, programsKept: true });
  backend.on("POST /api/v2/auth/account/programs/disconnect-all", { message: "ok" });
  await page.getByRole("button", { name: s.submit }).click();
  await expect(page.getByText(t.ui.programs.afterPassword.kept)).toBeVisible();
  await page.getByRole("button", { name: t.ui.programs.afterPassword.disconnectAll }).click();
  await expect(page.getByText(t.ui.programs.afterPassword.done)).toBeVisible();
  await page.getByRole("link", { name: t.ui.login.callback.backHome }).click();
  await expect(page).toHaveURL(paths.home());
});

test("成员页：停用、按被盗重置时程序没断干净，都照实说", async ({ page, app, backend, consoleErrors, t }) => {
  const m = t.ui.members;
  await app.open(paths.settings("members"));
  const code: Schemas["SetupCode"] = { username: "alice", code: "7K2M-9QXD", link: "/set-password#code=7K2M-9QXD&username=alice", expiresAt: ago(-24 * HOUR), endedSessions: 1, sessionsKept: false, programsKept: true };
  backend.on("POST /api/v2/user/setup-code", { message: "ok", data: code });
  await page.getByRole("button", { name: m.resetPassword }).first().click();
  await page.getByText(m.stolen, { exact: true }).click();
  await page.getByRole("dialog").getByRole("button").last().click();
  await expect(page.getByText(m.setupCode.programsKept)).toBeVisible();
  await page.getByRole("button", { name: m.setupCode.close }).click();
  backend.on("POST /api/v2/user/update-status", refuse(503, "programs_kept"));
  await page.getByRole("switch").and(page.locator(":enabled")).first().click();
  await expect(page.getByText(m.failures.programsKept)).toBeVisible();
  consoleErrors.length = 0;
});
