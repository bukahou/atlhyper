/** 服务：列表、依赖图、详情各页签、接入体检 */
import { storedService } from "./long-history";
import type { Handlers, Schemas } from "../support/routes";
import { ordersRef } from "./middleware";
import { checkoutRelease, image } from "./changes";
import { ago, DAY, HOUR, lastHour, MINUTE, NOW, rise, timeline, wave } from "./time";

type Row = Schemas["ServiceRow"];

const service = (name: string, rps: number, p95Ms: number, errorPct: number, code: string, tone: Schemas["ViewStatus"]["tone"], over: Partial<Row> = {}): Row => ({
  environment: "prod", distinguishBy: "", incidentId: "", release: null, alsoServices: [], name, namespace: "shop", traced: true, rps, errorPct, p50Ms: p95Ms * 0.4, p95Ms, p99Ms: p95Ms * 1.6, sampling: null, outside: null,
  k8s: { namespace: "shop", kind: "Deployment", workload: name, basis: "pod" }, pods: { ready: 3, total: 3 }, series: { rps: wave(30, rps, rps * 0.1), p95Ms: code === "slow" ? rise(30, 230, p95Ms, 10) : wave(30, p95Ms, p95Ms * 0.1) }, status: { tone, code },
  errorsHigh: code === "failing", latencyHigh: code === "slow", ...over,
});

/** cart 发布之后变慢了，还没到报警的程度 */
export const cartRelease: Schemas["ReleaseOutcome"] = { namespace: "shop", name: "cart", environment: "prod", at: ago(70 * MINUTE), state: "still_worse", minutes: 0, worse: [{ kind: "slower", metric: "p95Ms", before: 52, after: 193, usual: null, minutes: 30, settled: null }], switching: null };

export const services: Row[] = [
  service("checkout", 42.5, 1240, 2.31, "slow", "crit", { incidentId: "inc-1001" }),
  service("web", 128.4, 690, 1.12, "affected", "warn"),
  service("cart", 31.2, 193, 0.02, "release_worse", "warn", { release: cartRelease }),
  service("catalog", 82.5, 96, 0.08, "ok", "ok"),
  service("recommendation-engine-worker", 6.4, 310, 0, "ok", "ok"),
];

/** 几个正常、不正常、还说不准（后端数好的那一份） */
export const healthOf = (rows: Row[]): Schemas["ServiceListView"]["facets"]["health"] => {
  const count = (...tones: string[]) => rows.filter((r) => tones.includes(r.status.tone)).length;
  return { ok: count("ok"), bad: count("warn", "crit"), unknown: count("unknown") };
};

/** 这几行合成应用 shop 的一块（合计取 web 收的） */
export const appsOf = (rows: Row[]): Schemas["ServiceApp"][] => rows.length === 0 ? [] : [{
  app: "shop", outside: false, envGroup: "production", environments: [...new Set(rows.map((r) => r.environment))].sort(), namespaces: [...new Set(rows.map((r) => r.namespace))].sort(), singles: false,
  tone: rows.some((r) => r.status.tone === "crit") ? "crit" : rows.some((r) => r.status.tone === "warn") ? "warn" : "ok", troubled: healthOf(rows).bad, unknown: healthOf(rows).unknown,
  total: { rps: 128.4, errorPct: 1.12, p95Ms: 690, entries: ["web"], series: wave(30, 128, 12) }, services: rows,
}];

const untraced = service("legacy-mailer", 0, 0, 0, "unknown", "unknown", { traced: false, environment: "", series: { rps: [], p95Ms: [] }, pods: { ready: 1, total: 1 }, alsoServices: ["legacy-mailer-metrics"] });

const range = (metric: string, unit: Schemas["MetricRange"]["unit"], baseline: number, low: number, high: number): Schemas["MetricRange"] => ({ metric, unit, baseline, low, high, learning: false, samples: 400, learnAfter: 100 });

