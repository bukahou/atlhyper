/**
 * 第一次用外部账号登录要管理员批准：没让进来的人看到的说法与用的是哪个账号；成员页上批准、拒绝、删除与预先批准的邮箱；
 * 有人在等时侧栏与设置导航上的个数。
 */
import type { Page } from "@playwright/test";
import type { components } from "@/types/api.gen";
import { fill } from "@/ui/format/template";
import { paths } from "@/ui/paths";
import { me } from "./data/session";
import { applicant } from "./data/settings";
import { ago, HOUR } from "./data/time";
import { addProbe } from "./support/page-checks";
import { skipRetryWait } from "./support/retry";
import { Broken, Failure } from "./support/routes";
import { expect, test } from "./support/test";
import { signInAs } from "./support/viewer";

type Schemas = components["schemas"];
type Admissions = Schemas["AdmissionsResponse"]["data"];

const APPROVE = "POST /api/v2/user/applicants/approve";
const PREAPPROVE = "POST /api/v2/user/preapproved/add";
const reauth = (over: Partial<Schemas["ReauthFailure"]> = {}) => () => new Failure(403, { error: "confirm first", code: "reauth_required", method: "password", ...over });
const admissions = (over: Partial<Admissions> = {}): Schemas["AdmissionsResponse"] => ({ message: "ok", data: { waiting: [], rejected: [], preapproved: [], maxWaiting: 100, expiresInDays: 30, assignableRoles: [1, 2, 3], defaultRole: 1, ...over } });
const robin = applicant(11, "Robin");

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
      test.use({ language, viewport: { width, height: 900 } });
      test.beforeEach(({ page }) => addProbe(page));

      test.describe("没登录的人", () => {
        test.use({ viewer: "guest" });

        test("申请已提交、还没批准、没有通过：标题不说成没登录上，写明用的是哪个账号；名字与邮箱不在地址里", async ({ page, app, backend, t }) => {
          const c = t.ui.login.callback;
          backend.on("GET /api/v2/auth/refused-account", { message: "ok", data: { name: "Alice", email: "alice.with.a.rather.long.address@example.com", provider: "Google" } });
          for (const reason of ["applied", "awaiting_approval", "rejected"] as const) {
            await app.open(`/auth/callback?case=${reason}#error=${reason}&next=%2Fslo`);
            await expect(page.getByRole("heading", { name: c.titles[reason], exact: true })).toBeVisible();
            await expect(page.getByText(c.errors[reason], { exact: true })).toBeVisible();
            await expect(page.getByText("alice.with.a.rather.long.address@example.com")).toBeVisible();
            await expect(page.getByText("Alice", { exact: true })).toBeVisible();
            expect(page.url()).toBe(`${new URL(page.url()).origin}/auth/callback`);
            await expectFits(page);
          }
          // 等批准的人太多：没有记下申请，也没有哪个账号可写
          const asked = backend.callsTo("GET /api/v2/auth/refused-account").length;
          await app.open("/auth/callback?case=full#error=too_many_applicants");
          await expect(page.getByRole("heading", { name: c.failed, exact: true })).toBeVisible();
          await expect(page.getByText(c.errors.too_many_applicants, { exact: true })).toBeVisible();
          expect(backend.callsTo("GET /api/v2/auth/refused-account")).toHaveLength(asked);
          await expectFits(page);
        });

        test("登录页说清第一次是提交申请", async ({ page, app, t }) => {
          await app.open(paths.login());
          await expect(page.getByText(t.ui.login.firstTime)).toBeVisible();
          await expectFits(page);
        });
      });

      test("成员页：待批准的写清是谁、邮箱验证过没有；批准时选等级", async ({ page, app, backend, t }) => {
        const a = t.ui.members.admissions;
        await app.open(paths.settings("members"));
        const waiting = page.getByRole("list", { name: a.title });
        await expect(waiting.getByRole("listitem").filter({ hasText: "Robin (google)" })).toContainText(fill(a.emailVerified, { upstream: "google" }));
        await expect(waiting.getByRole("listitem").filter({ hasText: "admin (google)" })).toContainText(fill(a.emailUnverified, { upstream: "google" }));
        await expect(waiting.getByText(a.selfNamed)).toHaveCount(2);
        await expect(page.getByRole("table", { name: t.ui.members.users })).not.toContainText("Robin (google)");
        await expectFits(page);

        await waiting.getByRole("listitem").filter({ hasText: "admin (google)" }).getByRole("button", { name: a.approve }).click();
        const dialog = page.getByRole("dialog");
        await expect(dialog).toContainText(fill(a.unverifiedWarning, { upstream: "google" }));
        const level = dialog.getByRole("combobox");
        await expect(level).toHaveValue("1");
        await expect(level.getByRole("option")).toHaveCount(3);
        await expectFits(page);
        await level.selectOption("2");
        backend.on(APPROVE, { message: "ok" });
        backend.on("GET /api/v2/user/applicants", admissions());
        await dialog.getByRole("button", { name: a.approve }).click();
        await expect(page.getByText(a.approved)).toBeVisible();
        expect(backend.callsTo(APPROVE).map((call) => call.body)).toEqual([{ userId: 12, seen: "waiting", role: 2 }]);
        await expect(page.getByText(a.none, { exact: true })).toBeVisible(); // 没有人在等时这一栏还在
      });

      test("预先批准一个邮箱：加不进去的写明为什么；对库里已有的人意味着什么写明白", async ({ page, app, backend, consoleErrors, t }) => {
        const p = t.ui.members.preapproved;
        await app.open(paths.settings("members"));
        const open = page.getByRole("button", { name: p.add });
        await open.click();
        const dialog = page.getByRole("dialog", { name: p.addTitle });
        await dialog.getByRole("button", { name: p.add }).click();
        await expect(dialog).toContainText(p.failures.emailInvalid);
        await dialog.getByLabel(t.ui.members.email).fill("robin@example.com");
        backend.on(PREAPPROVE, () => new Failure(409, { error: "x", code: "preapproval_refused", reason: "member", name: "Robin (google)" }));
        await dialog.getByRole("button", { name: p.add }).click();
        await expect(dialog).toContainText(fill(p.failures.member, { name: "Robin (google)" }));
        await expectFits(page);
        backend.on(PREAPPROVE, { message: "ok", data: { effect: "local_member", name: "robin", outsideAllowList: false } });
        await dialog.getByRole("button", { name: p.add }).click();
        const told = page.getByRole("dialog", { name: p.added });
        await expect(told).toContainText(fill(p.effects.local_member, { name: "robin" }));
        await expectFits(page);
        await told.getByRole("button", { name: t.ui.common.close }).last().click();
        await expect(told).toHaveCount(0);

        // 配置限制了谁能来申请、他不在里面：加上了，说清楚还是进不来；库里有这个人的，两句都说
        for (const [effect, name] of [["newcomer", ""], ["local_member", "robin"]] as const) {
          await open.click();
          await dialog.getByLabel(t.ui.members.email).fill("robin@example.com");
          backend.on(PREAPPROVE, { message: "ok", data: { effect, name, outsideAllowList: true } });
          await dialog.getByRole("button", { name: p.add }).click();
          await expect(told).toContainText(p.outsideAllowList);
          await expect(told.getByText(fill(p.effects[effect], { name }))).toHaveCount(effect === "newcomer" ? 0 : 1);
          await expectFits(page);
          await told.getByRole("button", { name: t.ui.common.close }).last().click();
          await expect(told).toHaveCount(0);
        }

        await open.click();
        await dialog.getByLabel(t.ui.members.email).fill(" New.Person@Example.com ");
        backend.on(PREAPPROVE, { message: "ok", data: { effect: "newcomer", name: "", outsideAllowList: false } });
        await dialog.getByRole("button", { name: p.add }).click();
        await expect(page.getByText(p.added)).toBeVisible();
        await expect(dialog).toHaveCount(0);
        expect(backend.callsTo(PREAPPROVE).at(-1)?.body).toEqual({ email: "New.Person@Example.com", role: 1 });
        consoleErrors.length = 0;
      });
    });
  }
}

