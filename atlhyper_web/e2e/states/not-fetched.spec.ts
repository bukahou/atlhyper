/**
 * 附在一块里的一行、弹窗里的选项没取到：写明是哪一样没取到、给重试，不画成没有；取到之后换成原来的样子。
 * 页面主要内容没取到的在 failing.spec.ts 里逐个接口看。
 */
import type { Locator, Page } from "@playwright/test";
import { activeIncident, investigation, resolvedIncidents } from "../data/incidents";
import { defaultData } from "../data";
import { MOCK_NOTIFY_RECEIVERS } from "@/mock/notify";
import { paths } from "@/lib/paths";
import { skipRetryWait } from "../support/retry";
import { Broken, type RouteKey, type Schemas } from "../support/routes";
import type { FakeBackend } from "../support/backend";
import { expect, test } from "../support/test";

const breakDown = (backend: FakeBackend, ...keys: RouteKey[]) => keys.forEach((key) => backend.on(key, () => new Broken()));
const restore = (backend: FakeBackend, key: RouteKey, body: unknown = defaultData[key]) => backend.on(key, body as never);

test.beforeEach(({ page }) => skipRetryWait(page));

test.afterEach(({ consoleErrors }) => {
  // 失败的请求浏览器都会写进控制台，正是这里要造的
  consoleErrors.splice(0, consoleErrors.length, ...consoleErrors.filter((e) => !/Failed to load resource|\[Request\] Error/.test(e)));
});

/** 写着没取到、旁边有重试；点了之后那一句不在了 */
async function retryAway(scope: Locator, text: string, back: () => void, settled: () => Promise<void>) {
  const line = scope.locator(".load-failed").filter({ hasText: text });
  await expect(line).toBeVisible();
  back();
  await line.getByRole("button").click();
  await settled();
  await expect(line).toHaveCount(0);
}

const openDialog = async (page: Page, button: string) => {
  await page.locator("main").getByRole("button", { name: button, exact: true }).first().click();
  return page.getByRole("dialog");
};

test("设置 · 集群：体检没取到时在清单上面说一次，重试就回来", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/environment/clusters";
  breakDown(backend, KEY);
  await app.open(paths.settings("clusters"));
  await retryAway(page.locator("main"), t.ui.states.notFetched.checks, () => restore(backend, KEY), app.settled);
  await expect(page.getByRole("button", { name: t.ui.clusters.openEnvironment }).first()).toBeVisible();
});

test("设置 · 集群：体检取到了、里面没有这个集群（从来没报上来过）时不写没取到", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/environment/clusters", { clusters: [] });
  await app.open(paths.settings("clusters"));
  await expect(page.locator("main .prov .card").first()).toBeVisible();
  await expect(page.getByText(t.ui.states.notFetched.checks)).toHaveCount(0);
});

for (const viewer of ["admin", "viewer"] as const) {
  test.describe(viewer, () => {
    test.use({ viewer });
    test("总览出事时：方案没取到就说不知道有没有在等的，重试就回来", async ({ page, app, backend, t }) => {
      breakDown(backend, "GET /api/v2/plans");
      await app.open(paths.home());
      const hero = page.locator(".g-now");
      await retryAway(hero, t.ui.states.notFetched.plans, () => restore(backend, "GET /api/v2/plans"), app.settled);
      await expect(hero.getByText(t.ui.glance.todo.planWaiting[""])).toBeVisible();
    });
  });
}

test("总览出事时：没有在等的方案，不写没取到", async ({ page, app, backend, t }) => {
  backend.on("GET /api/v2/plans", { plans: [], finishedOmitted: 0, leftover: [] });
  await app.open(paths.home());
  await expect(page.locator(".g-now").getByText(t.ui.home.now.todo)).toBeVisible();
  await expect(page.getByText(t.ui.states.notFetched.plans)).toHaveCount(0);
});

test("通知规则：集群、接收人没取到各写各的，各自重试", async ({ page, app, backend, t }) => {
  const [CLUSTERS, RECEIVERS] = ["GET /api/v2/clusters", "GET /api/v2/notify/receivers"] as const;
  breakDown(backend, CLUSTERS, RECEIVERS);
  await app.open(paths.notify("rule"));
  const dialog = await openDialog(page, t.notifications.rules.add);
  await retryAway(dialog, t.ui.states.connection.clusterUnknown, () => restore(backend, CLUSTERS), app.settled);
  await expect(dialog.getByRole("button", { name: activeIncident.clusterId, exact: true })).toBeVisible();
  await retryAway(dialog, t.ui.states.notFetched.receivers, () => restore(backend, RECEIVERS), app.settled);
  await expect(dialog.getByText(MOCK_NOTIFY_RECEIVERS[0].name, { exact: true })).toBeVisible();
});

