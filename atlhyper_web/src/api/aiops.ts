/**
 * AIOps API
 */

import { get, post } from "./request";
import type { AnalysisStatus } from "@/lib/analysis-poll";
import type { IncidentDetailGrouping, IncidentListGrouping } from "@/types/incident-grouping";
import type { IncidentDetailView } from "@/types/incident-view";

// ==================== 类型定义 ====================

// 风险相关
export interface ClusterRisk {
  clusterId: string;
  risk: number; // [0, 100]
  level: string; // "healthy" | "low" | "warning" | "critical"
  topEntities: EntityRisk[];
  totalEntities: number;
  anomalyCount: number;
  updatedAt: number;
}

/**
 * EntityRisk 实体风险
 *
 * 风险分数单位：所有 rLocal / rWeighted / rFinal 字段均为
 * **百分制 [0, 100] 整数**（后端 gateway/handler/aiops/scale_risk.go
 * 已将核心层的 [0, 1] 概率 Scale 为百分制）。
 *
 * 分数只用 `@/lib/risk` 的 formatRiskScore 显示；颜色按后端下发的 riskLevel 取（riskLevelColor），⛔ 不按分数再判等级
 * / riskLevel 等函数，禁止再 × 100 或按 [0, 1] 写阈值。
 */
export interface EntityRisk {
  entityKey: string;
  entityType: string; // "service" | "pod" | "node" | "ingress"
  namespace: string;
  name: string;
  /** @unit 百分制 [0, 100] 整数 — 本地风险 */
  rLocal: number;
  wTime: number;
  /** @unit 百分制 [0, 100] 整数 — 时间加权风险 */
  rWeighted: number;
  /** @unit 百分制 [0, 100] 整数 — 最终风险（含传播） */
  rFinal: number;
  riskLevel: string;
  firstAnomaly: number;
}

export interface CausalTreeNode {
  entityKey: string;
  entityType: string;
  /** @unit 百分制 [0, 100] 整数 */
  rFinal: number;
  edgeType?: string;
  direction?: string;
  metrics?: AnomalyResult[];
  children?: CausalTreeNode[];
}

export interface EntityRiskDetail extends EntityRisk {
  metrics: AnomalyResult[];
  propagation: PropagationPath[];
  causalChain: CausalEntry[];
  causalTree?: CausalTreeNode[];
}

// ── 基线（EMA 学习状态）────────────────────────────────
// 后端 aiops/baseline 引擎持续学习每个实体的指标常态：
// EMA 是「平时长什么样」，方差是波动幅度。
//
// ready=false 表示采样数未达冷启动阈值 —— 引擎此时只学习、不判异常，
// 该基线值不可信。阈值（coldStartMinCount）由后端下发而非前端硬编码：
// 复制后端常量会在阈值调整时静默失效。
export interface BaselineState {
  metricName: string;
  ema: number;
  variance: number;
  stdDev: number;
  count: number;
  consecutiveZero: number;
  updatedAt: number;
  ready: boolean;
}

export interface EntityBaseline {
  entityKey: string;
  states: BaselineState[];
  coldStartMinCount: number;
}

export interface AnomalyResult {
  entityKey: string;
  metricName: string;
  currentValue: number;
  baseline: number;
  deviation: number;
  score: number;
  isAnomaly: boolean;
  detectedAt: number;
  // 触碰绝对阈值（CPU>90% 等），与统计偏离无关。
  // 渐进劣化会被 EMA 学成常态，此时统计通道失明，靠硬线兜底
  absoluteBreach?: boolean;
}

export interface PropagationPath {
  from: string;
  to: string;
  edgeType: string;
  contribution: number;
}

export interface CausalEntry {
  entityKey: string;
  metricName: string;
  deviation: number;
  detectedAt: number;
}

// 依赖图相关
export interface DependencyGraph {
  clusterId: string;
  nodes: Record<string, GraphNode>;
  edges: GraphEdge[];
  updatedAt: string;
}