const call = (name: string, type: "service" | "database", timeSharePct: number, p95Ms: number, over: Partial<Schemas["ServiceCall"]> = {}): Schemas["ServiceCall"] => ({ name, namespace: type === "database" ? "data" : "shop", type, rps: 40, avgMs: p95Ms / 2, errorPct: 0.4, p95Ms, timeSharePct, basis: "caller", calleeCalls: null, calleeErrorPct: null, calleeP95Ms: null, mismatch: "", ...over });

export const event = (reason: string, kind: string, namespace: string, name: string, severity: Schemas["EventLog"]["severity"], message: string, minutesAgo: number): Schemas["EventLog"] => ({
  category: "", clusterId: "demo", count: 3, eventTime: ago(minutesAgo * MINUTE), kind, message, name, namespace, node: "node-2", reason, severity, source: "kubelet", time: ago((minutesAgo + 10) * MINUTE),
});

const steps = Array.from({ length: 30 }, (_, i) => ago((29 - i) * 2 * MINUTE));

export const checkoutDetail: Schemas["ServiceDetailView"] = {
  environments: [{ name: "prod", current: true }, { name: "staging", current: false }], environmentRequired: false, viaK8sService: null, seenInTraces: true, release: null, window: lastHour, operationsFrom: null, calleesUnresolved: { peers: 0, calls: 0, errorPct: 0 }, callsTruncated: false, entryHosts: ["shop.example.com"],
  ranges: [range("apm_rps", "rps", 41, 30, 55), range("apm_error_rate", "pct", 0.3, 0, 0.9), range("apm_p99_latency", "ms", 410, 240, 305)],
  usage: { cpu: { pod: "checkout-7d9f8b6c5-x2k4j", pct: 38.2 }, memory: { pod: "checkout-7d9f8b6c5-x2k4j", pct: 71.4 }, tightPct: 85 },
  abnormal: [{ metric: "apm_p99_latency", unit: "ms", current: 1984, baseline: 410 }, { metric: "apm_error_rate", unit: "pct", current: 2.31, baseline: 0.3 }],
  latencyTarget: { host: "shop.example.com", p95Ms: 300 }, service: services[0],
  workload: {
    kind: "deployment", name: "checkout", entity: "shop/deployment/checkout", ready: 3, desired: 3, configMaps: ["checkout-config"], envCount: 14,
    containers: [{ name: "checkout", image: image("checkout", "3.5.6-abc1234"), cpuRequest: "250m", cpuLimit: "1", memoryRequest: "256Mi", memoryLimit: "512Mi", envFromSecrets: ["checkout-secrets"], envs: [{ name: "ORDERS_DB_HOST", value: "orders-db.data.svc.cluster.local" }, { name: "PAYMENT_API_KEY", valueFrom: "secret:checkout-secrets/payment-api-key" }, { name: "LOG_LEVEL", value: "info" }], sidecar: false }, { name: "tls-proxy", sidecar: true, image: "registry.example.com/platform/tls-proxy:1.8.2", cpuRequest: "50m", cpuLimit: "", memoryRequest: "64Mi", memoryLimit: "128Mi", envFromSecrets: [], envs: [] }],
  },
  series: { stepSeconds: 120, at: steps, rps: wave(30, 42, 4), errorPct: rise(30, 0.3, 2.3, 10), p50Ms: rise(30, 90, 480, 10), p95Ms: rise(30, 230, 1200, 10), p99Ms: rise(30, 280, 1950, 10), rpsBand: range("apm_rps", "rps", 41, 30, 55), errorBand: range("apm_error_rate", "pct", 0.3, 0, 0.9), p99Band: range("apm_p99_latency", "ms", 280, 240, 305) },
  operations: [
    { name: "POST /api/v1/orders/{orderId}/payments", requests: 76_680, failed: 3527, rps: 21.3, errorPct: 4.6, p50Ms: 620, p95Ms: 1310, p99Ms: 2100, fewRequests: false },
    { name: "GET /api/v1/orders/{orderId}", requests: 67_680, failed: 68, rps: 18.8, errorPct: 0.1, p50Ms: 38, p95Ms: 92, p99Ms: 160, fewRequests: false },
    { name: "GET /healthz", requests: 8640, failed: 0, rps: 2.4, errorPct: 0, p50Ms: 1, p95Ms: 2, p99Ms: 4, fewRequests: false },
    { name: "GET /api/v1/today", requests: 1, failed: 0, rps: 0, errorPct: 0, p50Ms: 345, p95Ms: 345, p99Ms: 345, fewRequests: true },
  ],
  operationsUnread: false,
  failingOperations: [
    { name: "POST /api/v1/orders/{orderId}/payments", requests: 76_680, failed: 3527, rps: 21.3, errorPct: 4.6, p50Ms: 620, p95Ms: 1310, p99Ms: 2100, fewRequests: false },
    { name: "GET /api/v1/orders/{orderId}", requests: 67_680, failed: 68, rps: 18.8, errorPct: 0.1, p50Ms: 38, p95Ms: 92, p99Ms: 160, fewRequests: false },
  ],
  callers: [call("web", "service", 100, 1240)], callees: [call("orders-db", "database", 71, 980, { middleware: [ordersRef] }), call("cart", "service", 9, 48)],
  events: [event("BackOff", "Pod", "shop", "checkout-7d9f8b6c5-x2k4j", "warning", "Back-off restarting failed container checkout in pod checkout-7d9f8b6c5-x2k4j", 12)],
};

