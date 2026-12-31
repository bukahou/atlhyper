/** SLO 页：那张表是主控的代码算出来的（service/query/web_fixture_slo_test.go），曲线、出错来源是这里写的 */
import type { Handlers, Schemas } from "../support/routes";
import page from "./generated/slo-page.json";
import calmPage from "./generated/slo-page-calm.json";
import { ago, HOUR, MINUTE, NOW, rise, wave } from "./time";

type Page = Schemas["SLOV2SLODomainsResponseV2"];

export const HOST = "shop.example.com";

const buckets: Schemas["SLOErrorBucket"][] = Array.from({ length: 30 }, (_, i) => ({ from: ago((30 - i) * 2 * MINUTE), to: ago((29 - i) * 2 * MINUTE), errors5xx: i > 10 ? 180 : 4, errors4xx: 12, requests: 15400, sharePct: i > 10 ? 4.7 : 0.1 }));

export const sloData = {
  "GET /api/v2/slo/domains/v2": page as Page,
  "GET /api/v2/slo/domains/history": { host: HOST, windowDays: 7, stepSeconds: 120, history: rise(30, 210, 680, 10).map((p95, i) => ({ timestamp: ago((29 - i) * 2 * MINUTE), availability: i > 10 ? 95.3 : 99.9, p95Latency: Math.round(p95), p99Latency: Math.round(p95 * 2), rps: wave(30, 128, 9)[i], errorRate: i > 10 ? 4.7 : 0.1, errorBudget: Math.max(0, 60 - i * 3) })) },
  "GET /api/v2/slo/domains/errors": { host: HOST, window: "1h", from: ago(HOUR), to: NOW, stepSeconds: 120, dataFrom: null, collected: true, buckets, total5xx: 3464, total4xx: 360, requests: 462240, peaks: [buckets[14]], target: { windowDays: 7, window: "7d", bad: 4700, sameWindow: false }, backends: [{ namespace: "shop", service: "web", errors5xx: 3190, hasTraces: true, traceService: "web" }, { namespace: "shop", service: "recommendation-engine-worker", errors5xx: 274, hasTraces: true, traceService: "recommendation-engine-worker" }] },
  "GET /api/v2/slo/domains/latency": {
    domain: HOST, totalRequests: 462240, p50LatencyMs: 88, p95LatencyMs: 690, p99LatencyMs: 1380, avgLatencyMs: 160, estimated: false, methods: [{ method: "GET", count: 390120 }, { method: "POST", count: 72120 }], statusCodes: [{ code: "2xx", count: 458416 }, { code: "4xx", count: 360 }, { code: "5xx", count: 3464 }],
    buckets: [25, 50, 100, 250, 500, 1000, 2500].map((le, i) => ({ le, count: [21000, 90000, 180000, 120000, 32000, 14000, 5240][i], inf: false })), backends: [{ namespace: "shop", service: "web", pageService: "web", requests: 462240, errors5xx: 3464, sharePct: 100 }],
  },
  "GET /api/v2/probes/config": {
    items: [HOST, "api.example.com", "docs.example.com", "admin.example.com"].map((host) => ({ host, path: "/", expect: "2xx_3xx" as const, intervalSeconds: 30, failAfter: 3, configured: false, updatedBy: "", updatedAt: "" })),
    options: { expects: ["2xx", "2xx_3xx"], intervalMin: 30, intervalMax: 3600, failAfterMin: 1, failAfterMax: 10 },
  },
  "GET /api/v2/probes/{host}/series": {
    host: HOST, window: "1h", bucketSeconds: 120, points: wave(30, 180, 40).map((ms, i) => ({ at: ago((29 - i) * 2 * MINUTE), count: 4, failed: i === 21 ? 1 : 0, unverified: 0, phasesMs: { dns: 3, connect: 11, tls: 24, ttfb: ms - 38 }, totalMs: ms })), count: 120, failed: 1, unverified: 0,
    lastFailure: { at: ago(16 * MINUTE), statusCode: 502, errorType: "", responder: { server: "envoy", contentType: "text/plain", contentTypeMatch: "different", usualContentType: "text/html" } },
  },
} satisfies Handlers;

/** 都达标、没有要去看一眼的 */
export const calmSlo = calmPage as Page;

/** 换掉表里的一个网址（别的照旧） */
export const withDomain = (host: string, change: Partial<Page["domains"][number]>): Page => ({ ...sloData["GET /api/v2/slo/domains/v2"], domains: sloData["GET /api/v2/slo/domains/v2"].domains.map((d) => (d.domain === host ? { ...d, ...change } : d)) });

/** 一个网址从外面打开的结果 */
export const probeOf = (host: string): Schemas["ProbeItem"] => sloData["GET /api/v2/slo/domains/v2"].domains.find((d) => d.domain === host)!.probe!;