test("通知规则的「试一下」：集群没取到时写明，重试取到之后选着现在这个集群", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/clusters";
  breakDown(backend, KEY);
  await app.open(paths.notify("rule"));
  const dialog = await openDialog(page, t.ui.notify.tryIt);
  await retryAway(dialog, t.ui.states.connection.clusterUnknown, () => restore(backend, KEY), app.settled);
  await expect(dialog.getByRole("combobox")).toHaveValue(activeIncident.clusterId);
  await expect(dialog.getByRole("button", { name: t.notifications.rules.matchRun, exact: true })).toBeEnabled();
});

test("新建静默：集群没取到时写没取到，不像只有「全部集群」可选", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/clusters";
  breakDown(backend, KEY);
  await app.open(paths.notify("silence"));
  const dialog = await openDialog(page, t.notifications.silences.add);
  await retryAway(dialog, t.ui.states.connection.clusterUnknown, () => restore(backend, KEY), app.settled);
  await expect(dialog.locator("option", { hasText: activeIncident.clusterId })).toHaveCount(1);
});

test("维护时段限定范围：集群没取到时写没取到", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/clusters";
  breakDown(backend, KEY);
  await app.open(paths.notify("maintenance"));
  const dialog = await openDialog(page, t.ui.maintenance.add);
  await dialog.getByRole("button", { name: t.ui.maintenance.form.narrow }).click();
  await retryAway(dialog, t.ui.states.connection.clusterUnknown, () => restore(backend, KEY), app.settled);
  await expect(dialog.locator("option", { hasText: activeIncident.clusterId })).toHaveCount(1);
});

test("告警条件选哪一种错误：没取到时写没取到，不是一种都没有", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/errors";
  const m = t.ui.notify.cond.modal;
  breakDown(backend, KEY);
  await app.open(paths.notify("cond"));
  const dialog = await openDialog(page, t.ui.notify.cond.add);
  await dialog.locator("select").filter({ hasText: t.ui.notify.cond.kinds.error_group }).selectOption("error_group");
  await app.settled();
  await retryAway(dialog, t.ui.states.notFetched.errors, () => restore(backend, KEY), app.settled);
  await expect(dialog.locator("select").filter({ hasText: m.errorPick }).locator("option")).not.toHaveCount(1);
});

test("转交事件：能接手的人没取到时写没取到", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/users/assignable";
  breakDown(backend, KEY);
  await app.open(paths.incident(activeIncident.id));
  const dialog = await openDialog(page, t.ui.incidents.owner.handoff);
  await retryAway(dialog, t.ui.states.notFetched.people, () => restore(backend, KEY, { users: [{ id: 2, name: "Bob" }] }), app.settled);
  await expect(dialog.locator("option", { hasText: "Bob" })).toHaveCount(1);
});

test("改复盘：可选的人没取到时写一句，已经指定的人照样写着名字，不变成没人领", async ({ page, app, backend, t }) => {
  const KEY = "GET /api/v2/users/assignable";
  const s = t.ui.incidents.postmortem;
  const written: Schemas["Postmortem"] = {
    autoSkipped: null, groupedWith: "", groupKind: "", linkedTo: "", incidentId: resolvedIncidents[0].id, clusterId: activeIncident.clusterId, status: "draft", required: true, ready: true,
    times: { detectSeconds: 60, notifySeconds: 95, ackSeconds: null, recoverSeconds: 900, lostClosedAt: null },
    sections: { summary: "Checkout was slow for 15 minutes.", impact: "", rootCause: "", recovery: "", improvements: [] },
    actionItems: [{ text: "Raise the pool size", ownerUserId: 2, ownerName: "Bob", link: null }, { text: "Add an index", ownerUserId: null, ownerName: "", link: null }],
    draftedBy: { model: "m1", at: investigation.startedAt, evidenceAt: investigation.evidenceAt, reportId: 301 }, draftStale: false, draftStaleBy: [], edited: true,
    drafting: false, draftError: "", confirmedBy: "", confirmedAt: "", updatedAt: investigation.startedAt,
  };
  backend.on("GET /api/v2/aiops/incidents/{id}/postmortem", written);
  breakDown(backend, KEY);
  await app.open(paths.incident(resolvedIncidents[0].id));
  const card = page.locator("details").filter({ hasText: s.title }).filter({ has: page.locator(".pm") }).last();
  await card.locator("summary").first().click();
  await card.getByRole("button", { name: s.edit, exact: true }).click();
  await app.settled();
  const owner = card.getByLabel(s.owner);
  await expect(owner.first().locator("option:checked")).toHaveText("Bob");
  await expect(owner.last().locator("option:checked")).toHaveText(s.noOwner);
  await retryAway(card, t.ui.states.notFetched.people, () => restore(backend, KEY, { users: [{ id: 2, name: "Bob" }, { id: 3, name: "Carol" }] }), app.settled);
  await expect(owner.first().locator("option:checked")).toHaveText("Bob");
  await expect(owner.last().locator("option")).toHaveCount(3);
});
