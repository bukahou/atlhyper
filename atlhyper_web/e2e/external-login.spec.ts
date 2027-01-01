/**
 * 用外部账号登录：按钮与它暂时用不了的样子、开着几家、该回那边确认一次的说清用哪一家、没登录上的每一种说法与接下来怎么办、已登录的人不再看到登录表单。
 */
import { knowsAccount, type ExternalLoginFailure } from "@/lib/login/auth-callback";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { me } from "./data/session";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

const google = (available: boolean) => ({ message: "ok", data: [{ id: "google", displayName: "Google", available }] });

const button = (id: string, displayName: string, available = true) => ({ id, displayName, available });
const several = { message: "ok", data: [button("google", "Google"), button("corp", "Example Corporation", false), button("idp", "Example ID")] };

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewer: "guest", viewport: { width, height: 900 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("登录页：能用时点得动，连不上时留着、写明原因", async ({ page, app, backend, t }) => {
        const l = t.ui.login;
        const button = page.getByRole("button", { name: fill(l.continueWith, { name: "Google" }), exact: true });
        await app.open(paths.login());
        await expect(button).toBeEnabled();
        await expectFits(page);
        backend.on("GET /api/v2/auth/providers", google(false));
        await app.open(paths.login());
        await expect(button).toBeDisabled();
        await expect(page.getByText(fill(l.unavailable, { name: "Google" }))).toBeVisible();
        await expectFits(page);
      });

      test("开着几家：按配置的次序各一个按钮，连不上的那一家写明，别的照常点得动", async ({ page, app, backend, t }) => {
        const l = t.ui.login;
        backend.on("GET /api/v2/auth/providers", several);
        await app.open(paths.login());
        const names = several.data.map((p) => fill(l.continueWith, { name: p.displayName }));
        await expect(page.locator("main button.btn").filter({ hasText: /Google|Example/ })).toHaveText(names);
        for (const [i, p] of several.data.entries()) await expect(page.getByRole("button", { name: names[i], exact: true })).toBeEnabled({ enabled: p.available });
        await expect(page.getByText(fill(l.unavailable, { name: "Example Corporation" }))).toBeVisible();
        await expectFits(page);
      });

      for (const [label, provider] of [["那一家还开着", "idp"], ["那一家已经不在了", ""]] as const) {
        test.describe("该回那边确认一次了", () => {
          test.use({ viewer: "viewer" });
          test(`${label}：直接去登录页说清楚，不说成登录过期；按钮带着原来的页面`, async ({ page, app, backend, consoleErrors, t }) => {
            const l = t.ui.login;
            backend.on("GET /api/v2/auth/providers", several);
            signInAs(backend, "guest");
            backend.on("POST /api/v2/auth/session/refresh", () => new Failure(401, { error: "x", code: "session_expired", signInAgain: { provider } }));
            await app.open("/slo?tab=domains");
            await expect(page).toHaveURL(paths.login("/slo?tab=domains"));
            await expect(page.getByText(provider ? fill(l.signInAgain, { name: "Example ID" }) : l.signInAgainOtherWay)).toBeVisible();
            await expect(page.getByText(t.ui.common.sessionExpired)).toHaveCount(0);
            await app.settled();
            await expectFits(page);
            let asked = "";
            await page.route("**/api/v2/auth/federation/**", (route) => {
              asked = new URL(route.request().url()).pathname + new URL(route.request().url()).search;
              return route.fulfill({ contentType: "text/html", body: "<h1>upstream</h1>" });
            });
            await page.getByRole("button", { name: fill(l.continueWith, { name: "Example ID" }) }).click();
            await expect(page.getByRole("heading", { name: "upstream" })).toBeVisible();
            expect(asked).toBe("/api/v2/auth/federation/idp/start?next=%2Fslo%3Ftab%3Ddomains");
            consoleErrors.length = 0; // 浏览器自己会报续期被拒的那一次
          });
        });
      }

      test("没登录上：每种原因各有说法；名单不放的几种写明用的是哪个账号，名字与邮箱不在地址里", async ({ page, app, backend, t }) => {
        const c = t.ui.login.callback;
        backend.on("GET /api/v2/auth/providers", several);
        for (const [reason, text] of Object.entries(c.errors) as [ExternalLoginFailure, string][]) {
          const listRefused = knowsAccount(reason);
          backend.on("GET /api/v2/auth/refused-account", { message: "ok", data: listRefused ? { name: "Alice", email: "alice.with.a.rather.long.address@example.com", provider: "Google" } : null });
          // 只有片段不同的地址不会重新加载，所以带上一个各不相同的参数
          await app.open(`/auth/callback?case=${reason}#error=${reason}&next=%2Fslo${reason === "registered_with_external" ? "&registeredWith=idp" : ""}`);
          await expect(page.getByRole("heading", { name: c.failed, exact: true }), reason).toBeVisible();
          await expect(page.getByText(fill(text, { account: fill(c.account.named, { name: "Google" }), registered: fill(c.registeredAccount.named, { name: "Example ID" }) }), { exact: true }), reason).toBeVisible();
          await expect(page.getByText("alice.with.a.rather.long.address@example.com"), reason).toHaveCount(listRefused ? 1 : 0);
          expect(page.url(), "读完就从地址栏去掉").not.toMatch(/#|alice/);
          await expectFits(page);
          if (reason === "registered_with_external") continue; // 直接给那一家的按钮，另一条用例点它
          const again = reason === "registered_with_password" ? c.withPassword : listRefused ? c.otherAccount : c.tryAgain;
          await expect(page.getByRole("link", { name: again, exact: true }), reason).toHaveAttribute("href", paths.login("/slo"));
        }
      });
    });
  }
}

