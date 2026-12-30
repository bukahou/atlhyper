/** 没有数据的三种情形各说各的，都给下一步：一个集群都没接、接上了还没采到、按现在的筛选没有 */
import type { Page } from "@playwright/test";
import type { getTranslations } from "@/i18n";
import { paths } from "@/ui/paths";
import { ACTIVE_INCIDENT } from "../data/incidents";
import { conversations, sessionData } from "../data/session";
import { telemetryData } from "../data/telemetry";
import { defaultData } from "../data";
import type { FakeBackend } from "../support/backend";
import { Failure, type FakeRequest, type RouteKey } from "../support/routes";
import { expect, test } from "../support/test";
import { sentence } from "../support/wording";

const LOG_PAGE = telemetryData["POST /api/v2/observe/logs/query"];
type Texts = ReturnType<typeof getTranslations>;

const service = paths.service("shop", "checkout");

test.afterEach(({ consoleErrors }) => {
  // 404 浏览器也会写进控制台，正是这里要造的
  consoleErrors.splice(0, consoleErrors.length, ...consoleErrors.filter((e) => !/Failed to load resource/.test(e)));
});

test.describe("一个集群都没接", () => {
  test.beforeEach(({ backend }) => backend.on("GET /api/v2/clusters", { clusters: [], total: 0 }));

  test("按集群取数的每一页只说一次，去登记；不空转、不数成 0", async ({ page, app, t }) => {
    for (const path of [paths.home(), paths.incidents(), paths.changes(), paths.services(), service, paths.errors(), paths.aiApps(), paths.infra(), paths.node("node-2"), paths.capacity(), paths.resources("pod"), paths.traces(), paths.slo(), paths.ask()]) {
      await app.open(path);
      await expect(page.getByText(t.ui.states.noClusterTitle), path).toHaveCount(1);
      await expect(page.locator("main").getByRole("link", { name: t.ui.states.goRegister }), path).toBeVisible();
    }
  });

  test("设置、我的账号照常能用；单独一起事件、一次对话照常看得到", async ({ page, app, t }) => {
    await app.open(paths.settings("clusters"));
    await expect(page.getByText(t.ui.states.noClusterTitle)).toHaveCount(0);
    await app.open(paths.incident(ACTIVE_INCIDENT));
    await expect(page.getByRole("heading", { level: 1 })).toContainText("checkout");
    await app.open(paths.askConversation(conversations[0].id));
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    // 我的账号、成员与权限和集群无关：第一个管理员装好就要来补邮箱、加人
    await app.open(paths.account());
    await expect(page.getByRole("heading", { name: t.ui.account.changeTitle })).toBeVisible();
    await app.open(paths.settings("members"));
    await expect(page.getByRole("table", { name: t.ui.members.members })).toBeVisible();
    await expect(page.getByText(t.ui.states.noClusterTitle)).toHaveCount(0);
    // 设置里按集群列的两页不停在加载
    for (const path of [paths.codeSettings(), paths.notify("cond")]) {
      await app.open(path);
      await expect(page.getByText(t.ui.states.noClusterTitle), path).toBeVisible();
    }
  });

  test.describe("没登录", () => {
    test.use({ viewer: "guest" });
    test("写明要谁来登记，不给点了才知道没权限的按钮", async ({ page, app, t }) => {
      await app.open(paths.home());
      await expect(page.getByText(sentence(t.ui.states.registerNeeds))).toBeVisible();
      await expect(page.getByText(t.ui.levels.names[3], { exact: false }).first()).toBeVisible();
      await expect(page.locator("main").getByRole("link", { name: t.ui.states.goRegister })).toHaveCount(0);
    });
  });
});

test("集群接上了、还没报上来：写还没有上报，不说成没有、找不到、没取到", async ({ page, app, backend, t }) => {
  for (const key of Object.keys(defaultData) as RouteKey[]) {
    if (/\/(overview\/(brief|apps|machines)|resources\/counts|namespaces|pods|deployments|events|observe\/(metrics|traces\/overview|logs\/summary|services|conformance))/.test(key) && key.startsWith("GET")) backend.on(key, (() => new Failure(404, { error: "no snapshot", code: "no_snapshot" })) as never);
  }
  const wrong = [t.ui.states.loadFailed, t.ui.services.detail.notFound, t.ui.infra.node.notFound, t.ui.resources.empty];
  for (const path of [paths.home(), paths.infra(), paths.node("node-2"), paths.resources("pod"), paths.traces(), paths.services(), service]) {
    await app.open(path);
    await expect(page.getByText(t.ui.states.noSnapshot).first(), path).toBeVisible();
    for (const text of wrong) await expect(page.locator("main").getByText(text), `${path}：${text}`).toHaveCount(0);
  }
});

