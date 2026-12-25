/** 总览的简报与每页顶上那句结论 */
import type { Handlers, Schemas } from "../support/routes";
import { activeIncident } from "./incidents";
import { ago, HOUR, MINUTE, NOW, rise, wave } from "./time";

const insight = (scope: string, tone: Schemas["Insight"]["tone"], headline: Schemas["InsightPhrase"], detail: Schemas["InsightPhrase"][] = [], actions: Schemas["InsightAction"][] = []): Schemas["Insight"] => ({ scope, tone, headline, detail, actions });

const kpiWindow = { minutes: 5, from: ago(5 * MINUTE), to: NOW };

export const insightsData = {
  "GET /api/v2/overview/brief": {
    window: { minutes: 60, from: ago(HOUR), to: NOW },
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
    minutes: Array.from({ length: 60 }, (_, i) => ago((59 - i) * MINUTE)),
    kpis: [
      { key: "rps", value: 128.4, valueWindow: kpiWindow, unit: "rps", tone: "ok", note: { code: "kpi.steady", params: {} }, series: wave(60, 126, 9) },
      { key: "error_rate", value: 2.31, valueWindow: kpiWindow, unit: "percent", tone: "warn", note: { code: "kpi.up", params: { pct: 180 } }, series: rise(60, 0.4, 2.2, 22) },
      { key: "p95", value: 1240, valueWindow: kpiWindow, unit: "ms", tone: "crit", note: { code: "kpi.up", params: { pct: 312 } }, series: rise(60, 220, 1180, 20) },
      { key: "risk", value: 78, valueWindow: kpiWindow, unit: "score", tone: "crit", note: { code: "kpi.risk_top", params: { name: "checkout" } }, series: rise(60, 12, 76, 21) },
    ],
    unavailable: [],
  },
  "GET /api/v2/insights/incidents": insight("incidents", "crit", { code: "incidents.active", params: { count: 1, subject: "checkout" } }, [{ code: "incidents.recurring", params: { name: "checkout", count: 3 } }], [{ code: "view_incident", target: { kind: "incident", ref: "inc-1001", name: "checkout" } }]),
  "GET /api/v2/insights/services": insight("services", "crit", { code: "services.unhealthy", params: { total: 5, bad: 2, worst: "checkout", status: "slow" } }, [{ code: "services.others_ok", params: { count: 3 } }], [{ code: "view_service", target: { kind: "service", ref: "shop/checkout", name: "checkout" } }]),
  "GET /api/v2/insights/map": insight("map", "crit", { code: "map.trouble", params: { count: 1, first: "checkout" } }, [{ code: "map.busiest", params: { source: "web", target: "catalog", rps: 82.5 } }]),
  "GET /api/v2/insights/service": insight("service", "crit", { code: "service.slow", params: { p95Ms: 1240, errorPct: 2.3 } }, [{ code: "service.vs_usual", params: { times: 5.2, usualMs: 410 } }, { code: "service.time_in", params: { callee: "orders-db", pct: 71 } }]),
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
