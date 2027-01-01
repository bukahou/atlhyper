/**
 * 一个接口坏了：只有靠它的那几块写没取到、给重试，别的块照常；不说成没有，不一直停在加载，不整页白掉；好了之后点重试就回来。
 * 每一页把它要的接口逐个弄坏一次（回 500；几页再试一次「成功但内容不完整」）。
 */
import { manyApps } from "../data/identity";
import { getTranslations } from "@/i18n";
import { paths } from "@/lib/paths";
import { NEW_ERROR } from "../data/errors";
import { ACTIVE_INCIDENT } from "../data/incidents";
import { PROBLEM_POD } from "../data/infra";
import { conversations } from "../data/session";
import { HOST } from "../data/slo";
import { TRACE_ID } from "../data/telemetry";
import { defaultData } from "../data";
import { skipRetryWait } from "../support/retry";
import { Broken, Failure, OtherVersion, type RouteKey } from "../support/routes";
import { expect, test } from "../support/test";

const service = (tab?: "profiles") => paths.service("shop", "checkout", tab);

/** 外壳要的：每页都有，单独一条用例看 */
const SHELL = /auth\/|GET \/api\/v2\/clusters$|ai\/conversations$|incidents\/stats|observe\/freshness|services\/directory/;
/** 只差一个数或一句补充、旁边没地方放重试的：过一会儿自己重取（environment/brief：总览那一条提醒，与空页面上的一句原因） */
const QUIET = /metrics\/summary|logs\/summary|namespaces|code-fixes|postmortem|environment\/brief/;

const PAGES: { name: string; path: string; /** 整页都靠它：坏了没有别的块可照常 */ whole?: RegExp; /** 只弄坏这几个（抽屉盖着后面的清单，后面的点不到） */ only?: RegExp; malformed?: boolean }[] = [
  { name: "总览", path: paths.home(), malformed: true },
  { name: "事件", path: paths.incidents() },
  { name: "事件详情", path: paths.incident(ACTIVE_INCIDENT), whole: /incidents\/\{id\}$/ },
  { name: "变更", path: paths.changes(), whole: /changes/ },
  { name: "服务", path: paths.services() },
  { name: "服务详情", path: service(), whole: /services\/\{namespace\}\/\{name\}$/, malformed: true },
  { name: "服务详情：剖析", path: service("profiles"), whole: /services\/\{namespace\}\/\{name\}$|profiles\/targets/ },
  { name: "错误", path: paths.errors() },
  { name: "错误详情", path: paths.error(NEW_ERROR), whole: /errors\/\{fingerprint\}$/, malformed: true },
  { name: "AI 应用", path: paths.aiApps() },
  { name: "基础设施", path: paths.infra() },
  { name: "节点详情", path: paths.node("node-2"), whole: /metrics\/nodes\/\{name\}/ },
  { name: "容量", path: paths.capacity(), malformed: true },
  { name: "资源：Pod 抽屉", path: paths.resources("pod", { namespace: "shop", name: PROBLEM_POD }), only: /pods\/detail|insights|by-resource|changes|\/series/ },
  { name: "资源：Deployment", path: paths.resources("deployment") },
  { name: "日志", path: paths.logs() },
  { name: "链路", path: paths.traces() },
  { name: "一条链路", path: paths.trace(TRACE_ID), whole: /traces\/\{id\}/ },
  { name: "SLO", path: paths.slo(HOST) },
  { name: "一次对话", path: paths.askConversation(conversations[0].id), whole: /messages/ },
  { name: "设置：AI", path: paths.settings("ai") },
  { name: "设置：通知策略", path: paths.notify("policy") },
];

test.beforeEach(({ page }) => skipRetryWait(page));

test.afterEach(({ consoleErrors }) => {
  // 失败的请求、读不了的内容浏览器都会写进控制台，正是这里要造的
  consoleErrors.splice(0, consoleErrors.length, ...consoleErrors.filter((e) => !/Failed to load resource|\[Request\] Error|TypeError|has no |lacks a /.test(e)));
});

/** 界面里说「没有…」的话：接口坏了时不许新冒出来 */
const NOTHING = /^(没有|还没有|暂无|找不到|这个服务没有|现在没有|这段时间没有|最近没有)/;

/** 坏法各跑一条：接口多的页把两种放在一条里，机器慢一点就超时 */
const KINDS = [
  { kind: "500", suffix: "", answer: () => new Broken() },
  { kind: "内容不完整", suffix: "：内容不完整", answer: () => new OtherVersion({}) },
];

