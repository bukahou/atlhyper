/** 事件：一起进行中（下单服务变慢，源头是订单库）、几起已恢复的、一轮计划内的 */
import type { Handlers, Schemas } from "../support/routes";
import { checkoutRelease, image } from "./changes";
import { CLUSTER } from "./session";
import { ago, DAY, HOUR, MINUTE, NOW, rise, wave } from "./time";

type Incident = Schemas["AIOpsIncident"];

export const ACTIVE_INCIDENT = "inc-1001";

/** 出了什么事：只写用得到的几样 */
export const what = (kind: Schemas["IncidentWhat"]["kind"], over: Partial<Schemas["IncidentWhat"]> = {}): Schemas["IncidentWhat"] => ({
  kind, signal: "", reason: "", host: "", number: null, operation: null, onlyOperation: false, replicas: null, services: [], behind: null, memory: null, condition: null, days: 0, at: NOW, ...over,
});

const link = (incidentId: string, subjectType: string, subjectNamespace: string, subjectName: string, state: Incident["state"]): Schemas["AIOpsIncidentLinkRef"] => ({
  incidentId, subject: `${subjectNamespace}/${subjectType}/${subjectName}`, subjectType, subjectNamespace, subjectName, state, severity: "high", startedAt: ago(38 * MINUTE), what: what("failing", { signal: "apm_errors", number: { unit: "percent", now: 4.6, usual: 0.3, bound: "about", since: null, times: 0 } }),
});

const incident = (id: string, subjectName: string, startedAgo: number, durationS: number, over: Partial<Incident> = {}): Incident => {
  const subjectNamespace = over.subjectNamespace ?? "shop";
  const subjectType = over.subjectType ?? "service";
  const resolved = over.state !== "incident";
  return {
    id, clusterId: CLUSTER, state: "stable", severity: "high",
    subject: `${subjectNamespace}/${subjectType}/${subjectName}`, subjectType, subjectNamespace, subjectName,
    rootCause: `${subjectNamespace}/${subjectType}/${subjectName}`, peakRisk: 72, peakRiskLevel: "high", riskBasis: "engine",
    startedAt: ago(startedAgo), escalatedAt: null, resolvedAt: resolved ? ago(startedAgo - durationS) : null, closeReason: resolved ? "recovered" : "",
    clearing: null, evidenceGaps: null, durationS, recurrence: 0, lastActiveAt: ago(startedAgo - durationS), activeSeconds: durationS, endedAt: resolved ? ago(startedAgo - durationS) : null, endUnknown: false,
    episodes: 1, roundStartedAt: ago(startedAgo), roundFirstEpisode: 1, summary: "", createdAt: ago(startedAgo),
    source: "detected", conditionId: "", conditionName: "", expected: null, detector: null, postmortemStatus: "none",
    what: null, rootIncidentId: "", root: null, linkedCount: 0, impacted: [], coGroup: null, blamed: null, ownerStatus: "self_recovered", planRecovery: null, plansToVerify: 0, owner: null, ownerVersion: 1, waitingSeconds: null,
    ...over,
  };
};

export const activeIncident = incident(ACTIVE_INCIDENT, "checkout", 41 * MINUTE, 41 * MINUTE, {
  cause: { state: "found", statement: "Release 3.5.6 of checkout reads the order history without a limit", gap: "" },
  state: "incident", severity: "critical", peakRisk: 88, peakRiskLevel: "critical", escalatedAt: ago(36 * MINUTE), resolvedAt: null,
  what: what("slow", {
    signal: "apm_latency", number: { unit: "ms", now: 1240, usual: 230, bound: "most", since: ago(41 * MINUTE), times: 0 }, operation: { name: "GET /orders", sharePercent: 34, now: 2410, usual: 260 }, replicas: { desired: 3, down: 0 },
  }),
  recurrence: 2, ownerStatus: "unclaimed", waitingSeconds: 41 * MINUTE, linkedCount: 1,
  impacted: [link("inc-1002", "service", "shop", "web", "incident")],
});

/** 列表里的那一行：牵连的合成一行，点开逐条列 */
const activeRow: Incident = {
  ...activeIncident,
  folded: [{ ...link(ACTIVE_INCIDENT, "service", "shop", "checkout", "incident"), startedAt: activeIncident.startedAt, what: activeIncident.what, afterSeconds: 0, source: true }, { ...activeIncident.impacted[0], afterSeconds: (3 * MINUTE) / 1000, source: false }],
};

export const plannedIncident = incident("inc-1010", "cart", 6 * HOUR, 7 * MINUTE, {
  what: what("container", { signal: "container_crash", reason: "NotReady", replicas: { desired: 1, down: 1 } }),
  severity: "medium", expected: { kind: "window", label: "Storage network maintenance", labelHidden: false, windowId: 2, until: ago(5 * HOUR), overdueAt: null }, ownerStatus: "not_needed", postmortemStatus: "",
});