test.describe("这个邮箱当时用另一家注册的", () => {
  test.use({ viewer: "guest" });
  const refusedBy = (provider: string) => ({ message: "ok", data: { name: "Alice", email: "alice@example.com", provider } });

  test("直接给那一家的按钮，带着原来要去的页面", async ({ page, app, backend, t }) => {
    backend.on("GET /api/v2/auth/providers", several);
    backend.on("GET /api/v2/auth/refused-account", refusedBy("Google"));
    let asked = "";
    await page.route("**/api/v2/auth/federation/**", (route) => {
      asked = new URL(route.request().url()).pathname + new URL(route.request().url()).search;
      return route.fulfill({ contentType: "text/html", body: "<h1>upstream</h1>" });
    });
    await app.open("/auth/callback#error=registered_with_external&registeredWith=idp&next=%2Fslo");
    await page.getByRole("button", { name: fill(t.ui.login.continueWith, { name: "Example ID" }) }).click();
    await expect(page.getByRole("heading", { name: "upstream" })).toBeVisible();
    expect(asked).toBe("/api/v2/auth/federation/idp/start?next=%2Fslo");
  });

  test("就是这一家的另一个账号：说清是另一个", async ({ page, app, backend, t }) => {
    backend.on("GET /api/v2/auth/refused-account", refusedBy("Google"));
    await app.open("/auth/callback#error=registered_with_external&registeredWith=google");
    await expect(page.getByText(fill(t.ui.login.callback.registeredWithAnother, { provider: "Google" }))).toBeVisible();
  });

  test("那一家现在没开着：写它的代号，给登录页的入口；没取到用的是哪个账号也说得通", async ({ page, app, t }) => {
    const c = t.ui.login.callback;
    await app.open("/auth/callback#error=registered_with_external&registeredWith=corp");
    await expect(page.getByText(fill(c.errors.registered_with_external, { registered: fill(c.registeredAccount.named, { name: "corp" }), account: c.account.any }))).toBeVisible();
    await expect(page.getByRole("link", { name: c.otherAccount })).toHaveAttribute("href", paths.login("/"));
    await expect(page.getByText(c.whichAccount)).toHaveCount(0);
  });
});

for (const [language, sentence] of [["zh", "你的外部账号换了邮箱，"], ["ja", "外部アカウントのメールが変わり、"], ["en", "Your external account has a new email,"]] as const) {
  test.describe(`${language}：没取到用的是哪一家`, () => {
    test.use({ viewer: "guest", language });
    test("那一句照样读得通", async ({ page, app }) => {
      await app.open("/auth/callback#error=email_changed");
      await expect(page.getByText(sentence)).toBeVisible();
    });
  });
}

test.describe("没登录的人", () => {
  test.use({ viewer: "guest" });

  test("点按钮：整页去出发的地址，带着登录之后要回到的页面", async ({ page, app, t }) => {
    let asked = "";
    await page.route("**/api/v2/auth/federation/**", (route) => {
      asked = new URL(route.request().url()).pathname + new URL(route.request().url()).search;
      return route.fulfill({ contentType: "text/html", body: "<h1>upstream</h1>" });
    });
    await app.open(paths.login("/slo?tab=domains"));
    await page.getByRole("button", { name: fill(t.ui.login.continueWith, { name: "Google" }) }).click();
    await expect(page.getByRole("heading", { name: "upstream" })).toBeVisible();
    expect(asked).toBe("/api/v2/auth/federation/google/start?next=%2Fslo%3Ftab%3Ddomains");
  });

  test("那边恢复之后，不刷新页面按钮自己又能点", async ({ page, app, backend, t }) => {
    test.slow(); // 真的等一次轮询
    backend.on("GET /api/v2/auth/providers", google(false));
    await app.open(paths.login());
    const button = page.getByRole("button", { name: fill(t.ui.login.continueWith, { name: "Google" }) });
    await expect(button).toBeDisabled();
    backend.on("GET /api/v2/auth/providers", google(true));
    await expect(button).toBeEnabled({ timeout: 15_000 });
  });

  test("从外部登录回来又按后退：浏览器整页恢复的登录页跟上，不再是登录表单", async ({ page, app, backend, t }) => {
    const l = t.ui.login;
    await app.open(paths.login("/slo"));
    await expect(page.getByLabel(l.password)).toBeVisible();
    // 离开这一页之后登录过：Cookie 与 localStorage 里都有了，而这一页的脚本停在离开时的样子
    signInAs(backend, "viewer");
    backend.on("GET /api/v2/auth/me", me(ACCOUNTS.viewer));
    await page.evaluate((user) => {
      localStorage.setItem("user", JSON.stringify(user));
      window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }));
    }, ACCOUNTS.viewer);
    await expect(page.getByLabel(l.password)).toBeHidden();
    await expect(page.getByText(fill(l.signedIn, { name: "Carol" }))).toBeVisible();
    await expect(page.getByRole("link", { name: l.goOn })).toHaveAttribute("href", "/slo");
  });
});

test("已登录的人打开登录页：没有表单与按钮，只说登录成了谁", async ({ page, app, t }) => {
  const l = t.ui.login;
  await app.open(paths.login());
  await expect(page.getByText(fill(l.signedIn, { name: "Admin" }))).toBeVisible();
  await expect(page.getByLabel(l.password)).toHaveCount(0);
  await expect(page.getByRole("button", { name: fill(l.continueWith, { name: "Google" }) })).toHaveCount(0);
});