for (const { name, path, whole, only, malformed } of PAGES) {
  for (const { kind, suffix, answer } of malformed ? KINDS : KINDS.slice(0, 1)) {
    test(name + suffix, async ({ page, app, backend, t }) => {
      test.setTimeout(40_000);
      const lines = async () => (await page.locator("body").innerText()).split("\n").map((s) => s.trim()).filter(Boolean);
      await app.open(path);
      const normal = await lines();
      const keys = [...new Set(backend.calls.map((c) => c.key))].filter((k) => k.startsWith("GET") && !SHELL.test(k) && (only?.test(k) ?? true)) as RouteKey[];
      const retry = page.getByRole("button", { name: t.ui.common.retry, exact: true });
      expect(keys.length, "这一页要了哪些接口").toBeGreaterThan(0);

      for (const key of keys) {
        const what = `${key} ${kind}`;
        backend.on(key, answer as never);
        await app.open(path);
        const now = await lines();
        expect.soft(now.filter((l) => NOTHING.test(l) && !normal.includes(l)), `${what}：没有说成没有`).toEqual([]);
        if (!whole?.test(key)) expect.soft(now.filter((l) => normal.includes(l)).length, `${what}：别的块照常`).toBeGreaterThan(normal.length * 0.25);
        if (!QUIET.test(key)) expect.soft(await retry.count(), `${what}：给了重试`).toBeGreaterThan(0);

        backend.on(key, defaultData[key] as never);
        if (kind !== "500" || (await retry.count()) === 0) continue;
        // 同一份数据画了几块的，点哪一个都一起好；各取各的一个个点
        await expect
          .poll(async () => {
            if ((await retry.count()) > 0) await retry.first().click();
            await app.settled();
            return retry.count();
          }, `${what}：好了之后点重试就回来`)
          .toBe(0);
      }
    });
  }
}

test("外壳要的几样坏了：说没取到，不装成没有对话、没有进行中的事件；正文照常", async ({ page, app, backend, t }) => {
  for (const key of ["GET /api/v2/ai/conversations", "GET /api/v2/aiops/incidents/stats", "GET /api/v2/observe/freshness"] as const) backend.on(key, () => new Broken());
  await app.open(paths.services());
  await expect(page.getByText(t.ui.shell.threadsFailed)).toBeVisible();
  await expect(page.getByLabel(t.ui.shell.activeUnknown)).toBeVisible();
  await expect(page.getByRole("table").first()).toBeVisible();
});

test("服务的身份与环境没取到：说列的是全部环境，名字写完整的，数据照样看得到；重试就回来", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/observe/services/directory";
  backend.on(KEY, () => new Broken());
  await app.open(paths.services());
  await expect(page.getByText(t.ui.identity.failed)).toBeVisible();
  await expect(page.getByRole("table").first()).toContainText("checkout");
  expect(backend.calls.filter((c) => c.key === "GET /api/v2/observe/services").every((c) => c.query.env_group === undefined)).toBe(true);
  // 写名字的地方有几十处，不能每一处都去重取一遍
  expect(backend.calls.filter((c) => c.key === KEY).length).toBeLessThanOrEqual(4);
  backend.on(KEY, manyApps[KEY]);
  await page.locator(".top").getByRole("button", { name: t.ui.common.retry }).click();
  await expect(page.getByRole("group", { name: t.ui.identity.pick })).toBeVisible();
});

test("提问页的对话列表坏了：照常给问，不说成没分配模型", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/ai/conversations", () => new Broken());
  await app.open(paths.ask());
  await expect(page.getByText(t.ui.shell.threadsFailed)).toBeVisible();
  await expect(page.getByPlaceholder(t.ui.ask.placeholder)).toBeEditable();
  await expect(page.getByText(t.ui.ask.notReady)).toHaveCount(0);
  await expect(page.getByRole("button", { name: t.ui.ask.suggestions[0].q })).toBeEnabled();
});

test("服务端等超时了：写明原因是超时，不只说没取到", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/observe/traces/{id}", () => new Failure(504, { error: "timeout", code: "upstream_timeout" }));
  await app.open(paths.trace(TRACE_ID));
  await expect(page.getByText(t.ui.states.loadFailed)).toBeVisible();
  await expect(page.getByText(getTranslations("zh").ui.states.viewErrors.upstream_timeout)).toBeVisible();
});

test("通知策略里接收人没取到：不说成还没有接收人，已经选好的不丢", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/notify/receivers", () => new Broken());
  await app.open(paths.notify("policy"));
  await expect(page.getByText(t.notifications.policy.noReceiversYet)).toHaveCount(0);
  await expect(page.getByText(t.ui.states.loadFailed)).toBeVisible();
});
