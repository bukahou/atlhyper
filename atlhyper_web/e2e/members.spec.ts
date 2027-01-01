/**
 * 成员名单：一行一个人，写着怎么登录、注册了没有；能做的照后端给的画；加成员、改邮箱、让他重新注册、给注册链接、解开锁定、删除。
 */
import type { Locator, Page } from "@playwright/test";
import type { getTranslations } from "@/i18n";
import { fill } from "@/lib/format/template";
import { shortDate, shortDateTime } from "@/lib/format/time";
import { paths } from "@/lib/paths";
import { accountRules } from "./data/session";
import { member, memberList, members } from "./data/settings";
import { ago, DAY, HOUR, NOW } from "./data/time";
import { expectFits } from "./support/fits";
import { addProbe } from "./support/page-checks";
import { Failure, type Schemas } from "./support/routes";
import { expect, test } from "./support/test";
import { ACCOUNTS, signInAs } from "./support/viewer";

type Texts = ReturnType<typeof getTranslations>;

const LIST = "GET /api/v2/user/list";
const ADD = "POST /api/v2/user/add";
const CHANGE_EMAIL = "POST /api/v2/user/change-email";
const LINK = "POST /api/v2/user/setup-code";
const CODE = "7K2M-9QXD-4WTR-B8NP";

const now = new Date(NOW);

const row = (page: Page, t: Texts, name: string) => page.getByRole("table", { name: t.ui.members.members }).getByRole("row").filter({ hasText: name });
const openMenu = (page: Page, t: Texts, name: string) => page.getByRole("button", { name: fill(t.ui.members.menu.open, { name }), exact: true }).click();
/** 「⋯」里的一项 */
const choose = async (page: Page, t: Texts, name: string, action: keyof Texts["ui"]["members"]["menu"]) => {
  await openMenu(page, t, name);
  await page.locator(".pop.menu").getByRole("button", { name: t.ui.members.menu[action], exact: true }).click();
};
const added = (results: [string, Schemas["AddMembersResponse"]["data"][number]["result"]][]): Schemas["AddMembersResponse"] => ({ message: "ok", data: results.map(([email, result]) => ({ email, result })) });