test("有一类数据从来没有过：说怎么才会有，不说成这段时间没有", async ({ page, app, backend, t }) => {
  const fresh = sessionData["GET /api/v2/observe/freshness"];
  backend.on("GET /api/v2/observe/freshness", { ...fresh, data: { ...fresh.data, signals: fresh.data.signals.map((s) => ({ ...s, status: "absent" as const, lastDataAt: undefined, lagSeconds: 0 })) } });
  const never = t.ui.states.never;
  when(backend, "GET /api/v2/observe/services", () => true, { items: [], untraced: [] });
  when(backend, "GET /api/v2/observe/machines", () => true, { rows: [] });
  await app.open(paths.services());
  await expect(page.getByText(never.traces)).toBeVisible();
  await app.open(paths.infra());
  await expect(page.getByText(never.metrics).first()).toBeVisible();
});

test("存监控数据的库还没就绪：写连不上数据源，不说成没有服务、没接链路、集群还没上报；K8s 的照常", async ({ page, app, backend, t }) => {
  const fresh = sessionData["GET /api/v2/observe/freshness"];
  backend.on("GET /api/v2/observe/freshness", { ...fresh, data: { ...fresh.data, collectorHealthy: false, signals: fresh.data.signals.map((s) => (s.signal === "k8s" ? s : { ...s, status: "stale" as const, lastDataAt: undefined, lagSeconds: 0 })) } });
  for (const key of ["GET /api/v2/observe/services", "GET /api/v2/observe/services/map", "GET /api/v2/observe/metrics/nodes/{name}"] satisfies RouteKey[]) {
    backend.on(key, (() => new Failure(404, { error: "not ready", code: "no_snapshot" })) as never);
  }
  when(backend, "GET /api/v2/observe/machines", () => true, { rows: [], nodesMissing: true }); // 节点的读数没取到，后端照列别的并标出来
  const wrong = [t.ui.states.noSnapshot, t.ui.services.empty, t.ui.services.untraced.empty, t.ui.states.never.traces, t.ui.states.never.metrics, t.ui.infra.node.notFound];
  for (const path of [paths.services(), paths.infra(), paths.node("node-2")]) {
    await app.open(path);
    await expect(page.locator("#content").getByText(t.observeFailure.unavailable).first(), path).toBeVisible();
    for (const text of wrong) await expect(page.locator("#content").getByText(text), `${path}：${text}`).toHaveCount(0);
  }
  await app.open(paths.resources("pod"));
  await expect(page.locator("#content").getByText(t.observeFailure.unavailable)).toHaveCount(0);
});

/** 符合条件的请求回一份改过的（通常是空的），其余照旧 */
function when<K extends RouteKey>(backend: FakeBackend, key: K, matches: (r: FakeRequest) => boolean, change: object) {
  const normal = defaultData[key] as object | ((r: FakeRequest) => object);
  const reply = (r: FakeRequest) => {
    const body = typeof normal === "function" ? normal(r) : normal;
    return matches(r) ? { ...body, ...change } : body;
  };
  backend.on(key, reply as never);
}

test.describe("按现在的筛选没有：说是筛选的缘故，清掉后又有了", () => {
  const cases: { name: string; path: string; key: RouteKey; matches: (r: FakeRequest) => boolean; change: object; filter: (page: Page, t: Texts) => Promise<void> }[] = [
    {
      name: "事件", path: paths.incidents(), key: "GET /api/v2/aiops/incidents", matches: (r) => r.query.has("postmortem"), change: { data: [], total: 0 },
      filter: (page, t) => page.getByRole("combobox", { name: t.ui.incidentList.filters.more }).selectOption("postmortem").then(() => undefined),
    },
    {
      name: "变更", path: paths.changes(), key: "GET /api/v2/changes", matches: (r) => r.query.has("namespace"), change: { rows: [], total: 0 },
      filter: async (page, t) => void (await page.getByRole("combobox", { name: t.ui.resources.changesPage.namespace }).selectOption("edge")),
    },
    {
      name: "日志", path: paths.logs(), key: "POST /api/v2/observe/logs/query", matches: (r) => !!(r.body as { query?: string } | undefined)?.query, change: { data: { ...LOG_PAGE.data, logs: [], total: 0 } },
      filter: async (page, t) => {
        await page.getByPlaceholder(t.ui.logs.search).fill("nothing like this");
        await page.keyboard.press("Enter");
      },
    },
    {
      name: "错误", path: paths.errors(), key: "GET /api/v2/errors", matches: (r) => r.query.has("state"), change: { items: [] },
      filter: (page, t) => page.getByRole("button", { name: t.ui.errors.states.known }).click(),
    },
    {
      name: "发送记录", path: paths.notify("sent"), key: "GET /api/v2/notify/deliveries", matches: (r) => r.query.has("status"), change: { data: [], total: 0 },
      filter: (page, t) => page.getByRole("button", { name: t.notifications.deliveries.statusLabel.abandoned, exact: true }).click(),
    },
  ];
  for (const c of cases) {
    test(c.name, async ({ page, app, backend, t }) => {
      when(backend, c.key, c.matches, c.change);
      await app.open(c.path);
      await expect(page.getByText(t.ui.states.noMatch)).toHaveCount(0);
      await c.filter(page, t);
      await expect(page.getByText(t.ui.states.noMatch)).toBeVisible();
      await page.getByRole("button", { name: t.ui.states.clearFilters }).click();
      await expect(page.getByText(t.ui.states.noMatch)).toHaveCount(0);
    });
  }
});
