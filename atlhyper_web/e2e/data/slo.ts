/** 对外入口：目标、曲线、出错来源、外部探测 */
import type { Handlers, Schemas } from "../support/routes";
import { ago, DAY, HOUR, MINUTE, NOW, rise, wave } from "./time";

export const HOST = "shop.example.com";

const metrics = (availability: number, p95Latency: number): Schemas["SLOV2SLOMetrics"] => ({ availability, p95Latency, p99Latency: p95Latency * 2, p95Estimated: false, errorRate: 100 - availability, requestsPerSec: 128.4, totalRequests: 462240, goodRequests: Math.round(4622.4 * availability), badRequests: 462240 - Math.round(4622.4 * availability) });
const target: Schemas["SLOV2SLOTargetSpec"] = { availability: 99.9, p95Latency: 300, windowDays: 7 };
const coverage: Schemas["SLOV2SLOBackendCoverage"] = { window: "1h", included: 1, expected: 1, missing: [], basis: "all_backends", unattributed: 0 };
const bars = (n: number, step: number, bad: number[]): Schemas["SLOV2Bar"][] => Array.from({ length: n }, (_, i) => ({ from: ago((n - i) * step), state: bad.includes(i) ? "crit" : "ok" }));

const domain = (host: string, availability: number, p95: number, status: Schemas["SLOV2DomainSLOResponseV2"]["status"], remaining: number, serviceName: string): Schemas["SLOV2DomainSLOResponseV2"] => ({
  domain: host, tls: true, envGroup: "production", summary: metrics(availability, p95), previous: metrics(99.95, 210), targetSummary: metrics(availability, p95), targetWindowCollected: true, partialData: null, target,
  budget: { remainingPct: remaining, allowedEvents: 4622, consumedEvents: 4700, burnRates: [{ window: "1h", rate: status === "critical" ? 6.2 : 0.4, threshold: 14.4, status: status === "critical" ? "warn" : "good" }, { window: "6h", rate: 1.1, threshold: 6, status: "good" }], exhaustHours: null },
  status, errorBudgetRemaining: remaining, bars24h: bars(24, HOUR, status === "critical" ? [22, 23] : []), bars7d: bars(28, 6 * HOUR, status === "critical" ? [27] : []), coverage, targetCoverage: { ...coverage, window: "7d" }, burnCoverage: [],
  services: [{ serviceKey: `shop/${serviceName}:80`, serviceName, servicePort: 80, namespace: "shop", paths: ["/"], ingressName: "shop", current: metrics(availability, p95), targetSummary: metrics(availability, p95), target: null, status, errorBudgetRemaining: remaining }],
});

const buckets: Schemas["SLOErrorBucket"][] = Array.from({ length: 30 }, (_, i) => ({ from: ago((30 - i) * 2 * MINUTE), to: ago((29 - i) * 2 * MINUTE), errors5xx: i > 10 ? 180 : 4, errors4xx: 12, requests: 15400, sharePct: i > 10 ? 4.7 : 0.1 }));

const probe = (host: string, state: Schemas["ProbeItem"]["state"], tag: Schemas["ProbeItem"]["tag"], daysLeft: number): Schemas["ProbeItem"] => ({
  host, envGroup: "production", path: "/", expect: "2xx", state, consecutiveFailures: 0, failAfter: 3, bars: Array.from({ length: 48 }, (_, i) => ({ from: ago((48 - i) * 30 * MINUTE), state: i === 46 && tag !== "reachable" ? "partial" : "ok" })), last: { at: ago(30), scheme: "https", statusCode: 200, errorType: "", phasesMs: { dns: 3, connect: 11, tls: 24, ttfb: 142 }, totalMs: 180 }, cert: { notAfter: ago(-daysLeft * DAY), daysLeft, renewing: false, expiring: daysLeft < 14 }, tag,
});

export const sloData = {
  "GET /api/v2/slo/domains/v2": {
    window: "1h", windowNote: "", windowOptions: [1, 7, 30], domains: [domain(HOST, 99.41, 690, "critical", 0, "web"), domain("api.example.com", 99.97, 180, "healthy", 71.2, "catalog"), domain("docs.example.com", 100, 42, "healthy", 100, "docs")],
    summary: { totalServices: 3, totalDomains: 3, healthyCount: 2, warningCount: 0, criticalCount: 1, avgAvailability: 99.79, avgErrorBudget: 57.1, totalRps: 171.2, passing: 2, total: 3, judged: 3, noData: 0, notCollected: 0, tooEarly: 0, dataSpanSeconds: null, windowDays: 7, tightestBudget: { host: HOST, value: 0 }, slowest: { host: HOST, value: 690 } },
  },
  "GET /api/v2/slo/domains/history": { host: HOST, windowDays: 7, stepSeconds: 120, history: rise(30, 210, 680, 10).map((p95, i) => ({ timestamp: ago((29 - i) * 2 * MINUTE), availability: i > 10 ? 95.3 : 99.9, p95Latency: Math.round(p95), p99Latency: Math.round(p95 * 2), rps: wave(30, 128, 9)[i], errorRate: i > 10 ? 4.7 : 0.1, errorBudget: Math.max(0, 60 - i * 3) })) },
  "GET /api/v2/slo/domains/errors": { host: HOST, window: "1h", from: ago(HOUR), to: NOW, stepSeconds: 120, collected: true, buckets, total5xx: 3464, total4xx: 360, requests: 462240, peaks: [buckets[14]], target: { windowDays: 7, window: "7d", bad: 4700, sameWindow: false }, backends: [{ namespace: "shop", service: "web", errors5xx: 3190, hasTraces: true, traceService: "web" }, { namespace: "shop", service: "recommendation-engine-worker", errors5xx: 274, hasTraces: true, traceService: "recommendation-engine-worker" }] },
  "GET /api/v2/slo/domains/latency": {
    domain: HOST, totalRequests: 462240, p50LatencyMs: 88, p95LatencyMs: 690, p99LatencyMs: 1380, avgLatencyMs: 160, estimated: false, methods: [{ method: "GET", count: 390120 }, { method: "POST", count: 72120 }], statusCodes: [{ code: "2xx", count: 458416 }, { code: "4xx", count: 360 }, { code: "5xx", count: 3464 }],
    buckets: [25, 50, 100, 250, 500, 1000, 2500].map((le, i) => ({ le, count: [21000, 90000, 180000, 120000, 32000, 14000, 5240][i], inf: false })), backends: [{ namespace: "shop", service: "web", pageService: "web", requests: 462240, errors5xx: 3464, sharePct: 100 }],
  },
  "GET /api/v2/probes": { items: [probe(HOST, "ok", "reachable", 61), probe("api.example.com", "ok", "cert_expiring", 9)], barSeconds: 1800, certWarnDays: 14, reason: "" },
} satisfies Handlers;
