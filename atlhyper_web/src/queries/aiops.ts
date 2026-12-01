/**
 * AIOps 的取数描述 —— 风险、依赖图、事件
 *
 * AIOps 没有演示数据，工厂直接调用 api 层（约定：没有 datasource 的域由工厂直接调 api）。
 * 集群由调用方用 useCurrentCluster 得到；没有选定集群时不启用。
 * AI 报告与深度分析在 aiops-ai.ts。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import {
  getIncidentsOverview,
  getClusterRisk,
  getEntityBaseline,
  getEntityRiskDetail,
  getEntityRisks,
  getGraph,
  getGraphTrace,
  getIncidentDetail,
  getIncidentChain,
  getLaneEvidence,
  getIncidentInvestigation,
  claimIncident,
  handoffIncident,
  releaseIncident,
  listAssignable,
  getIncidentPage,
  type IncidentListParams,
  getIncidentPatterns,
  getIncidents,
  getIncidentStats,
} from "@/api/aiops";
import { aiopsKeys, type GraphTraceDirection } from "./keys";
import { isQueryOfCluster } from "./previous-data";
import { REFRESH } from "./refresh";

/** 事件列表一次取多少条 */
const INCIDENT_PAGE_SIZE = 20;
/** 依赖追踪沿依赖图走几层 */
const GRAPH_TRACE_DEPTH = 3;

// ============================================================
// 风险
// ============================================================

