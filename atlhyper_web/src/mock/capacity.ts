/**
 * 容量页的演示数据（没有 metrics.read 时整页展示，均为虚构）
 */
import type { CapacityForecastDetail, CapacityForecastList, CapacityParams, CapacityRightsizing, ResourceUse } from "@/api/capacity";

const GiB = 1024 ** 3;
const MiB = 1024 ** 2;
const at = "2026-12-01T03:00:00Z";

export const MOCK_CAPACITY_PARAMS: CapacityParams = {
  historyDays: 30, minDays: 7, horizonDays: 30, warnDays: 30, critDays: 7, alertPct: 85, usageWindowDays: 7, minUsageHours: 24,
  overRatio: 0.5, tightRatio: 0.95, suggestFactor: 1.3, limitFactor: 1.2, memStepBytes: 64 * MiB, cpuStepCores: 0.05,
};

export const MOCK_CAPACITY_FORECASTS: CapacityForecastList = {
  computedAt: at,
  params: MOCK_CAPACITY_PARAMS,
  items: [
    { key: "volume:data:inventory-db-data", kind: "volume", subject: { namespace: "data", name: "inventory-db-data" }, capacityBytes: 20 * GiB, usedBytes: 15.6 * GiB, nowPct: 78, weeklyGrowthPct: 8.9, days: 30, eta: { state: "days", days: 17.3, earliest: "2026-12-14", latest: "2026-12-23" }, tone: "warn" },
    { key: "node_memory:node-06", kind: "node_memory", subject: { namespace: "", name: "node-06" }, capacityBytes: 32 * GiB, usedBytes: 22.7 * GiB, nowPct: 71, weeklyGrowthPct: 1.1, days: 30, eta: { state: "days", days: 184, earliest: "2027-04-12", latest: "" }, tone: "" },
    { key: "volume:observability:clickhouse-data", kind: "volume", subject: { namespace: "observability", name: "clickhouse-data" }, capacityBytes: 100 * GiB, usedBytes: 64 * GiB, nowPct: 64, weeklyGrowthPct: 2.2, days: 30, eta: { state: "days", days: 115, earliest: "2027-02-28", latest: "2027-05-10" }, tone: "" },
    { key: "pod_slots", kind: "pod_slots", subject: { namespace: "", name: "" }, capacityBytes: 192 * GiB, usedBytes: 136 * GiB, nowPct: 71, weeklyGrowthPct: 0.8, days: 12, eta: { state: "days", days: 254, earliest: "2027-06-01", latest: "" }, tone: "" },
    { key: "node_memory:node-03", kind: "node_memory", subject: { namespace: "", name: "node-03" }, capacityBytes: 16 * GiB, usedBytes: 8.3 * GiB, nowPct: 52, weeklyGrowthPct: -0.2, days: 30, eta: { state: "never", days: null, earliest: "", latest: "" }, tone: "" },
  ],
  summary: {
    first: { key: "volume:data:inventory-db-data", days: 17.3 },
    requestedPct: 71,
    requestedBytes: 136 * GiB,
    allocatableBytes: 192 * GiB,
    overRequested: { bytes: 5.5 * GiB, services: 3 },
    underRequested: { count: 2, items: [{ kind: "StatefulSet", namespace: "data", name: "inventory-db" }, { kind: "Deployment", namespace: "shop", name: "checkout" }] },
  },
};

const day = (offset: number) => new Date(Date.UTC(2026, 11, 1 + offset)).toISOString().slice(0, 10);

export const MOCK_CAPACITY_DETAIL: CapacityForecastDetail = {
  item: MOCK_CAPACITY_FORECASTS.items[0],
  history: Array.from({ length: 30 }, (_, i) => ({ day: day(i - 29), value: Math.round((41 + 1.27 * i + (i % 2 ? -0.5 : 0.5)) * 10) / 10 })),
  projection: Array.from({ length: 30 }, (_, i) => {
    const d = i + 1;
    const cap = (v: number) => Math.min(100, Math.round(v * 10) / 10);
    return { day: day(d), value: cap(78 + 1.27 * d), low: cap(78 + 0.95 * d), high: cap(78 + 1.6 * d) };
  }),
  fullAt: "2026-12-18",
  alertLine: 85,
  computedAt: at,
};

const usage = (request: number | null, limit: number | null, p95: number, verdict: ResourceUse["verdict"]): ResourceUse => ({ request, limit, p95, max: p95 * 1.1, verdict });

export const MOCK_CAPACITY_RIGHTSIZING: CapacityRightsizing = {
  computedAt: at,
  params: MOCK_CAPACITY_PARAMS,
  rest: { fine: 29, noData: 2 },
  plans: [],
  items: [
    {
      workload: { kind: "StatefulSet", namespace: "data", name: "inventory-db" }, pods: 1, verdict: "tight", planable: false, planOpen: false, dataHours: 168,
      containers: [{ name: "db", cpu: usage(0.5, 1, 0.12, "fine"), memory: usage(512 * MiB, 512 * MiB, 498 * MiB, "tight") }],
      suggestion: { code: "raise_limit", container: "db", resource: "memory", from: 512 * MiB, to: 640 * MiB, savings: 0 },
    },
    {
      workload: { kind: "Deployment", namespace: "shop", name: "checkout" }, pods: 3, verdict: "under", planable: true, planOpen: false, dataHours: 168,
      containers: [{ name: "app", cpu: usage(0.2, 1, 0.34, "under"), memory: usage(256 * MiB, 512 * MiB, 246 * MiB, "fine") }],
      suggestion: { code: "raise_request", container: "app", resource: "cpu", from: 0.2, to: 0.45, savings: 0 },
    },
    {
      workload: { kind: "Deployment", namespace: "data", name: "search-index" }, pods: 1, verdict: "over", planable: true, planOpen: false, dataHours: 168,
      containers: [{ name: "app", cpu: usage(0.5, 2, 0.4, "fine"), memory: usage(4 * GiB, 4 * GiB, 1.3 * GiB, "over") }],
      suggestion: { code: "lower_request", container: "app", resource: "memory", from: 4 * GiB, to: 1728 * MiB, savings: 4 * GiB - 1728 * MiB },
    },
    {
      workload: { kind: "Deployment", namespace: "shop", name: "catalog" }, pods: 3, verdict: "over", planable: true, planOpen: false, dataHours: 168,
      containers: [{ name: "app", cpu: usage(0.2, 1, 0.15, "fine"), memory: usage(1 * GiB, 1 * GiB, 310 * MiB, "over") }],
      suggestion: { code: "lower_request", container: "app", resource: "memory", from: 1 * GiB, to: 448 * MiB, savings: 3 * (1024 - 448) * MiB },
    },
  ],
};