export const resolvedIncidents: Incident[] = [
  incident("inc-0990", "checkout", 3 * DAY, 24 * MINUTE, { what: what("failing", { signal: "apm_errors", number: { unit: "percent", now: 40, usual: 0.1, bound: "about", since: null, times: 0 }, operation: { name: "POST /orders", sharePercent: 12, now: 96, usual: 0.1 } }), cause: { state: "found", statement: "The payment client gives up after 100 ms", gap: "" }, owner: { userId: 1, name: "Admin", claimedAt: ago(3 * DAY - 300), awaiting: false, mine: true }, ownerStatus: "claimed", postmortemStatus: "draft" }),
  incident("inc-0982", "orders-db", 5 * DAY, 11 * MINUTE, { what: what("memory_killed", { signal: "container_crash", reason: "OOMKilled", replicas: { desired: 1, down: 1 }, memory: { container: "mysql", limit: "2Gi", restarts: 3, nowBytes: 0, limitBytes: 0, fullFrom: null } }), cause: { state: "partial", statement: "A report query sorts the whole orders table in memory", gap: "which service sends that query" }, subjectType: "statefulset", subjectNamespace: "data", severity: "medium" }),
  incident("inc-0971", "node-3", 6 * DAY, 48 * MINUTE, { what: what("node", { signal: "node_down", reason: "not_ready" }), cause: { state: "none", statement: "", gap: "" }, subjectType: "node", subjectNamespace: "_cluster", ownerStatus: "lost_closed", closeReason: "stale", endUnknown: true, endedAt: null }),
];

export const plannedRepeat: Schemas["PlannedRepeat"] = { expected: plannedIncident.expected!, incidentId: plannedIncident.id, times: 4, objects: 1, ongoing: 0, lastAt: plannedIncident.startedAt, typicalSeconds: 7 * MINUTE };

const listOf = (data: Incident[]) => ({
  message: "ok", data, total: data.length, causesHidden: false, plannedRepeats: [plannedRepeat], repeatedDays: 30, repeatedMin: 3, repeatedAgainDays: 7,
  counts: { expected: 1, all: 4, active: 1, resolved: 3, unowned: 1, postmortemPending: 1, unclear: 1, repeated: 2 },
});

const recovery: Schemas["RecoveryBasis"] = { windowDays: 7, measure: "started_to_recovery", closed: 3, recovering: 0, ongoing: 1, lost: 1, newUsual: 0 };

const entity = (name: string, entityType: string, namespace: string, role: string, risk: number): Schemas["AIOpsIncidentEntity"] => ({
  incidentId: ACTIVE_INCIDENT, entityKey: `${namespace}/${entityType}/${name}`, entityType, namespace, name, rLocal: risk, rFinal: risk, role,
});

const moment = (kind: Schemas["IncidentMoment"]["kind"], at: string, over: Partial<Schemas["IncidentMoment"]> = {}): Schemas["IncidentMoment"] => ({ kind, at, notAfter: false, ref: "", url: "", ...over });

/** 「为什么」只在列表里给，详情另取结论 */
const ofDetail = ({ cause: _cause, ...rest }: Incident) => rest;

