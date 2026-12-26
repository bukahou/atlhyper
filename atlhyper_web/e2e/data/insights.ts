/** 总览的简报与每页顶上那句结论 */
import type { OverviewBrief } from "@/api/insight";
import type { Handlers, Schemas } from "../support/routes";
import { activeIncident } from "./incidents";
import { ago, HOUR, MINUTE, NOW, wave } from "./time";

const insight = (scope: string, tone: Schemas["Insight"]["tone"], headline: Schemas["InsightPhrase"], detail: Schemas["InsightPhrase"][] = [], actions: Schemas["InsightAction"][] = []): Schemas["Insight"] => ({ scope, tone, headline, detail, actions });


export const insightsData = {
  "GET /api/v2/overview/brief": {
    state: "incident",
    pill: "incident",
    since: ago(41 * MINUTE),
    generatedAt: NOW,
    basis: ["traces", "metrics", "logs", "k8s_events"],
    tone: "crit",
    title: { code: "brief.incident_plain", params: { subject: "checkout" } },
    body: [],
    incidentId: "inc-1001",
    lead: { incident: activeIncident, advice: "Roll checkout back to 3.5.5", earlierAt: null },
    others: [],
    othersMore: 0,
    suggestions: [
      { code: "ask.how_to_fix", params: {} },
      { code: "ask.who_else_affected", params: {} },
      { code: "ask.happened_before", params: {} },
    ],
    calm: null,
    unavailable: [],
  },
  "GET /api/v2/insights/incidents": insight("incidents", "crit", { code: "incidents.active", params: { count: 1, subject: "checkout" } }, [{ code: "incidents.recurring", params: { name: "checkout", count: 3 } }], [{ code: "view_incident", target: { kind: "incident", ref: "inc-1001", name: "checkout" } }]),
  "GET /api/v2/insights/services": insight("services", "crit", { code: "services.unhealthy", params: { total: 5, bad: 2, worst: "checkout", status: "slow" } }, [{ code: "services.others_ok", params: { count: 3 } }], [{ code: "view_service", target: { kind: "service", ref: "shop/checkout", name: "checkout" } }]),
  "GET /api/v2/insights/map": insight("map", "crit", { code: "map.trouble", params: { count: 1, first: "checkout" } }, [{ code: "map.busiest", params: { source: "web", target: "catalog", rps: 82.5 } }]),
  "GET /api/v2/insights/service": insight("service", "crit", { code: "service.slow", params: { p95Ms: 1240, errorPct: 2.3, span: HOUR } }, [{ code: "service.vs_usual", params: { times: 5.2, usualMs: 410 } }, { code: "service.time_in", params: { callee: "orders-db", pct: 71 } }]),
  "GET /api/v2/insights/errors": insight("errors", "warn", { code: "errors.some", params: { span: HOUR, kinds: 4, occurrences: 1284 } }, [{ code: "errors.top", params: { service: "checkout", pct: 81.2 } }], [{ code: "view_error", target: { kind: "error", ref: "e1a2b3c4d5e6f701" } }]),
  "GET /api/v2/insights/logs": insight("logs", "warn", { code: "logs.errors", params: { span: HOUR, total: 561157, count: 1290 } }, [{ code: "logs.top_service", params: { service: "checkout", count: 1102 } }]),
  "GET /api/v2/insights/traces": insight("traces", "warn", { code: "traces.errors", params: { service: "checkout", span: HOUR, total: 45210, errorPct: 2.3 } }),
  "GET /api/v2/insights/trace": insight("trace", "crit", { code: "trace.failed", params: { service: "checkout", operation: "SELECT orders" } }, [{ code: "trace.shape", params: { durationMs: 1312, spans: 6, services: 4 } }]),
  "GET /api/v2/insights/infra": insight("infra", "warn", { code: "infra.memory_tight", params: { total: 3, node: "node-2" } }, [{ code: "infra.node_memory", params: { pct: 87.4 } }], [{ code: "view_node", target: { kind: "node", ref: "node-2" } }]),
  "GET /api/v2/insights/node": insight("node", "warn", { code: "node.memory_tight", params: { pct: 87.4 } }, [{ code: "node.pressure_from", params: { pod: "orders-db-0" } }]),
  "GET /api/v2/insights/resource": insight("resource", "crit", { code: "resource.pod_oom", params: { container: "checkout", restarts: 4 } }),
  "GET /api/v2/insights/capacity": insight("capacity", "warn", { code: "capacity.first_volume", params: { namespace: "data", name: "orders-db-data", pct: 81.5, days: 12 } }, [{ code: "capacity.under_requested", params: { count: 2 } }]),
  "GET /api/v2/insights/slo": insight("slo", "crit", { code: "slo.breaching", params: { span: 7 * 24 * HOUR, total: 3, count: 1, host: "shop.example.com" } }, [{ code: "slo.tightest", params: { host: "shop.example.com", pct: 0 } }]),
  "GET /api/v2/insights/slo.domain": insight("slo.domain", "crit", { code: "slo.domain_below", params: { span: 7 * 24 * HOUR, availability: 99.41, target: 99.9 } }, [{ code: "slo.domain_errors_from", params: { pct: 92.1, service: "checkout" } }]),
} satisfies Handlers;

/** 平时的简报：没有出事 */
export const calmBrief = {
  ...insightsData["GET /api/v2/overview/brief"],
  state: "calm" as const,
  pill: "all_clear" as const,
  tone: "ok" as const,
  incidentId: null,
  lead: null,
  since: null,
  title: { code: "brief.calm" as const, params: {} },
  body: [{ code: "brief.scope" as const, params: { services: 5, hosts: 3, nodes: 3 } }],
  calm: {
    kpis: [
      { key: "rps" as const, value: 2.3, unit: "rps" as const, of: "" as const, tone: "ok" as const, note: { code: "kpi.same" as const, params: {} } },
      { key: "failed" as const, value: 0, unit: "count" as const, of: "" as const, tone: "ok" as const, note: { code: "kpi.failed_of" as const, params: { minutes: 5, count: 690 } } },
      { key: "p95" as const, value: 91, unit: "ms" as const, of: "" as const, tone: "ok" as const, note: { code: "kpi.hour_ms" as const, params: { lowMs: 40, highMs: 110 } } },
      { key: "node" as const, value: 42, unit: "percent" as const, of: "memory" as const, tone: "ok" as const, note: { code: "kpi.node_ok" as const, params: { node: "node-2" } } },
    ],
    curve: {
      window: { minutes: 60, from: ago(HOUR), to: NOW },
      minutes: Array.from({ length: 60 }, (_, i) => ago((60 - i) * MINUTE)),
      p95Ms: wave(60, 75, 20).map((v, i) => (i >= 39 && i <= 41 ? 320 - (i - 39) * 10 : v)),
      usual: { lowMs: 40, highMs: 110 },
      peak: { at: ago(21 * MINUTE), ms: 320, minutes: 3, back: true },
      releases: [{ at: ago(25 * MINUTE), name: "shop" }],
    },
    last7d: 3,
    watch: { items: [], more: 0, missing: [], outdated: false } as NonNullable<OverviewBrief["calm"]>["watch"],
  },
};
