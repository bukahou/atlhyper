/**
 * 没登录、1 级、2 级看到的样子：锁住的地方说清要哪一级，没有点了才知道没权限的按钮，
 * 少了一块时不说成「没有」，演示数据与真实数据不混在一页。
 * 页面去取这个人看不到的接口时，用例结束自动算不合格（support/viewer.ts）。
 */
import type { Page } from "@playwright/test";
import { getTranslations } from "@/i18n";
import { fill } from "@/lib/format/template";
import { paths } from "@/lib/paths";
import { AI_CALL } from "../data/ai";
import { NEW_ERROR, UNLOCATED_ERROR } from "../data/errors";
import { ACTIVE_INCIDENT, activeIncident, plannedIncident } from "../data/incidents";
import { PROBLEM_POD } from "../data/infra";
import { conversations } from "../data/session";
import { HOST } from "../data/slo";
import { containerLog, containerLogs, TRACE_ID } from "../data/telemetry";
import { expect, test } from "../support/test";
import type { Viewer } from "../support/viewer";
import { leakedCodes, sentence } from "../support/wording";
import { addProbe } from "../support/page-checks";

/** 每一级只看和上一级不一样的那几页 */
const DIFFERENT: Record<Exclude<Viewer, "admin">, [string, string][]> = {
  guest: [
    ["事件", paths.incidents()],
    ["变更", paths.changes()],
    ["服务详情", paths.service("shop", "checkout")],
    ["服务详情：剖析", paths.service("shop", "checkout", "profiles")],
    ["服务详情：配置", paths.service("shop", "checkout", "config")],
    ["错误", paths.errors()],
    ["错误详情：定位不到行", paths.error(UNLOCATED_ERROR)],
    ["AI 应用", paths.aiApps()],
    ["一次大模型调用", paths.aiCall(AI_CALL.traceId, AI_CALL.spanId, AI_CALL.service)],
    ["容量", paths.capacity()],
    ["资源：Pod 抽屉", paths.resources("pod", { namespace: "shop", name: PROBLEM_POD })],
    ["链路", paths.traces()],
    ["一条链路", paths.trace(TRACE_ID)],
    ["SLO", paths.slo(HOST)],
    ["一次对话", paths.askConversation(conversations[0].id)],
  ],
  viewer: [
    ["日志", paths.logs()],
    ["事件详情", paths.incident(ACTIVE_INCIDENT)],
    ["事件详情：计划内", paths.incident(plannedIncident.id)],
    ["错误详情：新引入", paths.error(NEW_ERROR)],
    ["服务详情：剖析", paths.service("shop", "checkout", "profiles")],
    ["服务详情：配置", paths.service("shop", "checkout", "config")],
    ["AI 应用", paths.aiApps()],
    ["一次大模型调用", paths.aiCall(AI_CALL.traceId, AI_CALL.spanId, AI_CALL.service)],
    ["容量", paths.capacity()],
    ["SLO", paths.slo(HOST)],
    ["资源：Pod 抽屉", paths.resources("pod", { namespace: "shop", name: PROBLEM_POD })],
    ["提问", paths.ask()],
    ["设置：GitHub", paths.codeSettings("github")],
  ],
  operator: [
    ["设置：AI", paths.settings("ai")],
    ["设置：成员", paths.settings("members")],
    ["设置：集群", paths.settings("clusters")],
    ["设置：代码来源", paths.codeSettings()],
    ["设置：GitHub", paths.codeSettings("github")],
  ],
};

const texts = getTranslations("zh").ui;

/** 句子里写着要哪一级的那几处 */
const SENTENCES_WITH_LEVEL = [
  texts.shell.askNeedsLevel, texts.home.askLocked, texts.logs.searchLocked, texts.errors.table.contentHidden, texts.errors.detail.requests.logsLocked,
  texts.logs.list.containerHidden, texts.logs.list.containerNotSearched, texts.incidents.plans.reasonHidden, texts.incidents.fromHiddenCondition, texts.conformance.unrecognized.hidden, texts.resources.detail.envHidden,
];