test("拒绝、删掉没通过的、把没通过的改成批准、从名单里去掉：各交各的编号", async ({ page, app, backend, t }) => {
  const a = t.ui.members.admissions;
  const p = t.ui.members.preapproved;
  await app.open(paths.settings("members"));
  const dialog = page.getByRole("dialog");
  const press = async (list: string, row: string, button: string, confirm: string) => {
    await page.getByRole("list", { name: list, exact: true }).getByRole("listitem").filter({ hasText: row }).getByRole("button", { name: button }).click();
    await dialog.getByRole("button", { name: confirm, exact: true }).click();
    await expect(dialog).toHaveCount(0);
  };
  backend.on("POST /api/v2/user/applicants/reject", { message: "ok" });
  await press(a.title, "Robin (google)", a.reject, a.reject);
  backend.on("POST /api/v2/user/applicants/delete", { message: "ok" });
  await press(a.rejectedTitle, "Visitor (google)", t.ui.common.delete, t.ui.common.delete);
  backend.on(APPROVE, { message: "ok" });
  await press(a.rejectedTitle, "Visitor (google)", a.approveAfterAll, a.approve);
  backend.on("POST /api/v2/user/preapproved/remove", { message: "ok" });
  await press(p.title, "new.teammate@example.com", p.remove, p.remove);
  expect(backend.calls.filter((c) => c.key.startsWith("POST /api/v2/user/")).map((c) => c.body)).toEqual([{ userId: 11 }, { userId: 9 }, { userId: 9, seen: "rejected", role: 1 }, { email: "new.teammate@example.com" }]);
});