export const incidentDetail: Schemas["AIOpsIncidentDetail"] = {
  ...ofDetail(activeIncident),
  expectedRelease: null, showcase: ["slow_request", "repeats"],
  newUsual: null, moments: [moment("started", ago(41 * MINUTE))], investigationState: "found",
  impactsLimit: 20,
  impacts: [
    { entityKey: "shop/service/web", name: "web", environment: "prod", kind: "service", via: "shop/service/checkout", viaName: "checkout", viaEnvironment: "prod", edge: "calls", firstSeen: ago(38 * MINUTE), lastSeen: ago(MINUTE), failedCalls: 1204, peakErrorPct: 6.4, source: "caller_edge" },
    { entityKey: "shop.example.com", name: "shop.example.com", environment: "", kind: "ingress", via: "shop/service/web", viaName: "web", viaEnvironment: "prod", edge: "routes_to", firstSeen: ago(37 * MINUTE), lastSeen: ago(MINUTE), failedCalls: 988, peakErrorPct: 5.1, source: "ingress_slo" },
  ],
  impactsStatus: "ok", impactsUnchecked: [], rootNote: null, recurRule: "reopen", recurWithinSeconds: 30 * MINUTE,
  observation: { periodSeconds: 10 * MINUTE, since: null, closeAt: null },
  previous: { id: "inc-0990", startedAt: ago(3 * DAY), endedAt: ago(3 * DAY - 24 * MINUTE), gapSeconds: 2 * DAY },
  next: null, conditionTarget: null,
  ownerActions: [{ kind: "claim", primary: true, locked: false, permission: null }, { kind: "handoff", primary: false, locked: false, permission: null }],
  similar: { windowDays: 30, count: 2, medianDurationS: 24 * MINUTE, maxDurationS: 48 * MINUTE, measuredCount: 2, lostCount: 0, times: [{ id: "inc-0951", startedAt: ago(12 * DAY), durationS: 48 * MINUTE, endUnknown: false, self: false }, { id: "inc-0990", startedAt: ago(3 * DAY), durationS: 24 * MINUTE, endUnknown: false, self: false }, { id: ACTIVE_INCIDENT, startedAt: activeIncident.startedAt, durationS: activeIncident.activeSeconds, endUnknown: false, self: true }], recent: [{ id: "inc-0990", startedAt: ago(3 * DAY), durationS: 24 * MINUTE, severity: "high", state: "stable", endUnknown: false }, { id: "inc-0951", startedAt: ago(12 * DAY), durationS: 48 * MINUTE, severity: "high", state: "stable", endUnknown: false }] },
  actualRecovery: null,
  verdict: { template: "single", signal: "apm_latency", affected: 1, total: 1, percent: null },
  entities: [entity("checkout", "service", "shop", "root", 88), entity("orders-db-0", "pod", "data", "propagated", 61), entity("node-2", "node", "_cluster", "context", 22)],
  timeline: [],
  headline: { signal: "apm_latency", reason: "", affectedMembers: 1, totalMembers: 1, unavailablePercent: null },
  evidenceStatus: "recorded", subjectPresent: true,
  impact: { desiredReplicas: 3, availableReplicas: 3, restartedPods: 1, restartsTotal: 4, restartWindowSeconds: HOUR },
  evidence: [
    { signal: "apm_latency", reason: "", affectedMembers: 1, detail: "", firstSeen: ago(41 * MINUTE), lastSeen: ago(MINUTE), hits: 40, maxScore: 0.88, usual: null, memory: null },
    { signal: "log_errors", reason: "", affectedMembers: 1, detail: "", firstSeen: ago(39 * MINUTE), lastSeen: ago(2 * MINUTE), hits: 31, maxScore: 0.71, usual: null, memory: null },
  ],
  members: [
    { entityKey: "shop/service/checkout", entityType: "service", namespace: "shop", name: "checkout", role: "root", rFinal: 88, isLead: true, present: true, statusTone: "bad", status: "", restarts: null, ready: "3/3", createdAt: null, createdAfterStart: false },
    { entityKey: "data/pod/orders-db-0", entityType: "pod", namespace: "data", name: "orders-db-0", role: "propagated", rFinal: 61, isLead: false, present: true, statusTone: "ok", status: "Running", restarts: 0, ready: "1/1", createdAt: ago(20 * DAY), createdAfterStart: false },
    { entityKey: "_cluster/node/node-2", entityType: "node", namespace: "_cluster", name: "node-2", role: "context", rFinal: 22, isLead: false, present: true, statusTone: "ok", status: "Ready", restarts: null, ready: "", createdAt: ago(200 * DAY), createdAfterStart: false },
  ],
  timelineView: [
    { at: ago(41 * MINUTE), kind: "created", risk: 54, severity: "medium" },
    { at: ago(38 * MINUTE), kind: "anomaly", detail: "apm_latency", count: 6, firstAt: ago(41 * MINUTE), lastAt: ago(38 * MINUTE) },
    { at: ago(36 * MINUTE), kind: "escalated", risk: 88, severity: "critical" },
  ],
};

/** 计划内的那一起：没有调查，主卡写为什么断 */
export const plannedDetail: Schemas["AIOpsIncidentDetail"] = {
  ...incidentDetail, ...ofDetail(plannedIncident), showcase: [], impacts: [], ownerActions: [], previous: null, similar: null, evidence: [], members: [], entities: [],
  expectedRelease: { at: ago(6 * HOUR + MINUTE), from: "3.5.5-1111111", to: "3.5.6-abc1234" }, investigationState: "none",
  moments: [moment("release", ago(6 * HOUR + MINUTE)), moment("started", ago(6 * HOUR)), moment("recovered", ago(6 * HOUR - 7 * MINUTE)), moment("closed", ago(6 * HOUR - 17 * MINUTE))],
  timelineView: [{ at: ago(6 * HOUR), kind: "created", risk: 54, severity: "medium" }],
};

const spreadRow = (lane: string, name: string, type: string, over: Partial<Schemas["SpreadRow"]>): Schemas["SpreadRow"] => ({
  lane, name, type, service: type === "service" ? { namespace: "shop", name, environment: "prod" } : null, role: "dragged", shape: "band", metric: null, values: [], peak: null, usual: null, from: NOW, to: null, bad: [{ from: over.from ?? NOW, to: over.to ?? null }], lateSeconds: null, replicas: null, failures: 0, peakErrorPct: null, incidentId: "", ...over,
});

const times = Array.from({ length: 40 }, (_, i) => ago((39 - i) * 90));