/** 应用 shop 的服务：名字没有要去掉的开头，颜色按出现的先后 */
const COLORED = ["web", "checkout", "catalog", "cart", "recommendation-engine-worker"];
export const identityOf = (name: string, over: Partial<Schemas["ServiceIdentityView"]> = {}): Schemas["ServiceIdentityView"] => ({
  namespace: "shop", name, environment: "prod", app: "shop", outside: false, short: name, shared: false, initial: name[0].toUpperCase(), color: COLORED.indexOf(name) + 1, envGroup: "production", unlabeled: false, ...over,
});

const node = (id: string, kind: Schemas["ServiceMapView"]["nodes"][number]["kind"], tier: Schemas["ServiceMapView"]["nodes"][number]["tier"], depth: number, tone: Schemas["ViewStatus"]["tone"], code: string, over: object = {}): Schemas["ServiceMapView"]["nodes"][number] => ({
  id, kind, tier, depth, name: id, namespace: kind === "database" ? "data" : "shop", environment: "prod", distinguishBy: "", nodeNames: ["node-1", "node-2"], outside: null, incidentId: "", rps: 40, errorPct: 0.3, p95Ms: 120, status: { tone, code },
  identity: kind === "service" ? identityOf(id) : null, mark: kind === "database" ? "DB" : "", ...over,
});
const edge = (source: string, target: string, tone: Schemas["ViewStatus"]["tone"], over: object = {}): Schemas["ServiceMapView"]["edges"][number] => ({ source, target, rps: 30, timeSharePct: 20, tone, onIncidentPath: false, idle: false, ...over });

const summary: Schemas["ConformanceSummary"] = { present: 9, legacy: 2, missing: 3, notApplicable: 2 };
const conformanceBase = { limits: { intervalMinutes: 10, keysLimit: 200, unrecognizedLimit: 50 }, status: "ok" as const, checkedAt: ago(4 * MINUTE), window: { minutes: 60 }, convention: "1.38.0" };
const check = (key: Schemas["ConformanceKey"], group: Schemas["ConformanceItem"]["group"], grade: Schemas["ConformanceGrade"], over: Partial<Schemas["ConformanceItem"]> = {}): Schemas["ConformanceItem"] => ({ key, group, state: grade === "ok" ? "present" : grade, grade, seen: grade === "ok" ? [key] : [], wanted: grade === "ok" ? [] : [key], affects: [], notes: [], ...over });

const runtimeSeries = (base: number, swing: number) => { const v = wave(60, base, swing); return timeline(60, MINUTE, (i) => v[i]); };

const gib = 1024 ** 3;