test("批准的时候别人刚处理过：说清楚、关掉弹窗、列表换成新的", async ({ page, app, backend, consoleErrors, t }) => {
  const a = t.ui.members.admissions;
  backend.on("GET /api/v2/user/applicants", admissions({ waiting: [robin] }));
  await app.open(paths.settings("members"));
  await page.getByRole("button", { name: a.approve, exact: true }).click();
  backend.on(APPROVE, () => new Failure(409, { error: "x", code: "applicant_changed" }));
  backend.on("GET /api/v2/user/applicants", admissions({ rejected: [robin] }));
  await page.getByRole("dialog").getByRole("button", { name: a.approve }).click();
  await expect(page.getByText(t.ui.members.preapproved.failures.changed)).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("list", { name: a.rejectedTitle, exact: true })).toContainText("Robin (google)");
  consoleErrors.length = 0;
});

test("有人在等批准：侧栏的设置与成员那一项带个数；没有人在等、管不了成员的不带", async ({ page, app, backend, t }) => {
  const badge = (n: number) => page.getByLabel(fill(t.ui.shell.waitingApplicants, { n }));
  backend.on("GET /api/v2/user/applicants", admissions({ waiting: [robin, applicant(12, "Kim", { appliedAt: ago(HOUR) })] }));
  await app.open(paths.settings("audit"));
  await expect(badge(2)).toHaveCount(2);
  backend.on("GET /api/v2/user/applicants", admissions());
  await app.open(paths.settings("audit"));
  await expect(page.getByRole("heading", { name: t.ui.settings.sections.audit.title }).first()).toBeVisible();
  await expect(page.locator(".side-foot em.wait, .setnav em")).toHaveCount(0);
});

test("待批准的没取到：写没取到、给重试，不说成没有人在等；别的几栏照常", async ({ page, app, backend, consoleErrors, t }) => {
  await skipRetryWait(page);
  backend.on("GET /api/v2/user/applicants", () => new Broken());
  await app.open(paths.settings("members"));
  await expect(page.getByText(t.ui.members.admissions.none, { exact: true })).toHaveCount(0);
  await expect(page.getByRole("table", { name: t.ui.members.users })).toBeVisible();
  backend.on("GET /api/v2/user/applicants", admissions({ waiting: [robin] }));
  await page.getByRole("button", { name: t.ui.common.retry, exact: true }).click();
  await expect(page.getByText("Robin (google)")).toBeVisible();
  consoleErrors.length = 0;
});