const lane = (key: string, type: Schemas["ChainLane"]["type"], kind: string, namespace: string, name: string, over: Partial<Schemas["ChainLane"]>): Schemas["ChainLane"] => ({
  key, type, entity: { key: `${namespace}/${kind}/${name}`, kind, namespace, name, present: true }, metric: null, values: [], onsetIndex: null, delayFromRootSeconds: null, role: "propagated", marks: [], current: null, peak: null, health: "problem", note: "no_signal", status: "ok", reason: "", linked: null, ...over,
});

export const chain: Schemas["IncidentChain"] = {
  brief: {
    focusLane: "shop/service/checkout", line: { value: 800, unit: "ms", basis: "condition" },
    impact: [{ code: "incident.impact_requests", params: { count: 1204, pct: 6.4 } }, { code: "incident.impact_latency", params: { toMs: 1240, fromMs: 230 } }],
    nearby: [],
    suspect: { key: "shop/deployment/checkout", namespace: "shop", name: "checkout", at: checkoutRelease.at, beforeSeconds: 11 * MINUTE, from: "3.5.5-1111111", to: "3.5.6-abc1234" },
  },
  timeline: [
    { at: checkoutRelease.at, event: null, change: { ...checkoutRelease, beforeStartSeconds: 11 * MINUTE } },
    ...incidentDetail.timelineView.map((event) => ({ at: event.at, event, change: null })),
  ],
  spread: {
    more: 0, checked: [{ lane: "node/node-2", name: "node-2" }], unchecked: [{ lane: "database/mysql:orders", name: "mysql:orders" }],
    marks: [{ kind: "release", at: checkoutRelease.at, name: "checkout" }, { kind: "found", at: ago(38 * MINUTE), name: "" }, { kind: "notified", at: ago(35 * MINUTE), name: "" }],
    rows: [
      spreadRow("shop/service/checkout", "checkout", "service", { role: "source", shape: "curve", metric: { key: "service.p95", unit: "ms" }, values: rise(40, 230, 1190, 13), peak: 1240, usual: 230, from: times[13] }),
      spreadRow("shop.example.com", "shop.example.com", "ingress", { shape: "curve", metric: { key: "ingress.error_rate", unit: "percent" }, values: rise(40, 0.3, 4.6, 16), peak: 4.7, usual: 0.3, from: times[16], lateSeconds: 270 }),
      spreadRow("data/pod/orders-db-0", "orders-db-0", "pod", { replicas: { desired: 1, down: 1, newVersionDown: false }, from: times[18], to: times[22], lateSeconds: 450 }),
    ],
  },
  incidentId: ACTIVE_INCIDENT, round: null, changesBeforeSeconds: HOUR, emptyReason: "",
  changes: [{ ...checkoutRelease, beforeStartSeconds: 11 * MINUTE }], otherChanges: [],
  changeSummary: [{ code: "changes.deploy_before_onset", params: { minutes: 11, namespace: "shop", name: "checkout", at: checkoutRelease.at } }],
  window: { from: times[0], to: times[39], stepSeconds: 90 }, timestamps: times,
  lanes: [
    lane("shop.example.com", "ingress", "ingress", "shop", "shop.example.com", { metric: { key: "ingress.error_rate", unit: "percent" }, values: rise(40, 0.3, 4.6, 16), onsetIndex: 16, delayFromRootSeconds: 180, note: "onset", current: { value: 4.7, unit: "percent", at: NOW }, entity: { key: "shop.example.com", kind: "ingress", namespace: "shop", name: "shop.example.com", host: "shop.example.com", present: true } }),
    lane("shop/service/checkout", "service", "service", "shop", "checkout", { metric: { key: "service.p95", unit: "ms" }, values: rise(40, 230, 1190, 13), onsetIndex: 13, delayFromRootSeconds: 0, role: "root", note: "onset", current: { value: 1240, unit: "ms", at: NOW }, peak: { value: 1258, unit: "ms", at: ago(6 * MINUTE) } }),
    lane("data/pod/orders-db-0", "pod", "pod", "data", "orders-db-0", { metric: { key: "pod.memory_limit", unit: "percent" }, values: rise(40, 48, 91, 14), onsetIndex: 14, delayFromRootSeconds: 90, note: "killed", marks: [{ index: 22, count: 2, kind: "oom_killed" }], current: { value: 92, unit: "percent", at: NOW } }),
    lane("_cluster/node/node-2", "node", "node", "_cluster", "node-2", { metric: { key: "node.memory", unit: "percent" }, values: wave(40, 84, 3), role: "context", health: "quiet", current: { value: 87, unit: "percent", at: NOW } }),
  ],
};

