/** 设置的版面 */
import type { Page } from "@playwright/test";
import { LANGUAGES, LANGUAGE_NAMES } from "@/i18n/language-preference";
import { paths } from "@/lib/paths";
import { sessionData } from "../data/session";
import { settingsData } from "../data/settings";
import { expect, test } from "../support/test";

test("入口路径的域名一个一格、排成列，不连成一段", async ({ page: p, app, backend, t }) => {
  const KEY = "GET /api/v2/admin/clusters/{clusterId}/entry-path";
  const base = settingsData[KEY]({ params: { clusterId: "demo" }, query: new URLSearchParams(), body: undefined }).data;
  const hosts = Array.from({ length: 17 }, (_, i) => `site-${i}.example.com`);
  backend.on(KEY, { message: "ok", data: { ...base, derived: { ...base.derived, gateways: base.derived.gateways.slice(0, 1).map((g) => ({ ...g, hosts })) } } });
  await app.open(paths.settings("clusters"));
  await p.getByRole("button", { name: t.ui.clusters.entryPath.title }).click();
  const items = p.locator(".hosts li").filter({ hasText: "site-" });
  await expect(items).toHaveCount(17);
  const lefts = new Set(await items.evaluateAll((els) => els.map((el) => el.getBoundingClientRect().left)));
  expect(lefts.size).toBeGreaterThan(1);
});

/** 手机上一行分几行写的几页 */
const STACKED = [paths.notify(), paths.notify("recv"), paths.notify("rule"), paths.notify("cond"), paths.notify("silence"), paths.settings("clusters"), paths.settings("ai"), paths.settings("members"), paths.codeSettings(), paths.settings("audit")];

/** 表格里每一行最右边的那一格都在卡片里：不用横着滚就看得到、点得到 */
const cutOffRight = (page: Page) =>
  page.locator("main .tblwrap").evaluateAll((wraps) =>
    wraps.filter((w) => w.scrollWidth > w.clientWidth + 1).map((w) => `${w.querySelector("[role=table]")?.getAttribute("aria-label")}：差 ${w.scrollWidth - w.clientWidth}px`),
  );

for (const language of LANGUAGES) {
  test.describe(`${LANGUAGE_NAMES[language]}，1440 宽`, () => {
    test.use({ language });

    test("接收人、路由规则、告警条件、代码来源、成员、审计、外面的机器：操作按钮不用横着滚就看得到", async ({ page, app }) => {
      for (const path of [paths.notify("recv"), paths.notify("rule"), paths.notify("cond"), paths.codeSettings(), paths.settings("members"), paths.settings("audit"), paths.settings("clusters")]) {
        await app.open(path);
        expect(await cutOffRight(page), path).toEqual([]);
      }
    });

    test("总览、服务详情、AI 应用、Pod 清单：最右边一列没有被切掉", async ({ page, app }) => {
      for (const path of [paths.home(), paths.service("shop", "checkout"), paths.aiApps(), paths.resources("pod")]) {
        await app.open(path);
        expect(await cutOffRight(page), path).toEqual([]);
      }
    });

    test("卡片标题不被旁边的说明挤成几行", async ({ page, app }) => {
      await app.open(paths.settings("ai"));
      const tall = await page.locator("main .card-hd h2").evaluateAll((hs) => hs.filter((h) => h.getBoundingClientRect().height > 24).map((h) => h.textContent));
      expect(tall).toEqual([]);
    });
  });
}

for (const language of LANGUAGES) {
  test.describe(`${LANGUAGE_NAMES[language]}，手机`, () => {
    test.use({ language, viewport: { width: 390, height: 844 } });

    test("设置各页的表不横着滚：一行分几行写，每个值前面写着是什么，按钮都在屏幕里", async ({ page, app, t }) => {
      for (const path of STACKED) {
        await app.open(path);
        expect(await cutOffRight(page), path).toEqual([]);
        const outside = await page.locator("main .tbl .tr:not(.th) :is(button, a, select)").evaluateAll((els) => els.filter((el) => el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().right > window.innerWidth).map((el) => el.textContent));
        expect(outside, path).toEqual([]);
      }
      await app.open(paths.notify("recv"));
      await expect(page.getByRole("table", { name: t.ui.notify.receivers }).locator(".tr:not(.th)").first().getByText(t.ui.notify.lastDelivery, { exact: true })).toBeVisible();
    });
  });
}

test("集群：常用的在前，删除排在最后、与别的按钮隔开；入口路径与怎么接入平时各一行，点开看全", async ({ page: p, app, t }) => {
  const c = t.ui.clusters;
  await app.open(paths.settings("clusters"));
  const card = p.locator(".prov .card").first();
  const [edit, rotate, remove] = await Promise.all([c.editProfile, c.rotate, c.remove].map(async (name) => (await card.getByRole("button", { name, exact: true }).boundingBox())!));
  expect(edit.x).toBeLessThan(rotate.x);
  expect(remove.x - (rotate.x + rotate.width)).toBeGreaterThan(60);
  await expect(p.getByText(c.steps[0].body)).toHaveCount(0);
  await expect(p.getByText(c.entryPath.lead)).toHaveCount(0);
  await p.getByRole("button", { name: c.howto }).click();
  await expect(p.getByText(c.steps[0].body)).toBeVisible();
});