for (const language of ["zh", "ja", "en"] as const) {
  test.describe(`${language} · 审计页`, () => {
    test.use({ language });

    test("申请写得清是谁；没登录的人被拒的写操作合起来的一条写着多少次、哪段时间", async ({ page, app, t }) => {
      const a = t.ui.audit;
      await app.open(paths.settings("audit"));
      const applied = page.getByRole("button").filter({ hasText: fill(a.what, { action: a.actions.apply, resource: a.resources.application }) });
      await expect(applied).toContainText("Robin (google)");
      const folded = page.getByRole("button").filter({ hasText: fill(a.folded, { n: 214 }) });
      await expect(folded).toContainText(a.nobody);
      await folded.click();
      await expect(page.locator(".auditd")).toContainText(a.detail.foldedSpan);
      await expect(page.locator(".auditd")).toContainText(t.ui.states.viewErrors.login_required);
      await expect(page.locator(".auditd")).not.toContainText(a.detail.request);
    });
  });
}

test.describe("管不了成员的", () => {
  test.use({ viewer: "operator" });

  test("不问有没有人在等，侧栏没有个数；成员页是演示数据，按不动", async ({ page, app, backend, t }) => {
    await app.open(paths.settings("members"));
    await expect(page.getByText(t.ui.members.admissions.title, { exact: true })).toBeVisible();
    await expect(page.getByText("Robin Demo (google)")).toBeVisible();
    await expect(page.locator(".side-foot em.wait, .setnav em")).toHaveCount(0);
    expect(backend.callsTo("GET /api/v2/user/applicants")).toHaveLength(0);
  });
});

test("批准成管理员：先确认是本人，用外部账号登录的去那边再登录一次，回来选好的等级还在", async ({ page, app, backend, consoleErrors, t }) => {
  const a = t.ui.members.admissions;
  const r = t.ui.account.reauth;
  const dana: Schemas["AuthMeUser"] = { id: 4, name: "Dana (google)", username: "", displayName: "Dana", email: "dana@example.com", role: 3, kind: "social", upstream: "google" };
  signInAs(backend, "admin");
  backend.on("GET /api/v2/auth/me", me(dana));
  backend.on("POST /api/v2/auth/session/refresh", { message: "ok", data: { accessToken: "placeholder-access-token", expiresIn: 900, user: dana } });
  await page.addInitScript((user) => localStorage.setItem("user", JSON.stringify(user)), dana);
  await page.route("**/api/v2/auth/federation/**", (route) => route.fulfill({ status: 302, headers: { Location: `/auth/callback#ok=1&next=${encodeURIComponent(paths.settings("members"))}` } }));
  backend.on(APPROVE, reauth({ method: "external", provider: "google" }));
  await app.open(paths.settings("members"));
  await page.getByRole("listitem").filter({ hasText: "Robin (google)" }).getByRole("button", { name: a.approve }).click();
  const dialog = page.getByRole("dialog", { name: fill(a.approveTitle, { name: "Robin (google)" }) });
  await dialog.getByRole("combobox").selectOption("3");
  await dialog.getByRole("button", { name: a.approve }).click();
  await page.getByRole("dialog", { name: r.title }).getByRole("button", { name: fill(r.goExternal, { name: "Google" }) }).click();
  await expect(dialog.getByRole("combobox")).toHaveValue("3");
  backend.on(APPROVE, { message: "ok" });
  await dialog.getByRole("button", { name: a.approve }).click();
  await expect(page.getByText(a.approved)).toBeVisible();
  expect(backend.callsTo(APPROVE).at(-1)?.body).toEqual({ userId: 11, seen: "waiting", role: 3 });
  consoleErrors.length = 0;
});
