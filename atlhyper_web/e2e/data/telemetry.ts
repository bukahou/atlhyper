/** 日志与链路 */
import { flowOf } from "./flow";
import type { Handlers, Schemas } from "../support/routes";
import { Failure } from "../support/routes";
import { ago, HOUR, lastDay, lastHour, MINUTE, NOW, wave } from "./time";

export const TRACE_ID = "0af7651916cd43dd8448eb211c80319c";

const points = wave(30, 18660, 900).map((v, i) => ({ timestamp: ago((29 - i) * 2 * MINUTE), error: i > 10 ? 60 : 3, warn: 40, info: Math.round(v), other: 0 }));
const total = 561157;

const log = (level: Schemas["LogLevel"], serviceName: string, body: string, secondsAgo: number): Schemas["LogEntry"] => ({
  timestamp: ago(secondsAgo), traceId: level === "error" ? TRACE_ID : "", spanId: level === "error" ? "b7ad6b7169203331" : "", severity: level.toUpperCase(), severityNum: { error: 17, warn: 13, info: 9, other: 0 }[level], level, serviceName, body, scopeName: "app",
  attributes: { "http.request.method": "POST", "http.route": "/api/v1/orders/{orderId}/payments" }, resource: { "service.name": serviceName, "k8s.pod.name": `${serviceName}-7d9f8b6c5-x2k4j`, "k8s.namespace.name": "shop" },
});

export const logs = [
  log("error", "checkout", "payment failed: context deadline exceeded while reading order history", 8),
  log("warn", "recommendation-engine-worker", "model cache is 91% full, evicting the least recently used entries before the next refresh of the ranking features", 14),
  { ...log("info", "web", "request completed", 20), attributes: { method: "GET", path: "/products/42", status: "200", duration_ms: "38" }, request: { method: "GET", path: "/products/42", status: 200, failed: false, durationMs: 38 } },
  log("info", "catalog", '{"msg":"cache refreshed","entries":1204,"took_ms":18}', 31),
];

/** 从容器的标准输出收来的一条：没有服务名，正文要 pod.logs.read */
export const containerLog: Schemas["LogEntry"] = {
  timestamp: ago(44), traceId: "", spanId: "", severity: "WARN", severityNum: 13, level: "warn", serviceName: "", body: "compaction is falling behind, 14 files at level 0", scopeName: "",
  attributes: { "log.iostream": "stderr" }, resource: { "k8s.namespace.name": "database", "k8s.pod.name": "store-0", "k8s.container.name": "store" },
};
export const containerLogs = 1204;

const facet = (value: string, count: number) => ({ value, count });

const span = (spanId: string, parentSpanId: string, serviceName: string, operation: string, offsetMs: number, durationMs: number, depth: number, over: Partial<Schemas["APMSpan"]> = {}): Schemas["APMSpan"] => ({
  timestamp: ago(8), traceId: TRACE_ID, spanId, parentSpanId, spanName: operation, operation, spanKind: "SPAN_KIND_SERVER", serviceName, duration: durationMs * 1e6, durationMs, statusCode: "STATUS_CODE_UNSET", statusMessage: "", resource: { serviceVersion: "3.5.6-abc1234", podName: `${serviceName}-7d9f8b6c5-x2k4j`, nodeName: "node-2", namespaceName: "shop" }, events: [], depth, offsetMs, ...over,
});

const traceSpans: Schemas["APMSpan"][] = [
  span("s1", "", "web", "POST /checkout", 0, 1312, 0, { http: { method: "POST", route: "/checkout", statusCode: 500 } }),
  span("s2", "s1", "cart", "GET /api/v1/carts/{cartId}", 12, 46, 1),
  span("s3", "s1", "checkout", "POST /api/v1/orders/{orderId}/payments", 64, 1230, 1, { http: { method: "POST", route: "/api/v1/orders/{orderId}/payments", statusCode: 500 } }),
  span("s4", "s3", "checkout", "authorize payment", 70, 1220, 2, { spanKind: "SPAN_KIND_INTERNAL" }),
  span("s5", "s4", "checkout", "SELECT orders", 78, 1001, 3, { spanKind: "SPAN_KIND_CLIENT", statusCode: "STATUS_CODE_ERROR", statusMessage: "context deadline exceeded", db: { system: "postgresql", name: "orders", operation: "SELECT", table: "orders", statement: "SELECT id, total, currency, created_at, updated_at FROM orders WHERE customer_id = $1 ORDER BY created_at DESC" }, error: { type: "context.DeadlineExceeded", message: "context deadline exceeded while reading order history", source: "span_event", stacktrace: "github.com/example-org/checkout/internal/orders.(*Repository).ListOrderHistory\n\t/src/internal/orders/history.go:44" }, events: [{ timestamp: ago(7), name: "exception", attributes: { "exception.type": "context.DeadlineExceeded" } }] }),
  span("s6", "s3", "catalog", "GET /api/v1/catalog/items/{itemId}", 1120, 88, 2),
];