export interface GraphNode {
  key: string;
  type: string;
  namespace: string;
  name: string;
  metadata: Record<string, string>;
}

export interface GraphEdge {
  from: string;
  to: string;
  type: string;
  weight: number;
}

// 事件相关
/** 事件为什么关闭：空串 = 还没关闭；recovered = 观察期满未复发；stale = 主体失联（对象已删除或 Agent 断连） */
export type IncidentCloseReason = "" | "recovered" | "stale";

/** 列表里的事件；拓扑归并新增的 rootIncidentId / linkedCount / impacted 见 types/incident-grouping.ts */
export interface Incident extends IncidentListGrouping {
  id: string;
  /** 处理人（认领 / 转交后）；没人认领为 null。旧版主控不给这个字段 */
  owner?: IncidentOwner | null;
  /** 进行中、没人认领时：第一条通知发出去多少秒了；不适用或还没发出过通知为 null。旧版主控不给 */
  waitingSeconds?: number | null;
  /** detected = 系统自己发现；condition = 用户定的告警条件过线（conditionName 为空 = 条件已删除）。旧版主控不给 */
  source?: "detected" | "condition";
  conditionId?: string;
  conditionName?: string;
  /** 复盘状态：none / draft / confirmed / skipped；还在进行为空串。旧版主控不给 */
  postmortemStatus?: string;
  clusterId: string;
  state: string;
  /** 峰值严重度（low / medium / high / critical）：只升不降，关闭后保留 */
  severity: string;
  /** 主体键：同一工作负载的 Pod 归到一个主体，如 shop/deployment/api；其他实体的主体就是它自己 */
  subject: string;
  /** 主体的类型，由后端从 subject 解析：deployment / statefulset / daemonset / job / cronjob / pod / service / node / ingress … */
  subjectType: string;
  /** 主体的命名空间，由后端从 subject 解析；节点等集群级对象为空串 */
  subjectNamespace: string;
  /** 主体的名称，由后端从 subject 解析 */
  subjectName: string;
  /** 当前的领头实体（成员里风险最高的那个）的键；Pod 重建后会更新 */
  rootCause: string;
  /** @unit 百分制 [0, 100] —— 列表、详情、事件模式里口径一致，前端不换算 */
  peakRisk: number;
  /** 峰值风险的等级（后端按实体风险同一分档判定：healthy / low / medium / high / critical） */
  peakRiskLevel: string;
  startedAt: string;
  resolvedAt: string | null;
  /** 首次升级为「事件中」的时间；没升级过为 null */
  escalatedAt: string | null;
  closeReason: IncidentCloseReason;
  /**
   * 异常持续了多久（秒），不含恢复观察期：警告 / 事件中时由后端按当前时刻给出，
   * 进入恢复观察时定下不再增长。直接显示，⛔ 不要用 startedAt 到现在自己算。
   */
  durationS: number;
  /** 复发次数；警告级的反复也计入 */
  recurrence: number;
  createdAt: string;
}

/**
 * 事件详情：事件本身 + 原有的实体与原始时间线 + 改版新增的展示字段（见 types/incident-view.ts）
 * + 拓扑归并的源头 / 影响范围（见 types/incident-grouping.ts；详情里的 impacted 带依赖路径）
 */
export interface IncidentDetail extends Omit<Incident, "root" | "impacted">, IncidentDetailView, IncidentDetailGrouping {
  /** 列表与详情都有 root / impacted：详情里的多了依赖路径与归入时刻 */
  root: IncidentDetailGrouping["root"];
  impacted: IncidentDetailGrouping["impacted"];
  entities: IncidentEntity[];
  timeline: IncidentTimeline[];
}

export interface IncidentEntity {
  incidentId: string;
  entityKey: string;
  entityType: string;
  /** 由后端从 entityKey 解析；集群级对象为空串 */
  namespace: string;
  /** 由后端从 entityKey 解析 */
  name: string;
  /** @unit 百分制 [0, 100] 整数 */
  rLocal: number;
  /** @unit 百分制 [0, 100] 整数 */
  rFinal: number;
  /** root_cause = 领头实体（一个事件里始终只有一个）；affected = 主体的其余成员 */
  role: string;
}