/** Pod / 工作负载的用量曲线 */
export const usageSeries = (metric: string): Schemas["PodSeriesView"] => {
  const memory = metric === "memory";
  const limit = memory ? gib / 2 : 1;
  const values = memory ? rise(60, 0.44, 0.71, 20) : wave(60, 0.31, 0.06);
  return {
    metric: memory ? "memory" : "cpu", unit: memory ? "bytes" : "cores", limit, request: limit / 4, stepSeconds: 60, freshness: { lastAt: NOW, stale: false },
    throttling: memory ? null : {
      status: "measured", level: "high",
      containers: [{ name: "app", status: "measured", level: "high", pct: 26.4, worstPod: "checkout-7d9f8b6c5-x2k4j", worstPct: 41.2, stoppedSeconds: 312.4 }, { name: "envoy", status: "measured", level: "none", pct: 0, worstPod: "checkout-7d9f8b6c5-x2k4j", worstPct: 0, stoppedSeconds: 0 }],
    },
    points: values.map((ratio, i) => ({ at: ago((59 - i) * MINUTE), value: ratio * limit, max: ratio * limit * 1.1, limitRatio: Math.round(ratio * 1000) / 10, maxLimitRatio: Math.round(ratio * 1100) / 10, pods: 3 })),
  };
};

const profileSummary: Schemas["ProfileSummary"] = { id: "prof-1", kind: "goroutine", environment: "prod", pod: "checkout-7d9f8b6c5-x2k4j", seconds: 0, capturedAt: ago(25 * MINUTE), requestedBy: { kind: "user", name: "admin", planId: "" }, total: { value: 412, unit: "goroutines" }, note: { code: "profile.top_own", params: { function: "orders.(*Repository).ListOrderHistory", pct: 74.2 } }, sizeBytes: 48211 };

export const checkoutReleases: Schemas["ServiceReleases"] = {
  workload: "shop/deployment/checkout", sideMinutes: 30, verdictMinRequests: 100, verdictMinMinutes: 5,
  releases: [{ at: checkoutRelease.at, change: checkoutRelease, compare: { status: "ok", lately: { from: ago(57 * MINUTE), to: ago(52 * MINUTE), partial: false, requests: 6800, errorPct: 0.2, p50Ms: 90, p95Ms: 228, p99Ms: 276 }, before: { from: ago(82 * MINUTE), to: ago(52 * MINUTE), partial: false, requests: 74210, errorPct: 0.3, p50Ms: 90, p95Ms: 230, p99Ms: 410 }, after: { from: ago(52 * MINUTE), to: ago(22 * MINUTE), partial: false, requests: 71004, errorPct: 2.2, p50Ms: 90, p95Ms: 1180, p99Ms: 1950 }, settled: { from: ago(47 * MINUTE), to: ago(22 * MINUTE), partial: false, requests: 59170, errorPct: 2.3, p50Ms: 90, p95Ms: 1190, p99Ms: 1960 }, switching: { minutes: 5, requests: 11834, failed: 201 }, verdict: { status: "worse", metrics: [{ metric: "p99Ms", after: 1950, high: 520, worse: true, already: false, blip: false, byChance: false, slight: false, daily: false, mix: false }, { metric: "errorPct", after: 2.2, high: 0.9, worse: true, already: false, blip: false, byChance: false, slight: false, daily: false, mix: false }] } } }],
};

/** 跑在外面的机器上的一个服务：没有 Pod、工作负载、K8s 事件 */
export const outsideService: Row = service("ledger", 3.4, 84, 2.1, "ok", "ok", { namespace: "_outside.shop", pods: null, k8s: null, outside: { machines: ["backup-01", "shop-docker"] } });

export const outsideDetail: Schemas["ServiceDetailView"] = {
  ...checkoutDetail, service: outsideService, workload: null, usage: { cpu: null, memory: null, tightPct: 85 }, events: [], abnormal: [], entryHosts: [], latencyTarget: null,
  environments: [{ name: "prod", current: true }], callers: checkoutDetail.callers.slice(0, 1), callees: [],
};

const tile = (nodeId: string, column: number, rps: number | null = 40): Schemas["ServiceMapBox"]["tiles"][number] => ({ key: nodeId, nodeId, column, guest: false, rps });