const evidence: Schemas["LaneEvidence"] = {
  investigationHeld: null, traceFocus: "latency", errorGroup: "", otherErrorGroups: null, errorsReason: "", errorsBasis: "", slowRequests: true, slowOperation: "",
  tracedService: { service: "checkout", namespace: "shop", environment: "prod" }, laneKey: "shop/service/checkout",
  why: { tone: "crit", phrase: { code: "why.root_first", params: {} }, source: "rules" },
  sections: [
    {
      kind: "kv", title: { code: "evidence.service_now", params: {} }, items: [], locked: false, permission: "",
      rows: [
        { label: { code: "kv.rps", params: {} }, value: 42.5, unit: "rps", text: "", tone: "ok" },
        { label: { code: "kv.error_rate", params: {} }, value: 2.3, unit: "percent", text: "", tone: "warn" },
        { label: { code: "kv.p95", params: {} }, value: 1240, unit: "ms", text: "", tone: "crit" },
      ],
    },
    {
      kind: "list", title: { code: "evidence.logs_at_onset", params: {} }, rows: [], locked: false, permission: "",
      items: [{ recorded: true, message: "", tone: "crit", text: { code: "evidence.log_line", params: { body: "query timed out after 1000ms: SELECT id, total FROM orders WHERE customer_id = $1 ORDER BY created_at DESC" } }, sub: { code: "evidence.log_at", params: { at: ago(40 * MINUTE), level: "ERROR" } } }],
    },
  ],
};

const point = (statement: string, basis: string): Schemas["InvestigationPoint"] => ({ statement, basis });

export const investigation: Schemas["IncidentInvestigation"] = {
  conclusion: "found",
  moments: [moment("changed", ago(2 * DAY), { ref: "abc1234", url: "https://github.com/example-org/checkout/commit/abc1234" }), moment("live", ago(52 * MINUTE)), moment("started", ago(41 * MINUTE))],
  status: "done", quickLook: null, errorCode: "", reportId: 301, startedAt: ago(35 * MINUTE), trigger: "state_escalated", durationMs: 184000, structured: true,
  findings: {
    summary: "Order history queries in checkout started scanning the whole table after release 3.5.6 removed the index hint.",
    causes: {
      direct: { statement: "Every order history request scans the whole orders table, so checkout waits on orders-db.", entityKey: "data/pod/orders-db-0", confidence: 0.93, clear: true },
      root: { statement: "Release 3.5.6 of checkout reads the order history without a limit.", entityKey: "shop/service/checkout", confidence: 0.86, clear: true },
      gap: "",
    },
    rootCause: { statement: "直接原因：Every order history request scans the whole orders table, so checkout waits on orders-db。根本原因：Release 3.5.6 of checkout reads the order history without a limit。", entityKey: "shop/service/checkout" },
    confirmed: [point("P95 of checkout rose from 230 ms to 1.2 s eleven minutes after the release.", "P95 stayed at 230 ms before the release and reached 1.2 s within two minutes of it."), point("71% of the request time is spent in SELECT orders.", "In the slowest request, 940 ms of 1.31 s went into that one statement.")],
    ruledOut: [point("The node is not short of CPU.", "Its CPU stayed under 40% the whole time.")],
    open: [point("Whether other callers of orders-db slow down as well.", "")],
    confidence: 0.86,
    codeFixes: [
      { key: "fix-1", repo: "example-org/checkout", path: "internal/orders/history.go", startLine: 42, endLine: 48, title: "Limit the order history query", rationale: "The query has no LIMIT, so its cost grows with the customer's orders.", suggestion: 'rows, err := r.db.QueryContext(ctx,\n\t"SELECT id, total FROM orders WHERE customer_id = $1 ORDER BY created_at DESC LIMIT 50", id)', url: "https://github.com/example-org/checkout/blob/main/internal/orders/history.go#L42" },
      { key: "fix-2", repo: "example-org/checkout", path: "internal/orders/pool.go", startLine: 10, endLine: 14, title: "Set a query timeout shorter than the request timeout", rationale: "Slow queries hold connections until the pool runs out.", url: "https://github.com/example-org/checkout/blob/main/internal/orders/pool.go#L10" },
    ],
  },
  proposals: [
    { title: "Roll back checkout to 3.5.5", rationale: "The previous release did not have the slow query.", change: { kind: "rollback_image", target: { kind: "Deployment", namespace: "shop", name: "checkout" }, container: "checkout", image: image("checkout", "3.5.5-1111111") } },
    { title: "Raise the memory limit of orders-db", rationale: "It was killed twice while serving the full scans.", command: "kubectl -n data set resources statefulset/orders-db --limits=memory=2Gi" },
  ],
  steps: [
    { round: 1, tool: "query_service", target: "shop/checkout", summary: "", withheld: null, changes: [], rejections: [], redacted: 0, narrowed: null },
    { round: 2, tool: "query_traces", target: "shop/checkout", summary: "", withheld: null, changes: [], rejections: [], redacted: 0, narrowed: null },
  ],
  model: "example-model", tokensIn: 182000, tokensOut: 6400, requestedBy: "", note: "", noteMaxLength: 500,
  history: [
    { reportId: 300, startedAt: ago(38 * MINUTE), trigger: "state_escalated", requestedBy: "", note: "", rootCause: "直接原因：orders-db ran out of memory。根本原因还不确定。还差：the memory curve before the kill。", confidence: 0.3, structured: true, outdated: "",
      lead: { kind: "direct", statement: "orders-db ran out of memory", confidence: 0.9, gap: "the memory curve before the kill" } },
    { reportId: 299, startedAt: ago(40 * MINUTE), trigger: "incident_created", requestedBy: "", note: "", rootCause: "The database is slow, probably after the release.", confidence: 0.55, structured: true, outdated: "" },
  ],
  reportRejections: 0, rejectedParts: [], queuedBehind: 0, groupJoinedAfter: 0, adviceStatus: "current", adviceChangedAt: "", evidenceAt: ago(38 * MINUTE), outdated: "", lastFailure: null, rejections: [], rejectedAt: "", budgetSkip: null,
};