/** 登录方式那一格最多四行：账号密码、账号名、改密码凭什么、锁到什么时候。每行都放得下，不折成两行 */
for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1400, 1568]) {
    test.describe(`${language} · ${width} 宽 · 登录方式那一格`, () => {
      test.use({ language, viewport: { width, height: 1000 } });
      test("每一行都不折", async ({ page, app, backend, t }) => {
        const m = t.ui.members;
        backend.on(LIST, memberList([
          member(1, "Admin", "admin@example.com", 3, "self", { username: "admin" }),
          member(2, "Erin L", "", 2, "member", { username: "erin" }),
          member(3, "Old Ops", "n/a", 2, "member", { username: "old-ops", signInIssue: "email_unconfirmed" }),
        ]));
        await app.open(paths.settings("members"));
        for (const [name, note] of [["Erin L", m.noCodeByMail], ["Old Ops", m.emailUnconfirmed]] as const) {
          const cell = row(page, t, name).locator(".two").filter({ hasText: note });
          await expect(cell).toBeVisible();
          const lines = await cell.locator(":scope > *").evaluateAll((items) => items.map((x) => ({ text: x.textContent, high: x.getBoundingClientRect().height, line: parseFloat(getComputedStyle(x).lineHeight), cut: x.scrollWidth > x.clientWidth + 1 })));
          for (const x of lines) expect(x.high < 1.6 * x.line && !x.cut, `${x.text}：高 ${x.high}，一行 ${x.line}，截断 ${x.cut}`).toBe(true);
        }
      });
    });
  }
}

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1440, 400]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 1000 } });
      test.beforeEach(({ page }) => addProbe(page));

      test("一行一个人：怎么登录、什么时候注册的、还没注册的是谁加的；锁着的、只能凭旧密码改密码的写出来", async ({ page, app, t }) => {
        const m = t.ui.members;
        await app.open(paths.settings("members"));
        const day = (iso: string) => shortDate(iso, now);
        await expect(row(page, t, "Admin").first()).toContainText(fill(m.you, { name: "Admin" }));
        await expect(row(page, t, "Ops Lead")).toContainText(m.loginEmail);
        await expect(row(page, t, "Ops Lead")).toContainText(fill(m.registeredOn, { date: day(ago(80 * DAY)) }));
        await expect(row(page, t, "SRE Viewer")).toContainText("Google");
        await expect(row(page, t, "SRE Viewer"), "旁边写着哪一家，名字后面不再带").not.toContainText("(google)");
        await expect(row(page, t, "new.colleague@example.com")).toContainText(m.notRegistered);
        await expect(row(page, t, "new.colleague@example.com")).toContainText(fill(m.addedBy, { who: "Admin", date: day(ago(2 * HOUR)) }));
        await expect(row(page, t, "Night Shift")).toContainText(fill(m.lockedUntil, { time: shortDateTime(ago(-25 * 60), now) }));
        for (const text of [m.noEmail, m.loginUsername, m.noCodeByMail]) await expect(row(page, t, "fallback")).toContainText(text);
        await expectFits(page);
      });

      test("用账号名登录的写出账号名；以前填的邮箱还没确认过的，照原样写着、写明还没确认；用外部账号而进不来的写明为什么", async ({ page, app, backend, t }) => {
        const m = t.ui.members;
        backend.on(LIST, memberList([
          member(1, "Admin", "admin@example.com", 3, "self", { username: "admin" }),
          member(2, "Erin L", "", 2, "member", { username: "erin" }),
          member(3, "Old Ops", "n/a", 2, "member", { username: "old-ops", signInIssue: "email_unconfirmed" }),
          member(4, "Riley (google)", "riley@example.com", 1, "external", { displayName: "Riley", kind: "social", upstream: "google", signInIssue: "email_changed" }),
          member(5, "Left Behind (corp)", "left.behind@example.com", 1, "external", { displayName: "Left Behind", kind: "social", upstream: "corp", signInIssue: "provider_removed" }),
        ]));
        await app.open(paths.settings("members"));
        for (const text of [m.noEmail, m.loginUsername, fill(m.usernameIs, { name: "erin" })]) await expect(row(page, t, "Erin L")).toContainText(text);
        for (const text of ["n/a", m.loginUsername, fill(m.usernameIs, { name: "old-ops" }), m.emailUnconfirmed]) await expect(row(page, t, "Old Ops")).toContainText(text);
        await expect(row(page, t, "Old Ops")).not.toContainText(m.noCodeByMail);
        await expect(row(page, t, "Riley")).toContainText(fill(m.emailChanged, { provider: "Google" }));
        await expect(row(page, t, "Left Behind")).toContainText(m.providerRemoved);
        await expectFits(page);
      });

      test("「⋯」照后端给的画：没给的不出现；自己的指到我的账号，别的管理员写明先降级", async ({ page, app, t }) => {
        const m = t.ui.members.menu;
        await app.open(paths.settings("members"));
        const items = page.locator(".pop.menu button");
        await openMenu(page, t, "Night Shift");
        await expect(items).toHaveText([m.change_email, m.reregister, m.end_logins, m.unlock, m.delete]);
        await expectFits(page);
        await page.keyboard.press("Escape");
        await openMenu(page, t, "fallback");
        await expect(items).toHaveText([m.end_logins, m.delete]);
        await expect(page.getByText(m.adminEmail)).toBeVisible();
        await expectFits(page);
        await page.keyboard.press("Escape");
        await openMenu(page, t, "Admin");
        await expect(items).toHaveCount(0);
        await page.getByRole("link", { name: m.self }).click();
        await expect(page).toHaveURL(paths.account());
      });

      test("加成员：一次贴几个，逐个回结果；贴错的留在框里改好再加；都加上了才关", async ({ page, app, backend, t }) => {
        const a = t.ui.members.add;
        await app.open(paths.settings("members"));
        await page.getByRole("button", { name: t.ui.members.addMembers }).click();
        const dialog = page.getByRole("dialog", { name: a.title });
        await expect(dialog.getByRole("button", { name: a.confirmNone, exact: true })).toBeDisabled();
        await expect(dialog.getByText(fill(a.byBoth, { providers: "Google" }))).toBeVisible();
        await expect(dialog.getByLabel(t.ui.members.level).locator("option"), "没有 0 级").toHaveCount(3);
        const box = dialog.locator("textarea");
        await box.fill("zhao@example.com\nChen <ops-lead@example.com>\nwang.example.com");
        backend.on(ADD, added([["zhao@example.com", "added"], ["ops-lead@example.com", "listed"], ["wang.example.com", "invalid"]]));
        await dialog.getByRole("button", { name: fill(a.confirm, { n: 3 }), exact: true }).click();
        for (const text of Object.values(a.results)) await expect(dialog.getByText(text, { exact: true })).toBeVisible();
        await expect(box).toHaveValue("wang.example.com");
        await expectFits(page);
        await box.fill("wang@example.com");
        backend.on(ADD, added([["wang@example.com", "added"]]));
        await dialog.getByRole("button", { name: fill(a.confirm, { n: 1 }), exact: true }).click();
        await expect(dialog).toHaveCount(0);
        await expect(page.getByText(fill(a.done, { n: 1 }))).toBeVisible();
        expect(backend.callsTo(ADD).map((c) => c.body)).toEqual([
          { emails: ["zhao@example.com", "ops-lead@example.com", "wang.example.com"], role: 1 }, { emails: ["wang@example.com"], role: 1 },
        ]);
      });

      test("改邮箱：写清后果；填的和现在一样时不让点，免得当成让他重新注册；已经有人用、不是邮箱写在那一格下面", async ({ page, app, backend, consoleErrors, t }) => {
        const c = t.ui.members.changeEmail;
        await app.open(paths.settings("members"));
        await choose(page, t, "SRE Viewer", "change_email");
        const dialog = page.getByRole("dialog", { name: fill(c.title, { name: "SRE Viewer" }) });
        await expect(dialog.getByText(fill(c.external, { provider: "Google" }))).toBeVisible();
        await expect(dialog.getByText(c.notice)).toBeVisible();
        await expectFits(page);
        const field = dialog.getByRole("textbox");
        const confirm = dialog.getByRole("button", { name: c.confirm, exact: true });
        await field.fill("SRE.viewer.with.a.rather.long.address@example.com");
        await expect(dialog.getByText(c.same)).toBeVisible();
        await expect(confirm).toBeDisabled();
        await expectFits(page);
        for (const [failure, text] of [
          [new Failure(409, { error: "x", code: "email_taken" }), c.taken],
          [new Failure(400, { error: "x", code: "invalid_params", field: "email", problem: "format" }), c.invalid],
          [new Failure(503, { error: "x", code: "programs_kept" }), t.ui.members.failures.programsKept],
        ] as const) {
          backend.on(CHANGE_EMAIL, () => failure);
          await field.fill("viewer.new@example.com");
          await confirm.click();
          await expect(dialog.getByText(text)).toBeVisible();
        }
        backend.on(CHANGE_EMAIL, { message: "ok" });
        await confirm.click();
        await expect(dialog).toHaveCount(0);
        await expect(page.getByText(c.done)).toBeVisible();
        expect(backend.callsTo(CHANGE_EMAIL).at(-1)?.body).toEqual({ userId: 3, email: "viewer.new@example.com" });
        consoleErrors.length = 0;
      });

      test("让他重新注册：写清后果，交的是他现在的邮箱", async ({ page, app, backend, t }) => {
        const r = t.ui.members.reregister;
        await app.open(paths.settings("members"));
        await choose(page, t, "Ops Lead", "reregister");
        const dialog = page.getByRole("dialog", { name: fill(r.title, { name: "Ops Lead" }) });
        await expect(dialog.getByText(fill(r.password, { email: "ops-lead@example.com" }))).toBeVisible();
        await expectFits(page);
        await expect(dialog.getByText(r.notice)).toBeVisible();
        backend.on(CHANGE_EMAIL, { message: "ok" });
        await dialog.getByRole("button", { name: r.confirm, exact: true }).click();
        await expect(page.getByText(r.done)).toBeVisible();
        expect(backend.callsTo(CHANGE_EMAIL).map((c) => c.body)).toEqual([{ userId: 2, email: "ops-lead@example.com" }]);
      });

      test("没配发信：给还没注册的人注册链接；链接只显示这一次，只能点底部的按钮关", async ({ page, app, backend, t }) => {
        const m = t.ui.members;
        const waiting = member(6, "new.colleague@example.com", "new.colleague@example.com", 1, "waiting", { displayName: "", registeredAt: undefined, lastLoginAt: undefined, actions: ["change_role", "disable", "change_email", "delete", "setup_code"] });
        backend.on(LIST, memberList([members[0], waiting]));
        backend.on("GET /api/v2/auth/account-rules", accountRules({ canMailCode: false }));
        backend.on(LINK, { message: "ok", data: { username: "new.colleague@example.com", code: CODE, link: `/set-password#code=${CODE}&username=new.colleague%40example.com`, expiresAt: ago(-24 * HOUR) } });
        await app.open(paths.settings("members"));
        await page.getByRole("button", { name: m.addMembers }).click();
        await expect(page.getByText(fill(m.add.byExternal, { providers: "Google" })), "加的时候就说要自己给链接").toBeVisible();
        await page.keyboard.press("Escape");
        await choose(page, t, "new.colleague@example.com", "setup_code");
        await expect(page.getByText(m.link.askWhen), "没配发信时只有这一条路").toHaveCount(0);
        await page.getByRole("dialog").getByRole("button", { name: m.link.issue, exact: true }).click();
        const dialog = page.getByRole("dialog", { name: m.link.title });
        await expect(dialog.getByText(m.link.warning)).toBeVisible();
        await expect(dialog.getByText(new RegExp(`^http.*/set-password#code=${CODE}`)), "补上现在这个页面的地址").toBeVisible();
        await expect(dialog.getByText(fill(m.link.expires, { hours: 24, time: shortDateTime(ago(-24 * HOUR), now) }))).toBeVisible();
        await expectFits(page);
        expect(backend.callsTo(LINK)[0].body).toEqual({ userId: 6 });
        await page.keyboard.press("Escape");
        await expect(dialog).toBeVisible();
        await dialog.getByRole("button", { name: m.link.close }).click();
        await expect(page.getByText(CODE)).toHaveCount(0);
        await choose(page, t, "new.colleague@example.com", "change_email");
        await expect(page.getByText(m.changeEmail.notice), "没配发信就不说会寄通知").toHaveCount(0);
        await expect(page.getByText(m.changeEmail.notRegistered)).toBeVisible();
      });

      test("配了发信也能给注册链接：先写明平时不用它", async ({ page, app, t }) => {
        const m = t.ui.members;
        await app.open(paths.settings("members"));
        await choose(page, t, "new.colleague@example.com", "setup_code");
        const dialog = page.getByRole("dialog", { name: fill(m.link.askTitle, { name: "new.colleague@example.com" }) });
        await expect(dialog.getByText(m.link.askWhen)).toBeVisible();
        await expectFits(page);
      });

      test("删除、解开锁定", async ({ page, app, backend, t }) => {
        const m = t.ui.members;
        backend.on("POST /api/v2/user/unlock", { message: "ok" });
        backend.on("POST /api/v2/user/delete", { message: "ok" });
        await app.open(paths.settings("members"));
        await choose(page, t, "Former Intern", "delete");
        const dialog = page.getByRole("dialog", { name: fill(m.deleteTitle, { name: "Former Intern" }) });
        await expect(dialog.getByText(m.deleteBody)).toBeVisible();
        await expectFits(page);
        await dialog.getByRole("button", { name: m.deleteConfirm, exact: true }).click();
        await expect(page.getByText(m.deleted)).toBeVisible();
        expect(backend.callsTo("POST /api/v2/user/delete")[0].body).toEqual({ userId: 4 });
        await choose(page, t, "Night Shift", "unlock");
        await expect(page.getByText(m.unlocked)).toBeVisible();
      });
    });
  }
}

