/**
 * 地址里带参数的页面：构建时每个只有一份，参数由主控按地址填进去。直接打开、刷新、从列表点进去、后退都要认得出是哪一个；
 * 地址里写了什么都只能当成一个名字。
 */
import { AI_CALL } from "./data/ai";
import { NEW_ERROR } from "./data/errors";
import { ACTIVE_INCIDENT } from "./data/incidents";
import { CACHE } from "./data/middleware";
import { conversations } from "./data/session";
import { TRACE_ID } from "./data/telemetry";
import type { RouteKey } from "./support/routes";
import { expect, test } from "./support/test";
import { paths } from "@/lib/paths";

const conversation = String(conversations[0].id);

interface ParamPage {
  name: string;
  path: string;
  /** 从哪一页点进来：那一页上有到 path 的链接 */
  from: string;
  /** 链接在点开的一行里：先点它 */
  opens?: string;
  /** 这一页取数时带的参数 */
  asks: [RouteKey, Record<string, string>];
}

const PAGES: ParamPage[] = [
  { name: "事件详情", path: paths.incident(ACTIVE_INCIDENT), from: paths.incidents(), asks: ["GET /api/v2/aiops/incidents/{id}", { id: ACTIVE_INCIDENT }] },
  { name: "服务详情", path: paths.service("shop", "checkout"), from: paths.services(), asks: ["GET /api/v2/observe/services/{namespace}/{name}", { namespace: "shop", name: "checkout" }] },
  { name: "错误详情", path: paths.error(NEW_ERROR), from: paths.errors(), asks: ["GET /api/v2/errors/{fingerprint}", { fingerprint: NEW_ERROR }] },
  { name: "中间件的一套", path: paths.middleware(CACHE), from: paths.middleware(), asks: ["GET /api/v2/observe/middleware/history", {}] },
  { name: "节点详情", path: paths.node("node-2"), from: paths.infra(), asks: ["GET /api/v2/observe/metrics/nodes/{name}", { name: "node-2" }] },
  { name: "外面的机器", path: paths.machine("backup-01"), from: paths.infra(), asks: ["GET /api/v2/machines/{id}", { id: "m-backup-01" }] },
  { name: "资源清单", path: paths.resources("pod"), from: paths.infra(), asks: ["GET /api/v2/pods", {}] },
  { name: "一条链路", path: paths.trace(TRACE_ID), from: paths.traces(), opens: ".op-table .tr-btn", asks: ["GET /api/v2/observe/traces/{id}", { id: TRACE_ID }] },
  { name: "一次大模型调用", path: paths.aiCall(AI_CALL.traceId, AI_CALL.spanId, AI_CALL.service), from: paths.aiApps(), asks: ["GET /api/v2/genai/calls/{traceId}/{spanId}", { traceId: AI_CALL.traceId, spanId: AI_CALL.spanId }] },
  { name: "一次对话", path: paths.askConversation(conversation), from: paths.ask(), asks: ["GET /api/v2/ai/conversations/{id}/messages", { id: conversation }] },
];

for (const { name, path, from, opens, asks: [key, params] } of PAGES) {
  test(`${name}：直接打开、刷新、点进去、后退`, async ({ page, app, backend }) => {
    let loads = 0;
    page.on("load", () => loads++);
    const asked = () => backend.callsTo(key).map((c) => c.params);
    const onThisPage = async () => {
      await app.settled();
      expect(new URL(page.url()).pathname).toBe(new URL(path, page.url()).pathname);
      expect(asked().length, "取了数").toBeGreaterThan(0);
      for (const got of asked()) expect(got).toEqual(params);
      backend.calls.splice(0);
    };

    await page.goto(path);
    await onThisPage();
    await page.reload();
    await onThisPage();
    expect(loads).toBe(2);

    await app.open(from);
    if (opens) await page.locator(opens).first().click();
    backend.calls.splice(0);
    await page.locator(`a[href="${path}"]`).first().click();
    await page.waitForURL(`**${path}`);
    await onThisPage();
    await page.goBack();
    await page.waitForURL(`**${from}`);
    await app.settled();
    await page.goForward();
    await page.waitForURL(`**${path}`);
    await app.settled();
    expect(loads, "点进去、后退、前进都不重新加载网页").toBe(3);
  });
}

test("同一种页面换一个：从 Pod 的清单点到 Deployment 的，再退回来", async ({ page, app, backend }) => {
  await app.open(paths.resources("pod"));
  backend.calls.splice(0);
  await page.locator(`a[href="${paths.resources("deployment")}"]`).first().click();
  await page.waitForURL(`**${paths.resources("deployment")}`);
  await app.settled();
  expect(backend.callsTo("GET /api/v2/deployments").length).toBeGreaterThan(0);
  expect(backend.callsTo("GET /api/v2/pods")).toEqual([]);
  await page.goBack();
  await page.waitForURL(`**${paths.resources("pod")}`);
});

const HOSTILE: Record<string, string> = {
  收掉脚本再开一段: `</script><script>window.pwned=1</script>`,
  收掉引号: `"]);window.pwned=1;//`,
  收掉里层引号: `\\"]}"]);window.pwned=1;//`,
  标签: `<img src=x onerror=window.pwned=1>`,
  反引号与美元: "`${window.pwned=1}`$L1",
  中文与标点: "结账服务：v2（灰度）.a%2Fb/c",
};

for (const [what, id] of Object.entries(HOSTILE)) {
  test(`地址里写着别的东西也只是一个名字：${what}`, async ({ page, app, backend }) => {
    await app.open(`/incidents/${encodeURIComponent(id)}`);
    expect(await page.evaluate(() => (window as unknown as { pwned?: number }).pwned)).toBeUndefined();
    const ids = backend.callsTo("GET /api/v2/aiops/incidents/{id}").map((c) => c.params.id);
    expect(ids.length).toBeGreaterThan(0);
    expect(new Set(ids)).toEqual(new Set([id]));
  });
}

test("资源清单的地址写错了类型：写没有这个页面，给回总览的出口", async ({ page, app, backend, t }) => {
  for (const kind of ["deployments", "constructor"]) {
    backend.calls.splice(0);
    await app.open(`/infra/resources/${kind}`);
    await expect(page.getByRole("heading", { name: t.ui.notFound.title })).toBeVisible();
    await expect(page.getByRole("link", { name: t.ui.notFound.home })).toHaveAttribute("href", paths.home());
    expect(backend.callsTo("GET /api/v2/namespaces"), "不为一个没有的类型取数").toEqual([]);
  }
});
