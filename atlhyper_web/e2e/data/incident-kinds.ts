/**
 * 事件详情的几种样子：有方案等批准、没有「怎么办」、还在查、查不出来、已经好了、自动动过手又改回去、牵连别的服务、归到别的一起下、节点与机器的事、检测要用的数据断了。
 * 每一种只写与默认那一起（下单服务变慢，方案等批准）不同的几样
 */
import type { Handlers, Schemas } from "../support/routes";
import usage from "./generated/incident-programs.json";
import { chain, incidentDetail, investigation, notInvestigated, rolledBackPlan, unclearInvestigation, what } from "./incidents";
import { ago, MINUTE } from "./time";

type Detail = Schemas["AIOpsIncidentDetail"];
type Row = Schemas["SpreadRow"];
type Usage = Schemas["IncidentPrograms"];

const DETAIL = "GET /api/v2/aiops/incidents/{id}";
const CHAIN = "GET /api/v2/aiops/incidents/{id}/chain";
const INVESTIGATION = "GET /api/v2/aiops/incidents/{id}/investigation";
const PLANS = "GET /api/v2/plans";
const PROGRAMS = "GET /api/v2/aiops/incidents/{id}/programs";

const plansOf = (...plans: Schemas["ActionPlan"][]) => ({ plans, finishedOmitted: 0, leftover: [] });

/** 查清了，但没有什么可做的 */
export const nothingToDo: Schemas["IncidentInvestigation"] = { ...investigation, proposals: [], findings: { ...investigation.findings, codeFixes: [] } };

const running: Schemas["IncidentInvestigation"] = { ...investigation, status: "running", conclusion: "", startedAt: ago(2 * MINUTE), proposals: [], history: [], findings: notInvestigated.findings };

const quiet: Pick<Detail, "impacts" | "impacted" | "linkedCount" | "previous" | "showcase" | "similar" | "recurrence"> = { impacts: [], impacted: [], linkedCount: 0, previous: null, showcase: [], similar: null, recurrence: 0 };

/** 只有源头一处、只画得出一段的 */
const oneRow = (over: Partial<Row>): Schemas["IncidentChain"] => ({
  ...chain, lanes: [], timeline: [], changes: [], changeSummary: [],
  brief: { focusLane: "", line: null, impact: [], nearby: [], suspect: null },
  spread: { rows: [{ ...chain.spread.rows[2], lane: "", role: "source", lateSeconds: null, replicas: null, from: ago(25 * MINUTE), to: null, bad: [{ from: ago(25 * MINUTE), to: null }], ...over }], more: 0, checked: [], unchecked: [], marks: [] },
});

const resolved: Detail = { ...incidentDetail, state: "stable", ownerStatus: "self_recovered", ownerActions: [], waitingSeconds: null, resolvedAt: ago(5 * MINUTE), endedAt: ago(5 * MINUTE), closeReason: "recovered", activeSeconds: 36 * MINUTE, durationS: 36 * MINUTE };

const recoveredChain: Schemas["IncidentChain"] = { ...chain, spread: { ...chain.spread, rows: chain.spread.rows.map((r) => ({ ...r, to: r.to ?? ago(5 * MINUTE), bad: r.bad.map((b) => ({ ...b, to: b.to ?? ago(5 * MINUTE) })) })) } };

const nodeDetail: Detail = {
  ...incidentDetail, ...quiet, subject: "_cluster/node/node-2", subjectType: "node", subjectNamespace: "_cluster", subjectName: "node-2", startedAt: ago(25 * MINUTE), activeSeconds: 25 * MINUTE, durationS: 25 * MINUTE,
  what: what("node", { signal: "node_down", reason: "not_ready" }), headline: { signal: "node_down", reason: "not_ready", affectedMembers: 1, totalMembers: 1, unavailablePercent: null }, verdict: { ...incidentDetail.verdict, signal: "node_down" },
};

