/**
 * AIOps API
 */

import { UnreadableResponse } from "@/lib/unreadable";
import { get, post } from "./request";
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

// ==================== 类型定义 ====================

// 事件相关
/** 列表里的事件；拓扑归并新增的 rootIncidentId / linkedCount / impacted 见 types/incident-grouping.ts */
export type Incident = Schemas["AIOpsIncident"];

/**
 * 事件详情：事件本身 + 原有的实体与原始时间线 + 改版新增的展示字段（见 types/incident-view.ts）
 * + 拓扑归并的源头 / 影响范围（见 types/incident-grouping.ts；详情里的 impacted 带依赖路径）
 */
export type IncidentDetail = Schemas["AIOpsIncidentDetail"];

export type ConditionTargetView = import("@/types/api.gen").components["schemas"]["ConditionTargetView"];

export type IncidentStats = Schemas["AIOpsIncidentStats"];

export async function getIncidentDetail(id: string, signal?: AbortSignal): Promise<IncidentDetail> {
  const { data } = await get<IncidentDetail>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}`, undefined, signal);
  return { ...data, moments: data.moments ?? [] }; // 换版那一会儿旧版主控没有这一项
}

export async function getIncidentStats(cluster: string, period = "7d", signal?: AbortSignal): Promise<IncidentStats> {
  return (await get<IncidentStats>("/api/v2/aiops/incidents/stats", { cluster_id: cluster, period }, signal)).data;
}

type AnalyzeRequest = import("@/types/api.gen").components["schemas"]["AIAnalyzeRequest"];
type AnalyzeAccepted = import("@/types/api.gen").components["schemas"]["AIAnalyzeAccepted"];

/** 发起深度分析；带 note 时是「补充说明后重新调查」，说明交给这一次分析 */
export async function triggerAnalysis(incidentId: string, note?: string): Promise<AnalyzeAccepted> {
  const body: AnalyzeRequest = note ? { incidentId, note } : { incidentId };
  return (await post<AnalyzeAccepted>("/api/v2/aiops/ai/analyze", body)).data;
}

/** 新界面事件页的汇总（四个数、最近 7 天每天几起、反复出现的主体）。类型由 api/openapi.yaml 生成 */
export type IncidentsOverview = import("@/types/api.gen").components["schemas"]["IncidentsOverview"];

export async function getIncidentsOverview(clusterId: string, tz: string, signal?: AbortSignal): Promise<IncidentsOverview> {
  return (await get<IncidentsOverview>("/api/v2/aiops/incidents/overview", { cluster_id: clusterId, tz }, signal)).data;
}

/** 一起事件的故障链（成员一环一行，共用时间轴） */
export type IncidentChain = import("@/types/api.gen").components["schemas"]["IncidentChain"];
export type ChainLane = import("@/types/api.gen").components["schemas"]["ChainLane"];

export type IncidentPrograms = import("@/types/api.gen").components["schemas"]["IncidentPrograms"];

/** GET /api/v2/aiops/incidents/{id}/programs（要 programs.read） */
export async function getIncidentPrograms(id: string, signal?: AbortSignal): Promise<IncidentPrograms> {
  return (await get<IncidentPrograms>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/programs`, undefined, signal)).data;
}

export async function getIncidentChain(id: string, signal?: AbortSignal): Promise<IncidentChain> {
  const { data } = await get<IncidentChain>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/chain`, undefined, signal);
  // 换版那一会儿旧版主控的故障链没有归纳与时间线：算没取到，等它换完自动重取
  if (!data.brief || !data.timeline) throw new UnreadableResponse("incident chain has no brief or timeline");
  return data;
}

/** 故障链一环的证据（几节原始证据 + 一句判断） */
export type LaneEvidence = import("@/types/api.gen").components["schemas"]["LaneEvidence"];
export type EvidenceRow = import("@/types/api.gen").components["schemas"]["EvidenceRow"];

export async function getLaneEvidence(id: string, lane: string, signal?: AbortSignal): Promise<LaneEvidence> {
  return (await get<LaneEvidence>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/evidence`, { lane }, signal)).data;
}

/** 事件最近一次调查（ai.analyze） */
export type CodeFixView = import("@/types/api.gen").components["schemas"]["CodeFixView"];

/** 调查结论里的代码修改建议，对着线上那个提交的原文写成「− / +」 */
export async function getIncidentCodeFixes(id: string, signal?: AbortSignal): Promise<{ items: CodeFixView[] }> {
  return (await get<{ items: CodeFixView[] }>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/code-fixes`, undefined, signal)).data;
}

export type IncidentInvestigation = import("@/types/api.gen").components["schemas"]["IncidentInvestigation"];
export type InvestigationPoint = import("@/types/api.gen").components["schemas"]["InvestigationPoint"];
export async function getIncidentInvestigation(id: string, signal?: AbortSignal): Promise<IncidentInvestigation> {
  const { data } = await get<IncidentInvestigation>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/investigation`, undefined, signal);
  return { ...data, moments: data.moments ?? [], queuedBehind: data.queuedBehind ?? 0 }; // 换版那一会儿旧版主控没有这两项
}

/** 事件的处理人（A3） */
export type IncidentOwner = import("@/types/api.gen").components["schemas"]["OwnerReply"]["owner"] & {};
export type Assignee = import("@/types/api.gen").components["schemas"]["AssigneeList"]["users"][number];

/** ownerVersion：页面看到的处理人版本（事件的 ownerVersion） */
export async function claimIncident(id: string, ownerVersion: number): Promise<IncidentOwner | null> {
  return (await post<{ owner: IncidentOwner | null }>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/claim`, { ownerVersion })).data.owner;
}

export async function handoffIncident(id: string, toUserId: number, note: string, ownerVersion: number): Promise<IncidentOwner | null> {
  return (await post<{ owner: IncidentOwner | null }>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/handoff`, { toUserId, note, ownerVersion })).data.owner;
}

export async function releaseIncident(id: string, ownerVersion: number): Promise<void> {
  await post(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/release`, { ownerVersion });
}

export async function listAssignable(signal?: AbortSignal): Promise<Assignee[]> {
  return (await get<{ users: Assignee[] }>("/api/v2/users/assignable", undefined, signal)).data.users;
}