test("一个集群都没有时，怎么接入开着", async ({ page: p, app, backend, t }) => {
  backend.on("GET /api/v2/admin/clusters", { message: "ok", data: [], total: 0 });
  await app.open(paths.settings("clusters"));
  await expect(p.getByText(t.ui.clusters.steps[0].body)).toBeVisible();
});

test("AI：用了多少、能做到哪一步在最前；什么时候会跑平时一行；一个模型都没有时先接模型", async ({ page: p, app, backend, t }) => {
  const a = t.ui.ai;
  const titles = () => p.locator("main .card .card-hd h2, main .fold-ln b").allTextContents();
  await app.open(paths.settings("ai"));
  expect(await titles()).toEqual([a.usage, a.autonomy.title, a.models, t.ui.credentials.keys.title, a.writing.title, a.limits.title]);
  const rows = p.getByRole("table", { name: a.usage }).locator(".tr:not(.th)");
  for (const row of await rows.all()) expect((await row.boundingBox())!.height).toBeLessThan(100);
  const base = settingsData["GET /api/v2/ai/providers"];
  backend.on("GET /api/v2/ai/providers", { ...base, providers: [] });
  await app.open(paths.settings("ai"));
  expect((await titles()).slice(0, 3)).toEqual([a.models, t.ui.credentials.keys.title, a.usage]);
});

test("成员：右上角是加成员，新建服务账号在它自己那一块；四个等级平时一行，点开看全", async ({ page: p, app, t }) => {
  const m = t.ui.members;
  await app.open(paths.settings("members"));
  await expect(p.locator(".ph").getByRole("button", { name: m.addMembers })).toBeVisible();
  await expect(p.locator("section.card", { has: p.getByRole("heading", { name: m.accounts }) }).getByRole("button", { name: m.newServiceAccount })).toBeVisible();
  await expect(p.getByRole("table", { name: m.levels })).toHaveCount(0);
  await p.getByRole("button", { name: m.levels }).click();
  await expect(p.getByRole("table", { name: m.levels }).locator(".tr:not(.th)")).toHaveCount(4);
});

test("我的账号：退出别处的登录放在最后；连着程序时连接的步骤收成一行，没连过的摊开着", async ({ page: p, app, backend, t }) => {
  const h = t.ui.programs.how;
  await app.open(paths.account());
  const y = async (text: string) => (await p.getByText(text, { exact: true }).first().boundingBox())!.y;
  expect(await y(t.ui.account.otherLogins.title)).toBeGreaterThan(await y(h.title));
  await expect(p.getByText(h.webSteps[0])).toHaveCount(0);
  await p.getByRole("button", { name: h.title }).click();
  await expect(p.getByText(h.webSteps[0])).toBeVisible();
  const KEY = "GET /api/v2/auth/account/programs";
  backend.on(KEY, { ...sessionData[KEY], data: { ...sessionData[KEY].data, programs: [] } });
  await app.open(paths.account());
  await expect(p.getByText(h.webSteps[0])).toBeVisible();
});

test("代码来源：怎么补平时一行，点开看全；断开 GitHub 放在卡片最后，不在最上面", async ({ page: p, app, t }) => {
  await app.open(paths.codeSettings());
  const rows = p.getByRole("table", { name: t.ui.codeSources.tabs.services }).locator(".tr:not(.th)");
  for (const row of await rows.all()) expect((await row.boundingBox())!.height).toBeLessThan(110);
  await expect(rows.first()).toContainText(t.ui.codeSources.state.partial); // 缺的在前（后端排）
  await app.open(paths.codeSettings("github"));
  const off = (await p.getByRole("button", { name: t.ui.github.disconnect }).boundingBox())!;
  expect(off.y).toBeGreaterThan((await p.getByText(t.ui.github.accessValue).boundingBox())!.y);
});

test("审计：做了什么、对谁做的写得全；关于：先是各部分好不好，再是版本", async ({ page: p, app, t }) => {
  await app.open(paths.settings("audit"));
  const cut = await p.getByRole("table", { name: t.ui.audit.title }).locator(".tr:not(.th) > span").evaluateAll((cells) => cells.filter((c) => c.scrollWidth > c.clientWidth + 1).map((c) => c.textContent));
  expect(cut).toEqual([]);
  await app.open(paths.settings("about"));
  const [parts, versions] = await Promise.all([t.ui.about.components, t.ui.about.versions].map(async (name) => (await p.getByRole("heading", { name, exact: true }).boundingBox())!.y));
  expect(parts).toBeLessThan(versions);
});