const machineDetail: Detail = {
  ...nodeDetail, subject: "machine/web-1", subjectType: "machine", subjectNamespace: "", subjectName: "web-1",
  what: what("machine_silent", { signal: "machine_silent", machines: { count: 1, all: false, names: ["web-1"], since: ago(25 * MINUTE), diskPct: 97 } }),
};

const GIB = 1024 ** 3;
const cpuDetail: Detail = { ...nodeDetail, what: what("signal", { signal: "resource", reason: "cpu_usage" }), headline: { signal: "resource", reason: "cpu_usage", affectedMembers: 1, totalMembers: 1, unavailablePercent: null } };
const diskDetail: Detail = {
  ...machineDetail, subject: "_cluster/machine_disk/backup-01/data", subjectType: "machine_disk", subjectName: "backup-01/data",
  what: what("disk_filling", { signal: "disk_filling", disk: { host: "backup-01", outside: true, mount: "/data", role: "data", totalBytes: 100 * GIB, leftBytes: 6 * GIB, leftPct: 6 } }),
};

export const incidentKinds = {
  /** 有方案等批准：默认那一起 */
  waiting: {},
  nothingToDo: { [INVESTIGATION]: nothingToDo, [PLANS]: plansOf() },
  running: { [DETAIL]: { ...incidentDetail, investigationState: "running" }, [INVESTIGATION]: running, [PLANS]: plansOf() },
  unclear: { [DETAIL]: { ...incidentDetail, investigationState: "unclear" }, [INVESTIGATION]: { ...unclearInvestigation, proposals: [], findings: { ...unclearInvestigation.findings, codeFixes: [] } }, [PLANS]: plansOf() },
  recovered: { [DETAIL]: resolved, [CHAIN]: recoveredChain, [INVESTIGATION]: nothingToDo, [PLANS]: plansOf() },
  acted: { [INVESTIGATION]: nothingToDo, [PLANS]: plansOf(rolledBackPlan) },
  dragged: {
    [DETAIL]: {
      ...incidentDetail, ...quiet,
      rootNote: { code: "under", rootIncidentId: "inc-1003", rootSubjectName: "orders-db" },
      root: { ...incidentDetail.impacted[0], incidentId: "inc-1003", subject: "data/statefulset/orders-db", subjectType: "statefulset", subjectNamespace: "data", subjectName: "orders-db" },
    },
    [PLANS]: plansOf(), [INVESTIGATION]: notInvestigated,
  },
  node: { [DETAIL]: nodeDetail, [CHAIN]: oneRow({ name: "node-2", type: "node" }), [INVESTIGATION]: notInvestigated, [PLANS]: plansOf() },
  machine: { [DETAIL]: machineDetail, [CHAIN]: oneRow({ name: "web-1", type: "machine" }), [INVESTIGATION]: notInvestigated, [PLANS]: plansOf() },
  /** 开始那会儿谁在用：说得出；外面的机器的盘；说不出 */
  usage: { [DETAIL]: cpuDetail, [CHAIN]: oneRow({ name: "node-2", type: "node" }), [INVESTIGATION]: notInvestigated, [PLANS]: plansOf(), [PROGRAMS]: usage.node as Usage },
  usageDisk: { [DETAIL]: diskDetail, [CHAIN]: oneRow({ name: "backup-01/data", type: "machine_disk" }), [INVESTIGATION]: notInvestigated, [PLANS]: plansOf(), [PROGRAMS]: usage.machine as Usage },
  usageUnknown: { [DETAIL]: cpuDetail, [CHAIN]: oneRow({ name: "node-2", type: "node" }), [INVESTIGATION]: notInvestigated, [PLANS]: plansOf(), [PROGRAMS]: usage.unknown as Usage },
  gaps: { [DETAIL]: { ...incidentDetail, evidenceGaps: [{ source: "apm_services", state: "not_collected", lastSuccessAt: ago(9 * MINUTE) }] }, [INVESTIGATION]: nothingToDo, [PLANS]: plansOf() },
} satisfies Record<string, Handlers>;