/** 锁住的地方（整块的锁、带锁的按钮）都写着要哪一级；不写「要更高的权限」这种说不清的 */
async function expectLocksNameLevel(page: Page) {
  const s = texts.states;
  const named = [s.lockedNeedSee, s.lockedNeedDo].map(sentence);
  const buttons = await page.locator(".btn.locked").evaluateAll((all) => all.map((el) => (el as HTMLElement).title));
  expect.soft(buttons.filter((title) => !named.some((n) => n.test(title))), "锁住的按钮写着要哪一级").toEqual([]);
  const words = await page.evaluate(() => window.pageProbe.words());
  expect.soft(words.filter((w) => w === s.lockedSee || w === s.lockedDo || w.includes("登录后可见")), "没有说不清要什么权限的锁").toEqual([]);
  const vague = SENTENCES_WITH_LEVEL.map((x) => sentence(x.replace("{need}", s.needHigher)));
  expect.soft(words.filter((w) => vague.some((x) => x.test(w))), "写了是哪一级").toEqual([]);
  expect.soft(words.filter((w) => w === s.loadFailed), "没权限不说成没取到").toEqual([]);
  expect.soft(leakedCodes(words), "没有露出代码或没填的占位").toEqual([]);
}

for (const viewer of ["guest", "viewer", "operator"] as const) {
  test.describe(viewer, () => {
    test.use({ viewer });
    for (const [name, path] of DIFFERENT[viewer]) {
      test(`${name}：锁住的写着要哪一级，不去取看不到的`, async ({ page, app }) => {
        await addProbe(page);
        await app.open(path);
        await expectLocksNameLevel(page);
      });
    }
  });
}

test.describe("1 级能提问", () => {
  test.use({ viewer: "viewer" });

  test("提问框能用，最近的对话列得出来", async ({ page, app, backend, t }) => {
    backend.on("POST /api/v2/ai/conversations", { ...conversations[0], id: 77 });
    await app.open(paths.ask());
    await expect(page.locator("main").getByText(conversations[1].title)).toBeVisible();
    const box = page.locator("main").getByRole("textbox");
    await box.fill("Which node is the tightest?");
    await page.locator("main").getByRole("button", { name: t.ui.ask.send }).click();
    await expect(page).toHaveURL(paths.askConversation(77));
  });

  test("打开以前的对话：问题与回答都在，能接着问", async ({ page, app, t }) => {
    await app.open(paths.askConversation(conversations[0].id));
    await expect(page.getByRole("heading", { name: "Why did checkout get slow in the last 24 hours?" })).toBeVisible();
    await expect(page.locator("main").getByPlaceholder(t.ui.ask.followUp)).toBeEnabled();
  });

  test("没给对话分配模型：说清楚、说找谁，不给用不了的输入框", async ({ page, app, backend, t }) => {
    backend.on("GET /api/v2/ai/conversations", { conversations: [], retentionDays: 30, chatReady: false });
    await app.open(paths.ask());
    await expect(page.getByText(`${t.ui.ask.notReady}${t.ui.ask.notReadyAskAdmin}`)).toBeVisible();
    await expect(page.locator("main").getByRole("textbox")).toHaveCount(0);
    await expect(page.locator("main").getByRole("link", { name: t.ui.ask.settings })).toHaveCount(0);
  });
});

/** 纯管理的几页：没有权限时整页是演示数据 */
const DEMO_PAGES: [string, string, Viewer][] = [
  ...(["recv", "rule", "cond", "silence", "maintenance", "sent", "policy"] as const).map((tab): [string, string, Viewer] => [`通知 ${tab}`, paths.notify(tab), "viewer"]),
  ["AI", paths.settings("ai"), "viewer"],
  ["审计", paths.settings("audit"), "viewer"],
  ["关于", paths.settings("about"), "viewer"],
  ["成员", paths.settings("members"), "operator"],
  ["集群", paths.settings("clusters"), "operator"],
  ["代码来源", paths.codeSettings(), "guest"],
];