const trace: Schemas["APMTraceDetailView"] = {
  traceId: TRACE_ID, durationMs: 1312, serviceCount: 4, spanCount: 6, hasError: true, focusSpanId: "s5", spans: traceSpans, flow: flowOf(traceSpans, { slowest: "s5", onPath: ["s1", "s3", "s4", "s5"], othersMs: 134 }),
};

const summaryOf = (i: number): Schemas["APMTraceSummary"] => ({
  traceId: i === 0 ? TRACE_ID : `0af7651916cd43dd8448eb211c8032${String(i).padStart(2, "0")}`, rootService: "web", rootOperation: i % 3 === 0 ? "POST /checkout" : "GET /products/{productId}/recommendations", services: ["web", "checkout", "cart"], durationMs: 1312 - i * 61, spanCount: 6 + i, serviceCount: 3, hasError: i % 4 === 0, slowerThanUsual: false, ...(i % 4 === 0 ? { errorType: "context.DeadlineExceeded", errorMessage: "context deadline exceeded while reading order history" } : {}), timestamp: ago(i * 97 + 8),
});

/** 一条查得很碎的链路：同一条查询连着查了 24 次（后端找好、页面合成一行），前后各有别的段 */
export const chattyTrace: Schemas["APMTraceDetailView"] = (() => {
  const query = (id: string, table: string, statement: string, offsetMs: number, durationMs: number, depth = 2) =>
    span(id, "h2", "recommendation-engine-worker", `SELECT ${table}`, offsetMs, durationMs, depth, { spanKind: "SPAN_KIND_CLIENT", db: { system: "postgresql", name: "catalog", operation: "SELECT", table, statement } });
  const repeated = Array.from({ length: 24 }, (_, i) => query(`r${i}`, "recommendation_candidates_by_customer_segment", "SELECT item_id, score, reason, updated_at FROM recommendation_candidates_by_customer_segment WHERE segment_id = $1 AND item_id = $2", 60 + i * 36, 28 + (i % 5) * 2));
  const spans = [
    span("h1", "", "web", "GET /products/{productId}/recommendations", 0, 1040, 0),
    span("h2", "h1", "recommendation-engine-worker", "GET /api/v1/recommendations/{customerId}/products/{productId}/related", 14, 1010, 1),
    query("q1", "customer_segments", "SELECT segment_id FROM customer_segments WHERE customer_id = $1", 20, 34),
    ...repeated,
    query("q2", "catalog_items", "SELECT id, title, price FROM catalog_items WHERE id IN ($1, $2, $3)", 940, 62),
  ];
  return { traceId: TRACE_ID, durationMs: 1040, serviceCount: 2, spanCount: spans.length, hasError: false, focusSpanId: "h1", spans, flow: flowOf(spans, { onPath: ["h1", "h2", ...repeated.map((x) => x.spanId)], othersMs: 96, runs: [{ first: "r0", count: 24, text: "SELECT recommendation_candidates_by_customer_segment", elapsedMs: 864 }] }) };
})();

