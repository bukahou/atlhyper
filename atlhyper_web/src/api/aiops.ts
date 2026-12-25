/**
 * AIOps API
 */

import { listField, UnreadableResponse } from "@/lib/unreadable";
import { get, post, del } from "./request";
import type { IncidentDetailGrouping, IncidentListGrouping } from "@/types/incident-grouping";
import type { IncidentDetailView } from "@/types/incident-view";
import type { components } from "@/types/api.gen";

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
/** 开立事件的自带检测：哪一项、哪个域名 */
export interface IncidentDetector {
  key: "probe_unreachable" | "cert_expiring";
  target: string;
}

/** 事件为什么关闭：空串 = 还没关闭；recovered = 观察期满未复发；stale = 主体失联（对象已删除或 Agent 断连） */
export type IncidentCloseReason = "" | "recovered" | "stale" | "new_usual";

/** 列表里的事件；拓扑归并新增的 rootIncidentId / linkedCount / impacted 见 types/incident-grouping.ts */
export interface Incident extends IncidentListGrouping {
  id: string;
  /** 处理人（认领 / 转交后）；没人认领为 null。旧版主控不给这个字段 */
  owner?: IncidentOwner | null;
  /** 处理人版本（后端给）：认领 / 转交 / 放手时原样带回去，期间别人改过处理人时后端回 409 owner_changed。旧版主控不给 */
  ownerVersion?: number;
  /** 处理人一栏显示哪种（后端判）：有人认领 / 进行中没人认领 / 没人认领、按方案恢复 / 没人认领就恢复了 / 计划内的中断不需要认领 */
  ownerStatus?: "claimed" | "awaiting" | "unclaimed" | "plan_recovered" | "plan_unclear" | "self_recovered" | "lost_closed" | "not_needed";
  /** 这起事件上几份方案的执行结果待核实 */
  plansToVerify: number;
  /** ownerStatus = plan_recovered / plan_unclear 时：几份方案达标、哪些人批准的（看不到操作人时为空）、有没有 AtlHyper 自己执行的；其余为 null */
  planRecovery?: { plans: number; approvedBy: string[]; auto: boolean; unclear: number } | null;
  /** 进行中、没人认领时：第一条通知发出去多少秒了；不适用或还没发出过通知为 null。旧版主控不给 */
  waitingSeconds?: number | null;
  /** detected = 系统自己发现；condition = 用户定的告警条件过线（conditionName 为空 = 条件已删除）；
   *  detector = 自带检测（从外面打不开、证书快到期）过线（哪一项、哪个域名在 detector）。旧版主控不给 */
  source?: "detected" | "condition" | "detector";
  conditionId?: string;
  conditionName?: string;
  /** 条件开的事件，看的人没有通知设置权限：名字与阈值不给（conditionName 为空，不是条件已删除） */
  conditionHidden?: boolean;
  /** source = detector 时：哪一项、哪个域名；其余为 null */
  detector?: IncidentDetector | null;
  /** 计划内的中断：哪一种、叫什么、到什么时候没恢复就转成正常故障、转的时刻；不是计划内开的为 null。旧版主控不给 */
  expected?: import("@/types/api.gen").components["schemas"]["IncidentExpected"] | null;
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
  /** 风险的来历（后端给）：severity = 条件 / 自带检测开的事件，峰值风险与成员风险是按严重度换算的常数，不当风险显示，写严重度 */
  riskBasis: "engine" | "severity";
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
  /** 最近一次出问题的时刻：最后一次复发，没复发过为开始时刻（列表默认按它从新到旧排） */
  lastActiveAt: string;
  /** 实际出问题的时长（秒）：开始与每次复发各起一段、风险回落止一段，各段相加（后端算，⛔ 前端不另算） */
  activeSeconds: number;
  /** 因失联关闭：不知道何时结束（后端给），activeSeconds 为 0，页面写「不知道何时结束」不写时长 */
  endUnknown: boolean;
  /** 出问题的段数（= 复发次数 + 1） */
  episodes: number;
  /** 这一轮的起点：从最后一段往前，与上一段的恢复相隔不到同一起的门槛的几段算同一轮（后端算）；没复发过为开始时刻 */
  roundStartedAt: string;
  /** 这一轮从第几段起（从 1 算）；没复发过为 1 */
  roundFirstEpisode: number;
  /** 风险已回落、正在确认（「已回落，确认中」）；其余为 null。还要等几秒由后端给（⛔ 前端不另算） */
  clearing: { since: string; confirmAt: string; remainingSeconds: number } | null;
  /** 这一项证据不足：这一轮所依据、采集断了的几路（哪一路、沿用还是没采到、最后可信时间，后端给码）；没有为 null。旧版主控不给 */
  evidenceGaps?: import("@/types/api.gen").components["schemas"]["AIOpsEvidenceGap"][] | null;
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
  /** 计划内的发布背后的那次发布；不是发布、没查到为 null。旧版主控不给（下面两项同） */
  expectedRelease?: import("@/types/api.gen").components["schemas"]["IncidentRelease"] | null;
  /** 来龙去脉的几个时刻 */
  moments?: import("@/types/api.gen").components["schemas"]["IncidentMoment"][];
  /** 原因查到哪一步（不含结论，谁都能看） */
  investigationState?: import("@/types/api.gen").components["schemas"]["AIOpsIncidentDetail"]["investigationState"];
  /** 告警条件开的事件：条件盯的对象（调用别人出的错，被调的路径按权限由后端裁）；不是条件开的为 null。旧版主控不给 */
  conditionTarget?: ConditionTargetView | null;
}