/** 一个框：入口 → web → checkout / catalog → 推荐与数据库 */
const boxed = {
    window: lastHour, entryWindowSeconds: 5 * MINUTE, idleAfterSeconds: DAY, boxes: [] as Schemas["ServiceMapBox"][], focus: [] as Schemas["ServiceMapView"]["focus"], hosts: [{ node: "node-1", serviceIds: ["web", "catalog"], troubled: 1 }, { node: "node-2", serviceIds: ["checkout"], troubled: 1 }],
    nodes: [node("shop.example.com", "entry", "entry", 0, "crit", "errors_over_target"), node("web", "service", "edge", 0, "warn", "affected"), node("checkout", "service", "app", 0, "crit", "slow", { incidentId: "inc-1001" }), node("catalog", "service", "app", 0, "ok", "ok"), node("recommendation-engine-worker", "service", "app", 1, "ok", "ok"), node("orders-db", "database", "data", 0, "ok", "ok", { middleware: [ordersRef] })],
    edges: [edge("shop.example.com", "web", "crit", { onIncidentPath: true }), edge("web", "checkout", "crit", { onIncidentPath: true }), edge("web", "catalog", "ok"), edge("catalog", "recommendation-engine-worker", "ok", { idle: true, rps: 0 }), edge("checkout", "orders-db", "warn")],
  };
export const graph: Schemas["ServiceMapView"] = {
  ...boxed,
  focus: ["", "production"].map((envGroup) => ({ envGroup, box: "shop@production", tile: "web" })),
  boxes: [{
    id: "shop@production", title: "shop", outside: false, envGroup: "production", environments: ["prod"], tone: "crit", rps: 40, columns: 4,
    tiles: [tile("shop.example.com", 0, null), tile("web", 1), tile("checkout", 2), tile("catalog", 2), tile("orders-db", 3), tile("recommendation-engine-worker", 3)],
    links: boxed.edges.map((e, i) => ({ source: e.source, target: e.target, edge: i, rps: e.source === "shop.example.com" ? null : e.rps })),
  }],
};