for (const [name, path, viewer] of DEMO_PAGES) {
  test.describe(`演示数据：${name}`, () => {
    test.use({ viewer });
    test("整页都是演示的、写明要哪一级；能点的都有反应，没有点了没用的", async ({ page, app, backend, t }) => {
      await app.open(path);
      await expect(page.getByText(sentence(t.ui.states.demoBanner))).toHaveCount(1);
      // 外壳与那句「要哪一级」用的除外，正文一个真实接口都没取
      const shell = /auth\/|\/clusters$|incidents\/stats|freshness|ai\/conversations/;
      expect(backend.calls.map((c) => c.key).filter((k) => !shell.test(k)), "没有把真实数据混进来").toEqual([]);

      // 逐个点一下：同名的只点一个；点了筛选之后不见了的跳过
      const names = await page.locator("main button:enabled:not([aria-pressed=true]):not([role=tab])").evaluateAll((all) => all.map((el) => el.getAttribute("aria-label") ?? (el as HTMLElement).innerText.split("\n")[0]));
      const dead: string[] = [];
      for (const label of [...new Set(names)].filter(Boolean).slice(0, 6)) {
        const button = page.locator("main button:enabled").filter({ hasText: label }).or(page.locator("main button:enabled").and(page.getByLabel(label, { exact: true }))).first();
        if (!(await button.isVisible())) continue;
        const before = await page.locator("body").innerHTML();
        await button.click();
        await expect.poll(async () => (await page.locator("body").innerHTML()) !== before, { timeout: 1_000 }).toBe(true).catch(() => dead.push(label));
      }
      expect(dead, "点了没有任何反应的按钮").toEqual([]);
    });
  });
}

test.describe("没登录的人看事件", () => {
  test.use({ viewer: "guest" });
  test("有人在处理时写有人在处理，不说没人认领；人名不露出来", async ({ page, app, backend, t }) => {
    backend.on("GET /api/v2/aiops/incidents", () => ({
      message: "ok", total: 1, causesHidden: true, plannedRepeats: [], repeatedDays: 30, repeatedMin: 3, repeatedAgainDays: 7, counts: { expected: 0, all: 1, active: 1, resolved: 0, unowned: 0, postmortemPending: 0, unclear: 0, repeated: 0 },
      data: [{ ...activeIncident, ownerStatus: "claimed" as const, waitingSeconds: null, owner: { userId: 2, name: "Bob", claimedAt: activeIncident.startedAt, awaiting: false, mine: false } }],
    }));
    await app.open(paths.incidents());
    const table = page.getByRole("table", { name: t.ui.incidents.table.title });
    await expect(table.getByText(activeIncident.subjectName).first()).toBeVisible();
    await expect(table.getByText("Bob")).toHaveCount(0);
    await expect(table.getByText(fill(t.ui.incidentList.owner, { name: t.ui.incidents.owner.someone }))).toBeVisible();
    await expect(table.getByText(t.ui.incidentList.waiting.split("{d}")[0], { exact: false })).toHaveCount(0);
  });
});

for (const viewer of ["viewer", "operator"] as const) {
  test.describe(`日志页的容器日志：${viewer}`, () => {
    test.use({ viewer });
    test(viewer === "viewer" ? "看不到正文，写明另有几条、要哪一级；搜的时候说没有搜它们" : "看得到正文，不说有没列出的", async ({ page, app, t }) => {
      const s = t.ui.logs.list;
      const need = fill(t.ui.states.needLevel, { level: t.ui.levels.names[2] });
      const hidden = fill(s.containerHidden, { n: containerLogs.toLocaleString("en-US"), need });
      await app.open(paths.logs());
      const list = page.locator(".card", { hasText: s.title }).last();
      await expect(list.locator(".logrow").first()).toBeVisible();
      const locked = viewer === "viewer";
      await expect(list.getByText(hidden)).toHaveCount(locked ? 1 : 0);
      await expect(list.getByText(containerLog.body)).toHaveCount(locked ? 0 : 1);
      await page.getByPlaceholder(t.ui.logs.search).fill("compaction");
      await page.keyboard.press("Enter");
      await expect(list.getByText(fill(s.containerNotSearched, { n: containerLogs.toLocaleString("en-US"), need }))).toHaveCount(locked ? 1 : 0);
    });
  });
}