/** 只查清了直接原因：根本原因有个猜测，还差一样数据 */
export const halfInvestigation: Schemas["IncidentInvestigation"] = {
  ...investigation, conclusion: "partial",
  findings: {
    ...investigation.findings, confidence: 0.4,
    causes: { direct: investigation.findings.causes!.direct, root: { statement: "The orders table outgrew the memory of orders-db.", entityKey: "", confidence: 0.4, clear: false }, gap: "orders-db does not report its own metrics." },
  },
};

/** 一样都没查清，也说不出最可能的根本原因 */
export const unclearInvestigation: Schemas["IncidentInvestigation"] = {
  ...halfInvestigation, conclusion: "unclear",
  findings: {
    ...halfInvestigation.findings, confidence: 0.1,
    causes: { direct: { statement: "checkout may be waiting on orders-db.", entityKey: "", confidence: 0.5, clear: false }, root: { statement: "", entityKey: "", confidence: 0.1, clear: false }, gap: "There are no traces for this period." },
  },
};

/** 以前的报告：原因只有一段话，把握只有一个 */
export const oldInvestigation: Schemas["IncidentInvestigation"] = {
  ...investigation,
  findings: { ...investigation.findings, causes: undefined, confidence: 0.82, rootCause: { statement: "直接原因：the order history query scans the table。根本原因：release 3.5.6 dropped the limit。", entityKey: "" } },
};

export const notInvestigated: Schemas["IncidentInvestigation"] = {
  ...investigation, conclusion: "", moments: [], status: "none", reportId: 0, startedAt: "", trigger: "", durationMs: 0, structured: false, proposals: [], steps: [], history: [], model: "", tokensIn: 0, tokensOut: 0, adviceStatus: "current",
  findings: { summary: "", rootCause: { statement: "", entityKey: "" }, confirmed: [], ruledOut: [], open: [], confidence: 0, codeFixes: [] },
};

/** 第一条对得上原文，写成「− / +」；第二条只有文字 */
const codeFixes: Schemas["CodeFixList"] = {
  items: (investigation.findings.codeFixes ?? []).map((fix, i) => ({
    ...fix,
    noDiff: i === 0 ? ("" as const) : ("no_suggestion" as const),
    lines: i > 0 ? [] : [
      { op: "same" as const, line: 42, text: "rows, err := r.db.QueryContext(ctx," },
      { op: "del" as const, line: 43, text: '\t"SELECT id, total FROM orders WHERE customer_id = $1 ORDER BY created_at DESC", id)' },
      { op: "add" as const, line: 43, text: '\t"SELECT id, total FROM orders WHERE customer_id = $1 ORDER BY created_at DESC LIMIT 50", id)' },
      { op: "same" as const, line: 44, text: "if err != nil {" },
    ],
  })),
};

