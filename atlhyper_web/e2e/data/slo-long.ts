/** SLO 看 30 天、90 天：主控存着的各小时合出来的一档，一天一格。三种样子与别的长历史一样：存满了的、刚装上只有 7 天的、中间关过几天的 */
import type { Handlers, Schemas } from "../support/routes";
import page from "./generated/slo-page.json";
import { DATA_FROM, daysOf, iso, now, type Kept } from "./long-history";
import { sloData } from "./slo";
import { DAY, HOUR, NOW } from "./time";

type Page = Schemas["SLOV2SLODomainsResponseV2"];
type Stored = "30d" | "90d";

const LENGTH: Record<Stored, number> = { "30d": 30, "90d": 90 };
const startOf = (window: Stored) => iso(now - LENGTH[window] * DAY);

/** 顶栏给的（since）或直接点名的（time_range）是不是这两档 */
const storedWindow = (query: URLSearchParams): Stored | null => [query.get("since"), query.get("time_range")].find((w): w is Stored => w === "30d" || w === "90d") ?? null;

/** 目标都按 7 天判，所以表与右边的读数不变；变的是每个网址那一段里的一份 */
export function storedSloPage(window: Stored, kept: Kept): Page {
  const held = daysOf(startOf(window), kept).reduce((hours, d) => hours + d.hours, 0) * HOUR;
  const full = held >= (LENGTH[window] - 1) * DAY;
  return {
    ...(page as Page), window, heldSeconds: full ? null : held, dataFrom: full ? null : iso(DATA_FROM[kept]),
    domains: (page as Page).domains.map((d) => {
      const week = d.targetSummary;
      if (!week) return d;
      const [totalRequests, badRequests] = [week.totalRequests, week.badRequests].map((n) => Math.round((n * held) / (7 * DAY) * (kept === "week" ? 1 : 0.6)));
      return { ...d, summary: { ...week, totalRequests, badRequests, goodRequests: totalRequests - badRequests, availability: 100 - (badRequests / totalRequests) * 100, p95Latency: Math.round(week.p95Latency * 0.8) } };
    }),
  };
}

/** 出错按天的分布：第 40 天前坏了一阵 */
export function storedErrors(host: string, window: Stored, kept: Kept): Schemas["SLODomainErrorsResponse"] {
  const buckets = daysOf(startOf(window), kept).map(({ at, hours }, i) => {
    const ago = Math.round((now - at) / DAY);
    return { from: iso(at), to: iso(Math.min(at + DAY, now)), errors5xx: ago === 40 ? 2600 : ago === 3 ? 1900 : Math.round(30 + 25 * Math.sin(i)), errors4xx: Math.round(60 + 20 * Math.sin(i * 0.7)), requests: 2900 * hours, sharePct: 0 };
  });
  const [total5xx, total4xx, requests] = (["errors5xx", "errors4xx", "requests"] as const).map((k) => buckets.reduce((s, b) => s + b[k], 0));
  const shared = buckets.map((b) => ({ ...b, sharePct: Number(((b.errors5xx / total5xx) * 100).toFixed(1)) }));
  return {
    host, window, from: startOf(window), to: NOW, stepSeconds: DAY, dataFrom: iso(DATA_FROM[kept]), collected: true, buckets: shared, total5xx, total4xx, requests,
    peaks: [...shared].sort((a, b) => b.errors5xx - a.errors5xx).slice(0, 3), target: { windowDays: 7, window: "7d", bad: 4700, sameWindow: false },
    backends: [{ namespace: "shop", service: "web", errors5xx: total5xx, hasTraces: true, traceService: "web" }],
  };
}

/** 还能错多少按天的走势，每点记在那一天的结尾 */
export function storedBudget(host: string, window: Stored, kept: Kept): Schemas["SLOV2SLODomainHistoryResponse"] {
  const history = daysOf(startOf(window), kept).map(({ at }, i) => {
    const errorBudget = Math.max(-40, Math.round(70 + 20 * Math.sin(i * 0.3) - (Math.abs(now - at - 38 * DAY) < 4 * DAY ? 90 : 0)));
    return { timestamp: iso(Math.min(at + DAY, now)), availability: 99.95, p95Latency: 240, p99Latency: 420, rps: 31, errorRate: 0.05, errorBudget };
  });
  return { host, windowDays: 7, stepSeconds: DAY, history };
}

/** 存着的没有平均延迟、没有按方法的分布，状态码只分三类 */
export function storedLatency(domain: string): Schemas["SLOV2LatencyDistributionResponse"] {
  return {
    domain, totalRequests: 6_000_000, p50LatencyMs: 62, p95LatencyMs: 240, p99LatencyMs: 420, avgLatencyMs: null, estimated: false, methods: [],
    statusCodes: [{ code: "2xx/3xx", count: 5_990_000 }, { code: "4xx", count: 5600 }, { code: "5xx", count: 4400 }],
    buckets: [25, 50, 100, 250, 500, 1000, 2500].map((le, i) => ({ le, count: [900_000, 1_900_000, 1_800_000, 1_110_000, 230_000, 50_000, 10_000][i], inf: false })),
    backends: [{ namespace: "shop", service: "web", pageService: "web", requests: 6_000_000, errors5xx: 4400, sharePct: 100 }],
  };
}

const LIST = "GET /api/v2/slo/domains/v2";
const ERRORS = "GET /api/v2/slo/domains/errors";
const HISTORY = "GET /api/v2/slo/domains/history";
const LATENCY = "GET /api/v2/slo/domains/latency";

/** 顶栏选了 90 天的由主控存着的给，别的照旧 */
export const sloKept = (kept: Kept) =>
  ({
    [LIST]: ({ query }) => { const w = storedWindow(query); return w ? storedSloPage(w, kept) : sloData[LIST]; },
    [ERRORS]: ({ query }) => { const w = storedWindow(query); return w ? storedErrors(query.get("host") ?? "", w, kept) : sloData[ERRORS]; },
    [HISTORY]: ({ query }) => { const w = storedWindow(query); return w ? storedBudget(query.get("host") ?? "", w, kept) : sloData[HISTORY]; },
    [LATENCY]: ({ query }) => (storedWindow(query) ? storedLatency(query.get("domain") ?? "") : sloData[LATENCY]),
  }) satisfies Handlers;