export type ConditionTargetView = import("@/types/api.gen").components["schemas"]["ConditionTargetView"];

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
  /** 计划内的中断：exclude 不列、only 只列、不给都列（转成正常故障的不算计划内） */
  expected?: "exclude" | "only";
}

/** 事件列表各筛选的个数（后端随列表一起给） */
export interface IncidentCounts {
  all: number;
  active: number;
  resolved: number;
  unowned: number;
  postmortemPending: number;
  /** 计划内的中断（不在上面几个数里）；旧版主控不给 */
  expected?: number;
}

// 依赖图追踪（G3 接线，2026-08-29）：从某实体出发沿边遍历上/下游。
// ⚠️ 后端参数名是 from（非 entity），与 aiops 其余端点不一致 —— 盘点时踩过
export interface GraphTraceResult {
  nodes: { key: string; type: string; namespace: string; name: string }[];
  edges: { from: string; to: string; type: string; weight: number }[];
  depth: number;
}

// 事件
/** 事件列表的一页与总数（总数由后端数，不受 limit 约束） */
export interface IncidentPage {
  incidents: Incident[];
  total: number;
  counts?: IncidentCounts;
  /** 同样的筛选条件下计划内的中断有几起（不看这一页列不列它们）；旧版主控不给，按 0 */
  expectedCount: number;
  /** 最近一次计划内的中断合起来说（不看筛选）；没有、旧版主控不给时为 null */
  latestExpected: components["schemas"]["ExpectedRound"] | null;
}

export async function getIncidentPage({ cluster, ...rest }: IncidentListParams, signal?: AbortSignal): Promise<IncidentPage> {
  const resp = (await get<{ data: Incident[]; total: number; counts?: IncidentCounts; expectedCount?: number; latestExpected?: IncidentPage["latestExpected"] }>("/api/v2/aiops/incidents", { cluster_id: cluster, ...rest }, signal)).data;
  return { incidents: listField(resp?.data), total: resp?.total ?? 0, counts: resp?.counts, expectedCount: resp?.expectedCount ?? 0, latestExpected: resp?.latestExpected ?? null };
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
export type InvestigationHistoryItem = import("@/types/api.gen").components["schemas"]["InvestigationHistoryItem"];

export async function getIncidentInvestigation(id: string, signal?: AbortSignal): Promise<IncidentInvestigation> {
  const { data } = await get<IncidentInvestigation>(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/investigation`, undefined, signal);
  return { ...data, moments: data.moments ?? [], queuedBehind: data.queuedBehind ?? 0 }; // 换版那一会儿旧版主控没有这两项
}

/** 事件的处理人（A3） */
export type IncidentOwner = import("@/types/api.gen").components["schemas"]["OwnerReply"]["owner"] & {};
export type Assignee = import("@/types/api.gen").components["schemas"]["AssigneeList"]["users"][number];

/** 就当新的平时：items 是页面上看到的那几项（现在又多出来的后端不替他认，回 409） */
export async function acceptNewUsual(id: string, items: { entityKey: string; metric: string; now: number }[]): Promise<void> {
  await post(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/new-usual`, { items });
}

export async function undoNewUsual(id: string): Promise<void> {
  await del(`/api/v2/aiops/incidents/${encodeURIComponent(id)}/new-usual`);
}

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