export interface IncidentTimeline {
  id: number;
  incidentId: string;
  timestamp: string;
  eventType: string;
  entityKey: string;
  detail: string;
}

export interface IncidentStats {
  totalIncidents: number;
  /** 只数警告与事件中；恢复观察不算活跃 */
  activeIncidents: number;
  mttr: number;
  recurrenceRate: number;
  bySeverity: Record<string, number>;
  byState: Record<string, number>;
  /** entityKey 是主体键（如 shop/deployment/api）：显示时按主体解析类型与名称（lib/entity-key） */
  topRootCauses: { entityKey: string; count: number }[];
}

// AI 增强
export interface SummarizeResponse {
  incidentId: string;
  summary: string;
  rootCauseAnalysis: string;
  recommendations: Recommendation[];
  similarIncidents: SimilarMatch[];
  generatedAt: number;
  reportId?: number;
  fromCache?: boolean;
}

export interface Recommendation {
  priority: number;
  action: string;
  reason: string;
  impact: string;
}

export interface SimilarMatch {
  incidentId: string;
  rootCause: string;
  occurredAt: string;
  durationS: number;
}

// AI 报告
export interface AIReport {
  id: number;
  incidentId: string;
  clusterId: string;
  role: string;
  trigger: string;
  summary: string;
  providerName: string;
  model: string;
  inputTokens: number;
  outputTokens: number;
  durationMs: number;
  createdAt: string;
}

export interface AIReportDetail extends AIReport {
  rootCauseAnalysis: string;
  recommendations: string;
  similarIncidents: string;
  investigationSteps: string;
  evidenceChain: string;
}

// 查询参数
export interface IncidentListParams {
  cluster: string;
  state?: string;
  from?: string;
  to?: string;
  limit?: number;
  offset?: number;
  /** true：受影响事件折叠进源头的 impacted，不单独出现；不传或 false 时平铺 */
  grouped?: boolean;
  /** active = 进行中；resolved = 已恢复 */
  phase?: "active" | "resolved";
  /** none = 进行中且没人认领 */
  owner?: "none";
  /** pending = 已恢复、复盘还没完成 */
  postmortem?: "pending";
}

/** 事件列表各筛选的个数（后端随列表一起给） */
export interface IncidentCounts {
  all: number;
  active: number;
  resolved: number;
  unowned: number;
  postmortemPending: number;
}

// ==================== API 方法 ====================
// 读函数最后一个参数是可选的 AbortSignal：查询被取消（参数变化、组件卸载）时中止请求

// 风险
export async function getClusterRisk(cluster: string, signal?: AbortSignal): Promise<ClusterRisk> {
  const data = (await get<ClusterRisk | null>("/api/v2/aiops/risk/cluster", { cluster_id: cluster }, signal)).data;
  return data ?? {
    clusterId: cluster, risk: 0, level: "healthy",
    topEntities: [], totalEntities: 0, anomalyCount: 0, updatedAt: Date.now(),
  };
}

export async function getEntityRisks(
  cluster: string, sort = "r_final", limit = 20, signal?: AbortSignal
): Promise<EntityRisk[]> {
  return (await get<EntityRisk[] | null>("/api/v2/aiops/risk/entities", { cluster_id: cluster, sort, limit }, signal)).data ?? [];
}

export async function getEntityRiskDetail(
  cluster: string, entityKey: string, signal?: AbortSignal
): Promise<EntityRiskDetail> {
  const detail = (await get<EntityRiskDetail>("/api/v2/aiops/risk/entity", { cluster_id: cluster, entity: entityKey }, signal)).data;
  // Go nil slice → JSON null，兜底为空数组
  detail.metrics = detail.metrics ?? [];
  detail.propagation = detail.propagation ?? [];
  detail.causalChain = detail.causalChain ?? [];
  return detail;
}