export const servicesData = {
  "GET /api/v2/observe/services": { window: lastHour, seriesStepSeconds: 120, apps: appsOf(services), untraced: [untraced], facets: { health: healthOf(services), namespaces: [{ name: "shop", count: 6 }], environments: [{ name: "prod", count: 5 }] } },
  "GET /api/v2/observe/services/directory": {
    production: "production", environments: [{ group: "production", names: ["prod"], services: 5, openIncidents: 2 }],
    services: [...COLORED.map((name) => identityOf(name)), identityOf("ledger", { namespace: "_outside.shop", outside: true }), identityOf(untraced.name, { namespace: untraced.namespace, environment: "", app: untraced.namespace })],
  },
  "GET /api/v2/observe/services/map": graph,
  "GET /api/v2/observe/services/{namespace}/{name}": checkoutDetail,
  "GET /api/v2/observe/traces/services/{name}/series": ({ params, query }) => storedService(params.name, query.get("namespace") ?? "", query.get("start") ?? ago(90 * DAY), "full"),
  "GET /api/v2/observe/services/{namespace}/{name}/releases": checkoutReleases,
  "GET /api/v2/observe/services/{namespace}/{name}/conformance": {
    ...conformanceBase, service: { namespace: "shop", name: "checkout", environment: "prod" }, environments: ["prod"], summary, truncated: false,
    items: [
      check("service.name", "resource", "ok"), check("service.version", "resource", "ok", { source: "app" }),
      check("deployment.environment.name", "resource", "legacy", { seen: ["deployment.environment"], affects: ["environment_split"] }),
      check("http", "spans", "ok"), check("db", "spans", "legacy", { seen: ["db.statement"], wanted: ["db.query.text"], affects: ["slow_queries"] }),
      check("exception", "errors", "missing", { wanted: ["exception.type", "exception.stacktrace"], affects: ["error_type", "stacktrace", "code_location"] }),
      check("logs", "logs", "ok"), check("messaging", "spans", "not_applicable", { wanted: [], notes: [{ code: "no_messaging", basis: "semconv" }] }),
    ],
    unrecognized: { hidden: false, count: 1, names: [{ name: "app.customer.tier", reason: "custom" }], truncated: false },
  },
  "GET /api/v2/observe/conformance": {
    ...conformanceBase,
    rows: [
      { namespace: "shop", name: "checkout", environment: "prod", summary, missing: ["exception", "messaging", "runtime"], legacy: ["db", "deployment.environment.name"], unrecognized: 1 },
      { namespace: "shop", name: "recommendation-engine-worker", environment: "prod", summary: { present: 5, legacy: 4, missing: 6, notApplicable: 1 }, missing: ["exception", "db", "http", "peer", "logs", "runtime"], legacy: ["service.version", "rpc", "k8s", "code_source"], unrecognized: 7 },
    ],
    complete: [
      { namespace: "shop", name: "gateway", environment: "prod", summary: { present: 12, legacy: 0, missing: 0, notApplicable: 4 }, missing: [], legacy: [], unrecognized: 0 },
      { namespace: "shop", name: "cart", environment: "prod", summary: { present: 13, legacy: 0, missing: 0, notApplicable: 3 }, missing: [], legacy: [], unrecognized: 2 },
    ],
    keys: [{ key: "deployment.environment.name", missing: 0, legacy: 1 }, { key: "db", missing: 1, legacy: 1 }, { key: "exception", missing: 2, legacy: 0 }],
  },
  "GET /api/v2/observe/runtime/{namespace}/{service}": {
    truncatedFrom: null, insight: { scope: "runtime", tone: "ok", headline: { code: "runtime.ok", params: {} }, detail: [{ code: "runtime.goroutines", params: { count: 410 } }, { code: "runtime.pools_ok", params: {} }], actions: [] },
    instrumented: true, reason: "", language: "go", pods: { reporting: 3, total: 3 }, stepSeconds: 60, from: ago(HOUR), to: NOW, goroutines: runtimeSeries(410, 30), heapBytes: runtimeSeries(182000000, 9000000), goroutinesBand: range("runtime_goroutines", "count", 400, 300, 520), heapBytesBand: null, gcPauseP99Ms: 0.42, gcPauseSeries: runtimeSeries(0.4, 0.1),
    pools: [{ name: "orders", used: 14, max: 20, pending: 0, waitP95Ms: 1.2, state: "ok", usedSeries: runtimeSeries(14, 3), pendingSeries: runtimeSeries(0, 0) }], anomalies: [], metrics: ["go.goroutine.count", "db.client.connection.count"],
  },
  "GET /api/v2/profiles": { items: [profileSummary] },
  "GET /api/v2/profiles/{id}": {
    ...profileSummary, namespace: "shop", service: "checkout", top: [{ label: { code: "", raw: "orders.(*Repository).ListOrderHistory" }, value: 306, class: "own" }, { label: { code: "profile.idle_conns", raw: "net/http.(*persistConn).readLoop" }, value: 64, class: "blocked" }],
    tree: { name: "root", value: 412, class: "root", children: [{ name: "net/http.(*conn).serve", value: 348, class: "lib", children: [{ name: "orders.(*Repository).ListOrderHistory", value: 306, class: "own", children: [] }] }, { name: "net/http.(*persistConn).readLoop", value: 64, class: "blocked", children: [] }] },
  },
  "GET /api/v2/observe/metrics/pods/{namespace}/{name}/series": ({ query }) => usageSeries(query.get("metric") ?? ""),
  "GET /api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series": ({ query }) => usageSeries(query.get("metric") ?? ""),
  "GET /api/v2/profiles/targets": { instrumented: true, reason: "", pods: [{ name: "checkout-7d9f8b6c5-x2k4j", ready: true }], kinds: ["cpu", "heap", "goroutine"], cpuSeconds: [10, 30], portName: "pprof" },
  "GET /api/v2/code/changes": { repo: "example-org/checkout", revision: "0000000000000000000000000000000000000001", revisionBasis: "image", method: "release", reason: "", from: ago(6 * HOUR), to: ago(52 * MINUTE), releases: [], commits: [{ sha: "0000000000000000000000000000000000000001", title: "Read the order history when authorizing a payment", author: "alice", at: ago(5 * HOUR), url: "https://github.com/example-org/checkout/commit/1" }] },
} satisfies Handlers;