/** 一条四十多段的请求：真正慢的在第三层，前面是一串各不相同的小步骤 */
export const longTrace: Schemas["APMTraceDetailView"] = (() => {
  const steps = Array.from({ length: 40 }, (_, i) => span(`p${i}`, "l2", "checkout", `prepare step ${i + 1}`, 20 + i * 5, 4, 2, { spanKind: "SPAN_KIND_INTERNAL" }));
  const spans = [
    span("l1", "", "web", "POST /checkout", 0, 2000, 0), span("l2", "l1", "checkout", "POST /api/v1/orders/{orderId}/payments", 10, 1980, 1), ...steps,
    span("l3", "l2", "payments", "POST /api/v1/authorize", 300, 1600, 2), span("l4", "l3", "payments", "SELECT ledger_entries", 320, 1500, 3, { spanKind: "SPAN_KIND_CLIENT" }), span("l5", "l2", "checkout", "publish order.paid", 1950, 20, 2),
  ];
  return { traceId: TRACE_ID, durationMs: 2000, serviceCount: 3, spanCount: spans.length, hasError: false, focusSpanId: "l1", spans, flow: flowOf(spans, { slowest: "l4", onPath: ["l1", "l2", "l3", "l4"], othersMs: 180 }) };
})();

export const telemetryData = {
  "GET /api/v2/observe/logs/summary": { message: "ok", data: { window: lastDay, totalEntries: total, severityCounts: { ERROR: 1290, WARN: 1200, INFO: 558667 }, topServices: [{ service: "web", count: 3012200 }, { service: "checkout", count: 141003 }], latestAt: ago(8), serviceErrors: [{ namespace: "shop", service: "checkout", environment: "prod", count: 1102 }], byNamespace: [{ namespace: "shop", count: total }] } },
  "GET /api/v2/observe/logs/histogram": {
    message: "ok",
    data: { window: lastHour, sources: { app: total - containerLogs, container: containerLogs }, environments: [{ environment: "prod", count: total }], services: [{ service: "web", environment: "prod", count: 3012200, distinguishBy: "" }, { service: "checkout", environment: "prod", count: 141003, distinguishBy: "" }, { service: "recommendation-engine-worker", environment: "prod", count: 88034, distinguishBy: "" }], namespaces: [{ namespace: "shop", count: total }], buckets: [], intervalMs: 120000, points, total, levels: { error: 1290, warn: 1200, info: 558667, other: 0 } },
  },
  "POST /api/v2/observe/logs/query": { message: "ok", data: { logs: [...logs, containerLog], total, facets: { services: [facet("web", 3012200), facet("checkout", 141003)], severities: [facet("INFO", 558667), facet("ERROR", 1290)], scopes: [facet("app", total)] }, window: { from: ago(HOUR), to: NOW }, nextOffset: 50, maxRows: 10000 } },
  "GET /api/v2/observe/traces/overview": { service: "checkout", namespace: "shop", environment: "prod", requests: 45210, errorPct: 2.3, p95Ms: 1240, sampling: null, slowest: { name: "orders-db", type: "database", sharePct: 71 }, services: ["checkout", "web", "catalog", "cart", "recommendation-engine-worker"], environments: [{ name: "prod", count: 45210 }] },
  "GET /api/v2/observe/traces": ({ query }) => {
    const traces = Array.from({ length: 12 }, (_, i) => summaryOf(i));
    if (query.get("problems") !== "true") return { message: "ok", data: { traces, total: 45210, pick: "" } };
    const problems = [...traces.filter((x) => x.hasError), ...traces.filter((x) => !x.hasError).slice(0, 4).map((x) => ({ ...x, slowerThanUsual: true }))];
    return { message: "ok", data: { traces: problems, total: problems.length, pick: "problems" } };
  },
  "GET /api/v2/observe/traces/correlations": { message: "ok", data: { mode: "latency", foregroundCount: 620, backgroundCount: 11800, lowSample: false, thresholdMs: 1000, items: [{ field: "k8s.pod.name", value: "checkout-7d9f8b6c5-x2k4j", fgCount: 570, bgCount: 3900, fgRatio: 0.92, bgRatio: 0.33, lift: 2.8, score: 0.71, impact: "high" }, { field: "service.version", value: "3.5.6-abc1234", fgCount: 612, bgCount: 6100, fgRatio: 0.98, bgRatio: 0.52, lift: 1.9, score: 0.42, impact: "medium" }] } },
  "GET /api/v2/observe/traces/{id}": ({ params }) => (params.id === TRACE_ID ? { message: "ok", data: trace } : new Failure(404, { error: "not found", code: "not_found" })),
} satisfies Handlers;