// 实体基线（EMA 学习状态）
export async function getEntityBaseline(
  cluster: string, entityKey: string, signal?: AbortSignal
): Promise<EntityBaseline> {
  const data = (await get<EntityBaseline>("/api/v2/aiops/baseline", { cluster_id: cluster, entity: entityKey }, signal)).data;
  return { ...data, states: data.states ?? [] };
}

// 依赖图追踪（G3 接线，2026-08-29）：从某实体出发沿边遍历上/下游。
// ⚠️ 后端参数名是 from（非 entity），与 aiops 其余端点不一致 —— 盘点时踩过
export interface GraphTraceResult {
  nodes: { key: string; type: string; namespace: string; name: string }[];
  edges: { from: string; to: string; type: string; weight: number }[];
  depth: number;
}

export async function getGraphTrace(
  cluster: string,
  fromKey: string,
  direction: "upstream" | "downstream",
  depth = 3,
  signal?: AbortSignal
): Promise<GraphTraceResult> {
  const data = (await get<GraphTraceResult>("/api/v2/aiops/graph/trace", {
    cluster_id: cluster, from: fromKey, direction, depth,
  }, signal)).data;
  return { nodes: data.nodes ?? [], edges: data.edges ?? [], depth: data.depth ?? 0 };
}

// 依赖图
export async function getGraph(cluster: string, signal?: AbortSignal): Promise<DependencyGraph> {
  return (await get<DependencyGraph>("/api/v2/aiops/graph", { cluster_id: cluster }, signal)).data;
}

// 事件
/** 事件列表的一页与总数（总数由后端数，不受 limit 约束） */
export async function getIncidentPage({ cluster, ...rest }: IncidentListParams, signal?: AbortSignal): Promise<{ incidents: Incident[]; total: number; counts?: IncidentCounts }> {
  const resp = (await get<{ data: Incident[]; total: number; counts?: IncidentCounts }>("/api/v2/aiops/incidents", { cluster_id: cluster, ...rest }, signal)).data;
  return { incidents: resp?.data ?? [], total: resp?.total ?? 0, counts: resp?.counts };
}

export async function getIncidents({ cluster, ...rest }: IncidentListParams, signal?: AbortSignal): Promise<Incident[]> {
  const resp = (await get<{ data: Incident[]; total: number }>("/api/v2/aiops/incidents", { cluster_id: cluster, ...rest }, signal)).data;
  return resp?.data ?? [];
}

// 历史事件模式（G2 接线，2026-08-29）：同一实体过去反复出的事件归组。
// 回答「这个问题是不是老毛病」—— 复发次数、平均时长、上次发生时间。
export interface IncidentPattern {
  entityKey: string;
  patternCount: number;
  avgDuration: number;       // 秒
  lastOccurrence: string;
  commonMetrics: string[] | null;
  incidents: Incident[];
}

export async function getIncidentPatterns(
  cluster: string, entityKey: string, period = "30d", signal?: AbortSignal
): Promise<IncidentPattern[]> {
  const data = (await get<IncidentPattern[]>("/api/v2/aiops/incidents/patterns", {
    cluster_id: cluster, entity: entityKey, period,
  }, signal)).data;
  return data ?? [];
}