/** 集群整体风险（仪表盘） */
export function clusterRiskQuery(clusterId: string) {
  return queryOptions({
    queryKey: aiopsKeys.clusterRisk(clusterId),
    queryFn: ({ signal }) => getClusterRisk(clusterId, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/**
 * 风险最高的前 limit 个实体。
 *
 * pollIntervalMs 由页面给：风险页 30 秒；拓扑页 10 秒，暂停自动刷新时传 false。
 */
export function entityRisksQuery(clusterId: string, limit: number, pollIntervalMs: number | false) {
  return queryOptions({
    queryKey: aiopsKeys.entityRisks(clusterId, limit),
    queryFn: ({ signal }) => getEntityRisks(clusterId, "r_final", limit, signal),
    refetchInterval: pollIntervalMs,
    staleTime: pollIntervalMs === false ? 0 : pollIntervalMs,
    placeholderData: (previousRisks, previousQuery) =>
      isQueryOfCluster(previousQuery, clusterId) ? previousRisks : undefined,
    enabled: clusterId !== "",
  });
}

/** 某个实体的风险详情（异常指标、因果树、传播路径）。只在展开或选中时取 */
export function entityRiskDetailQuery(clusterId: string, entityKey: string) {
  return queryOptions({
    queryKey: aiopsKeys.entityRiskDetail(clusterId, entityKey),
    queryFn: ({ signal }) => getEntityRiskDetail(clusterId, entityKey, signal),
    enabled: clusterId !== "" && entityKey !== "",
  });
}

/** 某个实体的指标基线（EMA 学习状态） */
export function entityBaselineQuery(clusterId: string, entityKey: string) {
  return queryOptions({
    queryKey: aiopsKeys.entityBaseline(clusterId, entityKey),
    queryFn: ({ signal }) => getEntityBaseline(clusterId, entityKey, signal),
    enabled: clusterId !== "" && entityKey !== "",
  });
}

// ============================================================
// 依赖图
// ============================================================

/** 集群依赖图。pollIntervalMs：拓扑页 10 秒，暂停自动刷新时传 false */
export function dependencyGraphQuery(clusterId: string, pollIntervalMs: number | false) {
  return queryOptions({
    queryKey: aiopsKeys.graph(clusterId),
    queryFn: ({ signal }) => getGraph(clusterId, signal),
    refetchInterval: pollIntervalMs,
    staleTime: pollIntervalMs === false ? 0 : pollIntervalMs,
    enabled: clusterId !== "",
  });
}

/** 从某个实体出发沿依赖图往上游或下游走到的节点 */
export function graphTraceQuery(clusterId: string, entityKey: string, direction: GraphTraceDirection) {
  return queryOptions({
    queryKey: aiopsKeys.graphTrace(clusterId, entityKey, direction),
    queryFn: ({ signal }) => getGraphTrace(clusterId, entityKey, direction, GRAPH_TRACE_DEPTH, signal),
    enabled: clusterId !== "" && entityKey !== "",
  });
}

// ============================================================
// 事件
// ============================================================

/**
 * 事件列表。state 为空串 = 全部状态。
 * grouped = true：受影响事件由后端折叠进源头的 impacted（拓扑归并）；false：平铺
 */
export function incidentsQuery(clusterId: string, state: string, grouped: boolean) {
  return queryOptions({
    queryKey: aiopsKeys.incidents(clusterId, state, grouped),
    queryFn: ({ signal }) =>
      getIncidents({ cluster: clusterId, state: state || undefined, limit: INCIDENT_PAGE_SIZE, grouped }, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    placeholderData: (previousIncidents, previousQuery) =>
      isQueryOfCluster(previousQuery, clusterId) ? previousIncidents : undefined,
    enabled: clusterId !== "",
  });
}

/** 事件统计（近 7 天，由后端取默认周期） */
export function incidentStatsQuery(clusterId: string) {
  return queryOptions({
    queryKey: aiopsKeys.incidentStats(clusterId),
    queryFn: ({ signal }) => getIncidentStats(clusterId, undefined, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** 事件详情（实体 + 时间线）。只在详情弹窗打开期间取 */
export function incidentDetailQuery(incidentId: string) {
  return queryOptions({
    queryKey: aiopsKeys.incidentDetail(incidentId),
    queryFn: ({ signal }) => getIncidentDetail(incidentId, signal),
    enabled: incidentId !== "",
  });
}

/**
 * 某个实体的历史事件模式（近 30 天，由后端取默认周期）：回答「这个问题是不是老毛病」。
 *
 * entityKey 取事件详情里的根因实体，详情还没回来时为空串、不启用。
 */
export function incidentPatternsQuery(clusterId: string, entityKey: string) {
  return queryOptions({
    queryKey: aiopsKeys.incidentPatterns(clusterId, entityKey),
    queryFn: ({ signal }) => getIncidentPatterns(clusterId, entityKey, undefined, signal),
    enabled: clusterId !== "" && entityKey !== "",
  });
}

/** 新界面事件页的汇总；tz 是看的人的设备时区（后端只用它切天） */
export function incidentsOverviewQuery(clusterId: string, tz: string) {
  return queryOptions({
    queryKey: aiopsKeys.incidentsOverview(clusterId, tz),
    queryFn: ({ signal }) => getIncidentsOverview(clusterId, tz, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** 一起事件的故障链；进行中的事件时间轴一直在长，按慢档刷新 */
export function incidentChainQuery(incidentId: string) {
  return queryOptions({
    queryKey: aiopsKeys.incidentChain(incidentId),
    queryFn: ({ signal }) => getIncidentChain(incidentId, signal),
    enabled: incidentId !== "",
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
  });
}

/** 事件页的列表：前 limit 起（按开始时间倒序，受影响的折叠进源头）与总数；加载更多时 limit 变大，换页期间保留上一份 */
/** 事件列表页的筛选：后端按它筛，各筛选的个数随列表一起返回 */
export type IncidentFilter = "all" | "active" | "resolved" | "unowned" | "postmortem";
const FILTER_PARAMS: Record<IncidentFilter, Partial<IncidentListParams>> = {
  all: {},
  active: { phase: "active" },
  resolved: { phase: "resolved" },
  unowned: { owner: "none" },
  postmortem: { postmortem: "pending" },
};

export function incidentPageQuery(clusterId: string, limit: number, filter: IncidentFilter = "all") {
  return queryOptions({
    queryKey: aiopsKeys.incidentPage(clusterId, limit, filter),
    queryFn: ({ signal }) => getIncidentPage({ cluster: clusterId, limit, grouped: true, ...FILTER_PARAMS[filter] }, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    placeholderData: (previous, previousQuery) => (isQueryOfCluster(previousQuery, clusterId) ? previous : undefined),
    enabled: clusterId !== "",
  });
}

/** 故障链一环的证据：选中那一环时才取 */
export function laneEvidenceQuery(incidentId: string, lane: string) {
  return queryOptions({
    queryKey: aiopsKeys.laneEvidence(incidentId, lane),
    queryFn: ({ signal }) => getLaneEvidence(incidentId, lane, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: incidentId !== "" && lane !== "",
  });
}

/** 事件最近一次调查：正在查时 3 秒一刷，否则慢档；没有 ai.analyze 时不取 */
export function investigationQuery(incidentId: string, enabled: boolean) {
  return queryOptions({
    queryKey: aiopsKeys.investigation(incidentId),
    queryFn: ({ signal }) => getIncidentInvestigation(incidentId, signal),
    refetchInterval: (q) => (q.state.data?.status === "running" ? 3_000 : REFRESH.slow),
    staleTime: REFRESH.fast,
    enabled: enabled && incidentId !== "",
  });
}

/** 能接手事件的人（转交时选）；没有 incident.manage 时不取 */
export function assignableQuery(enabled: boolean) {
  return queryOptions({
    queryKey: aiopsKeys.assignable(),
    queryFn: ({ signal }) => listAssignable(signal),
    staleTime: REFRESH.slow,
    enabled,
  });
}

/** 认领 / 转交 / 放手：成功后重取这起事件的详情与事件列表（处理人与时间线都变了） */
export function incidentOwnerMutation(incidentId: string) {
  return mutationOptions({
    mutationFn: (action: { kind: "claim" } | { kind: "release" } | { kind: "handoff"; toUserId: number; note: string }) => {
      switch (action.kind) {
        case "claim":
          return claimIncident(incidentId);
        case "release":
          return releaseIncident(incidentId).then(() => null);
        case "handoff":
          return handoffIncident(incidentId, action.toUserId, action.note);
      }
    },
    onSuccess: (_owner, _action, _r, context) => {
      void context.client.invalidateQueries({ queryKey: aiopsKeys.incidentDetail(incidentId) });
      void context.client.invalidateQueries({ queryKey: ["aiops", "incident-page"] });
    },
  });
}
