/**
 * 精简安装（只有主控、网页、Agent，没有采集器与 ClickHouse）：后端给 not_installed。
 * 整页靠遥测的只说一次「没有装」，别的页里靠遥测的那几块各说一句；都不说成没有数据、没取到、还没上报，也不给点了没用的重试。
 * 装了而现在没有数据的（absent）是另一回事，不说成没有装。
 */
import type { components } from "@/types/api.gen";
import { paths } from "@/ui/paths";
import { sessionData } from "../data/session";
import { TRACE_ID } from "../data/telemetry";
import { NEW_ERROR } from "../data/errors";
import { infraData, PROBLEM_POD } from "../data/infra";
import type { FakeBackend } from "../support/backend";
import { Failure, type RouteKey } from "../support/routes";
import { expect, test } from "../support/test";

type Freshness = components["schemas"]["FreshnessResponse"];
type SignalStatus = Freshness["signals"][number]["status"];

/** 四个遥测信号都是这个状态；k8s 照旧 */
function signals(backend: FakeBackend, status: SignalStatus) {
  const fresh = sessionData["GET /api/v2/observe/freshness"];
  const data: Freshness = { ...fresh.data, collectorHealthy: false, signals: fresh.data.signals.map((s) => (s.signal === "k8s" ? s : { signal: s.signal, lagSeconds: 0, status })) };
  backend.on("GET /api/v2/observe/freshness", { ...fresh, data });
}

/** Agent 没接 ClickHouse 时后端的样子：要查 ClickHouse 的回 409 not_configured，从快照读的回 404 no_snapshot；节点只有 CPU、内存（metrics-server） */
function withoutTelemetry(backend: FakeBackend) {
  signals(backend, "not_installed");
  const failing = (status: number, code: string) => (() => new Failure(status, { error: "no telemetry", code } as never)) as never;
  for (const key of ["GET /api/v2/observe/services", "GET /api/v2/observe/services/{namespace}/{name}", "GET /api/v2/observe/logs/histogram", "POST /api/v2/observe/logs/query"] as RouteKey[]) backend.on(key, failing(409, "not_configured"));
  for (const key of ["GET /api/v2/observe/logs/summary", "GET /api/v2/observe/traces/operations"] as RouteKey[]) backend.on(key, failing(404, "no_snapshot"));
  backend.on("GET /api/v2/errors", failing(502, "upstream_unavailable"));

  const nodes = infraData["GET /api/v2/observe/metrics/nodes"];
  const hardware = infraData["GET /api/v2/observe/metrics/hardware"];
  const missing = ["disks", "networks", "temperature", "hardware", "psi", "vmstat", "tcp", "system", "systeminfo"];
  backend.on("GET /api/v2/observe/metrics/nodes", { ...nodes, data: nodes.data.map((n) => ({ ...n, series: null, disks: [], primaryDiskIndex: null, unavailable: missing })) });
  backend.on("GET /api/v2/observe/metrics/hardware", { ...hardware, data: { ...hardware.data, checks: 0, issues: [], rows: [] } });
}

test.afterEach(({ consoleErrors }) => {
  consoleErrors.splice(0, consoleErrors.length, ...consoleErrors.filter((e) => !/Failed to load resource|\[Request\] Error/.test(e)));
});

test.describe("没有装遥测", () => {
  test.beforeEach(({ backend }) => withoutTelemetry(backend));

  const whole: [string, string][] = [
    ["服务", paths.services()], ["依赖图", paths.serviceMap()], ["接入体检", paths.serviceConformance()], ["服务详情", paths.service("shop", "checkout")],
    ["错误", paths.errors()], ["错误详情", paths.error(NEW_ERROR)], ["AI 应用", paths.aiApps()], ["日志", paths.logs()], ["链路", paths.traces()], ["一条链路", paths.trace(TRACE_ID)], ["SLO", paths.slo()],
  ];
  for (const [name, path] of whole) {
    test(`整页靠遥测的只说一次：${name}`, async ({ page, app, t }) => {
      await app.open(path);
      const main = page.locator("#content");
      await expect(main.getByText(t.ui.states.noTelemetryTitle)).toHaveCount(1);
      await expect(main.getByRole("button", { name: t.ui.common.retry })).toHaveCount(0);
    });
  }

  const mixed: [string, string][] = [["总览", paths.home()], ["基础设施", paths.infra()], ["节点详情", paths.node("node-2")], ["容量", paths.capacity()]];
  test("Pod 抽屉的曲线说没有装，其余照常", async ({ page, app, backend, t }) => {
    backend.on("GET /api/v2/observe/metrics/pods/{namespace}/{name}/series", (() => new Failure(502, { error: "failed", code: "upstream_unavailable" })) as never);
    await app.open(paths.resources("pod", { namespace: "shop", name: PROBLEM_POD }));
    const drawer = page.locator(".drawer");
    await expect(drawer.getByText(t.ui.states.noTelemetryShort)).toHaveCount(2);
    await expect(drawer.getByText(t.ui.states.loadFailed)).toHaveCount(0);
  });

  for (const [name, path] of mixed) {
    test(`有别的内容的页，靠遥测的那几块说没有装：${name}`, async ({ page, app, t }) => {
      await app.open(path);
      const main = page.locator("#content");
      const s = t.ui.states;
      await expect(main.getByText(s.noTelemetryShort).first()).toBeVisible();
      for (const text of [s.loadFailed, s.noSnapshot, s.noSnapshotShort, ...Object.values(s.never)]) {
        await expect(main.getByText(text), text).toHaveCount(0);
      }
      await expect(main.getByRole("button", { name: t.ui.common.retry })).toHaveCount(0);
    });
  }

  test("节点照样列出来，点得进去", async ({ page, app }) => {
    await app.open(paths.infra());
    await expect(page.locator("#content").getByRole("link", { name: /node-2/ }).first()).toBeVisible();
  });

  test("顶栏的弹层说没有装，不标黄；变更、资源照常", async ({ page, app, t }) => {
    await app.open(paths.changes());
    await expect(page.locator("#content").getByText(t.ui.states.noTelemetryShort)).toHaveCount(0);
    await page.locator(".top button.live").click();
    const pop = page.locator(".pop");
    await expect(pop.getByText(t.ui.pops.notInstalled)).toHaveCount(5);
    await expect(pop.locator(".dot.warn, .dot.crit")).toHaveCount(0);
  });
});

test("装了、只是还没有数据：不说成没有装", async ({ page, app, backend, t }) => {
  signals(backend, "absent");
  for (const path of [paths.home(), paths.logs(), paths.services()]) {
    await app.open(path);
    await expect(page.locator("#content").getByText(t.ui.states.noTelemetryTitle), path).toHaveCount(0);
    await expect(page.locator("#content").getByText(t.ui.states.noTelemetryShort), path).toHaveCount(0);
  }
});