export const rollbackPlan: Schemas["ActionPlan"] = {
  withdrawable: false, facts: { execution: "", criteria: "", rollback: "", recovery: "" }, needsVerification: "", verifyAbout: "", verifiable: false, verifyNoteMax: 0, previousUnverified: [], evidence: [{ key: "slow-query", statement: "checkout got slow right after 3.5.6 went out", basis: "P99 went from 410 ms to 2.1 s within two minutes of the rollout", entityKey: "shop/service/checkout" }], confirmedBy: "", afterRollback: "", changeGone: false, gaps: [], approvalGaps: null, id: "plan-701", clusterId: CLUSTER, incidentId: ACTIVE_INCIDENT, source: "investigation", reportId: 301,
  title: "Roll back checkout to 3.5.5", rationale: "The previous release did not have the slow query.",
  change: { kind: "rollback_image", target: { kind: "Deployment", namespace: "shop", name: "checkout" }, container: "checkout", image: image("checkout", "3.5.5-1111111") },
  before: { kind: "update_image", target: { kind: "Deployment", namespace: "shop", name: "checkout" }, container: "checkout", image: image("checkout", "3.5.6-abc1234") },
  impact: { recreate: 3, add: 0, remove: 0, podCpuMilli: 250, podMemoryBytes: 268435456, need: 1, fits: "yes", room: [{ node: "node-1", cpuFreeMilli: 1800, memoryFreeBytes: 4294967296, fits: 7 }], short: [], warnings: [] },
  argo: { app: "shop", policyKnown: true, autoSync: true, selfHeal: false, blocked: false, reverted: true, gitEdits: [{ field: "image", value: image("checkout", "3.5.5-1111111") }], repoUrl: "https://github.com/example-org/cluster-config", path: "apps/shop" },
  hpa: null, manualEdit: "", repositoryChange: null,
  criteria: [{ metric: "service.p99_ms", entityKey: "shop/service/checkout", op: "lte", value: 600, source: "incident", service: "checkout", baseline: 410, minSamples: 50 }],
  watchSeconds: 10 * MINUTE, watchFrom: "rollout_done", criteriaNote: "", reversible: true, irreversibleReason: "", status: "proposed",
  createdAt: ago(32 * MINUTE), updatedAt: ago(32 * MINUTE), approvedBy: "", approvedAt: "", expiresAt: ago(-3 * HOUR), steps: [{ at: ago(32 * MINUTE), status: "proposed", actor: "", commandId: "", code: "", unmet: [], note: "", takenOver: null }], reasonHidden: false, reason: null, result: null,
};

/** 归开了自动同步的 Argo CD 管：批准了也不会执行，要去 git 里改 */
export const gitPlan: Schemas["ActionPlan"] = {
  ...rollbackPlan, id: "plan-703", manualEdit: "git", argo: { ...rollbackPlan.argo!, blocked: true, reverted: false }, gaps: [{ need: "owner_known", unverified: false }],
};

/** 执行过、一个服务没达标、已改回、改回后还没恢复的方案 */
export const rolledBackPlan: Schemas["ActionPlan"] = {
  ...rollbackPlan, id: "plan-702", title: "Raise the CPU limit of checkout", rationale: "", argo: null, impact: null, status: "rolled_back", confirmedBy: "receipt", afterRollback: "not_recovered", facts: { execution: "confirmed", criteria: "not_met", rollback: "confirmed", recovery: "not_yet" },
  change: { kind: "set_resources", target: { kind: "Deployment", namespace: "shop", name: "checkout" }, container: "checkout", limits: { cpu: "1" } },
  before: { kind: "set_resources", target: { kind: "Deployment", namespace: "shop", name: "checkout" }, container: "checkout", limits: { cpu: "500m" } },
  criteria: [
    { metric: "service.p99_ms", entityKey: "shop/service/checkout", op: "lte", value: 600, source: "incident", service: "checkout", baseline: 410, minSamples: 50 },
    { metric: "service.p99_ms", entityKey: "shop/service/payment", op: "lte", value: 300, source: "incident", service: "payment", baseline: 180, minSamples: 50 },
  ],
  createdAt: ago(80 * MINUTE), updatedAt: ago(40 * MINUTE), approvedBy: "alice", approvedAt: ago(78 * MINUTE), expiresAt: "", approvalGaps: [],
  steps: [
    { at: ago(80 * MINUTE), status: "proposed", actor: "", commandId: "", code: "", unmet: [], note: "", takenOver: null },
    { at: ago(78 * MINUTE), status: "executing", actor: "alice", commandId: "cmd-81", code: "", unmet: [], note: "", takenOver: null },
    { at: ago(78 * MINUTE), status: "watching", actor: "atlhyper", commandId: "cmd-81", code: "", unmet: [], note: "", takenOver: null },
    { at: ago(66 * MINUTE), status: "rolling_back", actor: "atlhyper", commandId: "cmd-82", code: "criteria_not_met", unmet: [{ metric: "service.p99_ms", entityKey: "shop/service/payment", service: "payment", op: "lte", value: 300, actual: 1240, samples: 830, outcome: "not_met" }], note: "", takenOver: null },
    { at: ago(65 * MINUTE), status: "rolled_back", actor: "atlhyper", commandId: "cmd-82", code: "", unmet: [], note: "", takenOver: null },
    { at: ago(54 * MINUTE), status: "rolled_back", actor: "atlhyper", commandId: "", code: "rollback_not_recovered", unmet: [{ metric: "service.p99_ms", entityKey: "shop/service/payment", service: "payment", op: "lte", value: 300, actual: 980, samples: 760, outcome: "not_met" }], note: "", takenOver: null },
  ],
};