export async function getIncidentDetail(id: string, signal?: AbortSignal): Promise<IncidentDetail> {
  return (await get<IncidentDetail>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}`, undefined, signal)).data;
}

export async function getIncidentStats(cluster: string, period = "7d", signal?: AbortSignal): Promise<IncidentStats> {
  return (await get<IncidentStats>("/api/v2/aiops/incidents/stats", { cluster_id: cluster, period }, signal)).data;
}

// AI 增强
export async function summarizeIncident(incidentId: string): Promise<SummarizeResponse> {
  return (await post<SummarizeResponse>("/api/v2/aiops/ai/summarize", { incidentId })).data;
}

// AI 报告
export async function getAIReports(incidentId: string, signal?: AbortSignal): Promise<AIReport[]> {
  const resp = (await get<{ data: AIReport[] }>(`/api/v2/aiops/ai/reports`, { incident_id: incidentId }, signal)).data;
  return resp?.data ?? [];
}

export async function getAIReportDetail(reportId: number, signal?: AbortSignal): Promise<AIReportDetail> {
  return (await get<{ data: AIReportDetail }>(`/api/v2/aiops/ai/reports/${reportId}`, undefined, signal)).data.data;
}

export async function triggerAnalysis(incidentId: string): Promise<{ message: string; alreadyRunning: boolean }> {
  return (await post<{ message: string; alreadyRunning: boolean }>("/api/v2/aiops/ai/analyze", { incidentId })).data;
}

/** 深度分析状态（running / succeeded / failed / none）—— GET /api/v2/aiops/ai/analyze/status */
export async function getAnalysisStatus(incidentId: string, signal?: AbortSignal): Promise<AnalysisStatus> {
  return (await get<{ message: string; data: AnalysisStatus }>("/api/v2/aiops/ai/analyze/status", { incidentId }, signal)).data.data;
}

/** 新界面事件页的汇总（四个数、最近 7 天每天几起、反复出现的主体）。类型由 api/openapi.yaml 生成 */
export type IncidentsOverview = import("@/types/api.gen").components["schemas"]["IncidentsOverview"];

export async function getIncidentsOverview(clusterId: string, tz: string, signal?: AbortSignal): Promise<IncidentsOverview> {
  return (await get<IncidentsOverview>("/api/v2/aiops/incidents/overview", { cluster_id: clusterId, tz }, signal)).data;
}

/** 一起事件的故障链（成员一环一行，共用时间轴） */
export type IncidentChain = import("@/types/api.gen").components["schemas"]["IncidentChain"];
export type ChainLane = import("@/types/api.gen").components["schemas"]["ChainLane"];

export async function getIncidentChain(id: string, signal?: AbortSignal): Promise<IncidentChain> {
  return (await get<IncidentChain>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/chain`, undefined, signal)).data;
}

/** 故障链一环的证据（几节原始证据 + 一句判断） */
export type LaneEvidence = import("@/types/api.gen").components["schemas"]["LaneEvidence"];
export type EvidenceRow = import("@/types/api.gen").components["schemas"]["EvidenceRow"];

export async function getLaneEvidence(id: string, lane: string, signal?: AbortSignal): Promise<LaneEvidence> {
  return (await get<LaneEvidence>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/evidence`, { lane }, signal)).data;
}

/** 事件最近一次调查（ai.analyze） */
export type IncidentInvestigation = import("@/types/api.gen").components["schemas"]["IncidentInvestigation"];
export type InvestigationPoint = import("@/types/api.gen").components["schemas"]["InvestigationPoint"];

export async function getIncidentInvestigation(id: string, signal?: AbortSignal): Promise<IncidentInvestigation> {
  return (await get<IncidentInvestigation>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/investigation`, undefined, signal)).data;
}

/** 事件的处理人（A3） */
export type IncidentOwner = import("@/types/api.gen").components["schemas"]["OwnerReply"]["owner"] & {};
export type Assignee = import("@/types/api.gen").components["schemas"]["AssigneeList"]["users"][number];

export async function claimIncident(id: string): Promise<IncidentOwner | null> {
  return (await post<{ owner: IncidentOwner | null }>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/claim`, {})).data.owner;
}

export async function handoffIncident(id: string, toUserId: number, note: string): Promise<IncidentOwner | null> {
  return (await post<{ owner: IncidentOwner | null }>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/handoff`, { toUserId, note })).data.owner;
}

export async function releaseIncident(id: string): Promise<void> {
  await post(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/release`, {});
}

export async function listAssignable(signal?: AbortSignal): Promise<Assignee[]> {
  return (await get<{ users: Assignee[] }>("/api/v2/users/assignable", undefined, signal)).data.users;
}