test("还没注册的改邮箱：不寄通知，也就不说会寄", async ({ page, app, t }) => {
  await app.open(paths.settings("members"));
  await choose(page, t, "new.colleague@example.com", "change_email");
  await expect(page.getByText(t.ui.members.changeEmail.notRegistered)).toBeVisible();
  await expect(page.getByText(t.ui.members.changeEmail.notice)).toHaveCount(0);
});

for (const language of ["zh", "ja", "en"] as const) {
  for (const width of [1081, 1280, 1366, 1440]) {
    test.describe(`${language} · ${width} 宽`, () => {
      test.use({ language, viewport: { width, height: 900 } });
      test("每一行的「⋯」不用横着滚就看得到", async ({ page, app, t }) => {
        await app.open(paths.settings("members"));
        const more = page.getByRole("button", { name: fill(t.ui.members.menu.open, { name: "Ops Lead" }), exact: true });
        const hidden = await more.evaluate((button) => {
          const wrap = button.closest(".tblwrap")!.getBoundingClientRect();
          return Math.round(button.getBoundingClientRect().right - wrap.right);
        });
        expect(hidden).toBeLessThanOrEqual(0);
      });
    });
  }
}

test.describe("400 宽", () => {
  test.use({ viewport: { width: 400, height: 900 } });
  test("一行分几行写：是谁、等级、启用、「⋯」都在屏幕里，不用横着滚", async ({ page, app, t }) => {
    await app.open(paths.settings("members"));
    const line = row(page, t, "Ops Lead");
    const right = async (at: Locator) => { const b = (await at.boundingBox())!; return b.x + b.width; };
    for (const at of [line.getByRole("combobox"), line.getByRole("switch"), line.getByRole("button", { name: fill(t.ui.members.menu.open, { name: "Ops Lead" }), exact: true })]) expect(await right(at)).toBeLessThan(400);
    await expect(line.getByText(t.ui.members.colLevel, { exact: true })).toBeVisible();
  });

  test("邮箱很长：弹窗里折行，不用横着滚", async ({ page, app, t }) => {
    await app.open(paths.settings("members"));
    await openMenu(page, t, "SRE Viewer");
    await page.locator(".pop.menu").getByRole("button", { name: t.ui.members.menu.reregister, exact: true }).click();
    const body = page.locator(".modal-bd");
    await expect(body).toContainText("sre.viewer.with.a.rather.long.address@example.com");
    expect(await body.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  });
});

test("加得太多：写明上限，不让点；上限由后端给", async ({ page, app, backend, t }) => {
  const a = t.ui.members.add;
  backend.on(LIST, memberList(members, { maxPerAdd: 2 }));
  await app.open(paths.settings("members"));
  await page.getByRole("button", { name: t.ui.members.addMembers }).click();
  await page.getByRole("dialog").locator("textarea").fill("a@example.com, b@example.com, c@example.com");
  await expect(page.getByText(fill(a.tooMany, { max: 2, n: 3 }))).toBeVisible();
  await expect(page.getByRole("dialog").getByRole("button", { name: fill(a.confirm, { n: 3 }) })).toBeDisabled();
});

test("最后一个进得来的管理员：等级与启用点不动，写明为什么；进得来的管理员都用外部账号时提醒", async ({ page, app, backend, t }) => {
  const m = t.ui.members;
  backend.on(LIST, memberList([member(1, "Admin (google)", "admin@example.com", 3, "self", { displayName: "Admin", kind: "social", upstream: "google", lastActiveAdmin: true, actions: [] })], { onlyExternalAdmins: true }));
  await app.open(paths.settings("members"));
  await expect(page.getByText(m.onlyExternalAdmins)).toBeVisible();
  const only = row(page, t, "Admin").first();
  await expect(only.getByRole("combobox")).toBeDisabled();
  await expect(only.getByRole("combobox")).toHaveAttribute("title", m.lastAdminHint);
  await expect(only.getByRole("switch")).toBeDisabled();
});

test("没权限的人看到的是演示数据：能做的都锁着，一个真的都没取", async ({ page, app, backend, t }) => {
  signInAs(backend, "viewer");
  await page.addInitScript((user) => localStorage.setItem("user", JSON.stringify(user)), ACCOUNTS.viewer);
  await app.open(paths.settings("members"));
  const waiting = row(page, t, "new.teammate@example.com");
  await expect(waiting).toContainText(t.ui.members.notRegistered);
  await expect(waiting.getByRole("button")).toHaveCount(0);
  expect(backend.callsTo(LIST)).toHaveLength(0);
});