/** 执行结果没传回来、没达标：没有改回，待核实 */
export const unverifiedPlan: Schemas["ActionPlan"] = {
  ...rolledBackPlan, id: "plan-650", title: "Raise the memory limit of checkout", status: "failed", confirmedBy: "", afterRollback: "", needsVerification: "result_unknown", facts: { execution: "unknown", criteria: "not_met", rollback: "", recovery: "not_yet" }, verifyAbout: "change", verifiable: true, verifyNoteMax: 200,
  steps: [
    ...rolledBackPlan.steps.slice(0, 2),
    { at: ago(77 * MINUTE), status: "watching", actor: "atlhyper", commandId: "cmd-81", code: "result_unknown", unmet: [], note: "", takenOver: null },
    { at: ago(66 * MINUTE), status: "failed", actor: "atlhyper", commandId: "", code: "result_unverified", unmet: rolledBackPlan.steps[3].unmet, note: "", takenOver: null },
  ],
};

const days = Array.from({ length: 30 }, (_, i) => ago((29 - i) * DAY).slice(0, 10));

export const incidentsData = {
  "GET /api/v2/aiops/incidents": ({ query }) => {
    if (query.get("repeated") === "true") return listOf([{ ...activeRow, repeat: { times: 23, previousAt: ago(2 * DAY) } }, { ...resolvedIncidents[1], repeat: { times: 3, previousAt: null } }]);
    return listOf(query.get("expected") === "only" ? [plannedIncident] : [activeRow, ...resolvedIncidents]);
  },
  "GET /api/v2/aiops/incidents/overview": {
    tz: "Asia/Tokyo", active: 1, activeList: [{ id: ACTIVE_INCIDENT, subjectType: "service", subjectName: "checkout", clearing: false, rootIncidentId: "", rootSubjectName: "" }], activeFirst: { id: ACTIVE_INCIDENT, subjectType: "service", subjectName: "checkout", severity: "critical" },
    activeLead: { id: ACTIVE_INCIDENT, subjectType: "service", subjectName: "checkout", severity: "critical", via: "self", impacted: 1, impactedActive: 1, coGroupOthers: 0 },
    last7d: 4, known7d: 3, medianSeconds: 24 * MINUTE, common: { kind: "slow", count: 2 }, last7dSevere: 3, expectedLast7d: 1, severeFrom: "high", mttrSeconds: 1240, mttrPrevWeekSeconds: 1800, activeMeanSeconds: 1100, activeMeanPrevWeekSeconds: 1500, mttr: recovery, mttrPrevWeek: recovery, lastResolvedAt: ago(3 * DAY),
    recurring: [{ entityKey: "shop/ingress/checkout", type: "ingress", namespace: "shop", name: "checkout", count: 5 }, { entityKey: "shop/deployment/checkout", type: "deployment", namespace: "shop", name: "checkout", count: 3 }], daily: days.map((day, i) => ({ day, warning: i % 5 === 0 ? 1 : 0, critical: i % 11 === 0 ? 1 : 0 })),
  },
  "GET /api/v2/aiops/incidents/{id}": ({ params }) => (params.id === plannedIncident.id ? plannedDetail : incidentDetail),
  "GET /api/v2/aiops/incidents/{id}/chain": ({ params }) => (params.id === plannedIncident.id ? { ...chain, incidentId: plannedIncident.id, lanes: [], timeline: [], changes: [], changeSummary: [], spread: { rows: [spreadRow("", "cart", "service", { role: "source", replicas: { desired: 1, down: 1, newVersionDown: false }, from: plannedIncident.startedAt, to: ago(6 * HOUR - 7 * MINUTE) })], more: 0, checked: [], unchecked: [], marks: [] }, brief: { focusLane: "", line: null, impact: [], nearby: [], suspect: null } } : chain),
  "GET /api/v2/aiops/incidents/{id}/code-fixes": codeFixes,
  "GET /api/v2/aiops/incidents/{id}/programs": { items: [] },
  "GET /api/v2/aiops/incidents/{id}/evidence": ({ query }) => ({ ...evidence, laneKey: query.get("lane") ?? evidence.laneKey }),
  "GET /api/v2/aiops/incidents/{id}/investigation": ({ params }) => (params.id === plannedIncident.id ? notInvestigated : investigation),
  "GET /api/v2/aiops/incidents/{id}/postmortem": {
    autoSkipped: null, groupedWith: "", groupKind: "", linkedTo: "", draftStale: false, draftStaleBy: [], edited: false, incidentId: ACTIVE_INCIDENT, clusterId: CLUSTER, status: "none", required: true, ready: false,
    times: { detectSeconds: 60, notifySeconds: 95, ackSeconds: null, recoverSeconds: null, lostClosedAt: null }, sections: { summary: "", impact: "", rootCause: "", recovery: "", improvements: [] },
    actionItems: [], draftedBy: null, drafting: false, draftError: "", confirmedBy: "", confirmedAt: "", updatedAt: "",
  },
  "GET /api/v2/plans": ({ query }) => ({ plans: query.get("needs_verification") === "true" ? [] : [rollbackPlan, rolledBackPlan], finishedOmitted: 0, leftover: [] }),
  "GET /api/v2/users/assignable": { users: [] },
} satisfies Handlers;
