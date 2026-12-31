/**
 * AIOps 的取数描述 —— 风险、依赖图、事件
 *
 * AIOps 没有演示数据，工厂直接调用 api 层（约定：没有 datasource 的域由工厂直接调 api）。
 * 集群由调用方用 useCurrentCluster 得到；没有选定集群时不启用。
 * AI 报告与深度分析在 aiops-ai.ts。
 */
import { getIncidentPage, type IncidentListParams } from "@/api/incident-list";
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { getIncidentsOverview, getIncidentDetail, getIncidentChain, getIncidentPrograms, getIncidentCodeFixes, getLaneEvidence, getIncidentInvestigation, claimIncident, handoffIncident, releaseIncident, listAssignable, getIncidentStats } from "@/api/aiops";
import { acceptNewUsual, undoNewUsual } from "@/api/new-usual";
import { aiopsKeys } from "./keys";
import { isSameFilterOtherPage } from "./previous-data";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

/** 事件统计（近 7 天，由后端取默认周期） */
export function incidentStatsQuery(clusterId: string) {
  return queryOptions({
    queryKey: aiopsKeys.incidentStats(clusterId),
    queryFn: async ({ signal }) => withFields(await getIncidentStats(clusterId, undefined, signal), "activeIncidents"),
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

/** 新界面事件页的汇总；tz 是看的人的设备时区（后端只用它切天） */
export function incidentsOverviewQuery(clusterId: string, tz: string) {
  return queryOptions({
    queryKey: aiopsKeys.incidentsOverview(clusterId, tz),
    queryFn: async ({ signal }) => withFields(await getIncidentsOverview(clusterId, tz, signal), "daily", "recurring"),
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

/** 事件开始那会儿谁在用（要 programs.read；没有时不发请求） */
export function incidentProgramsQuery(incidentId: string, canRead: boolean) {
  return queryOptions({
    queryKey: aiopsKeys.incidentPrograms(incidentId),
    queryFn: ({ signal }) => getIncidentPrograms(incidentId, signal),
    enabled: incidentId !== "" && canRead,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
  });
}

/** 事件列表页的筛选：后端按它筛，各筛选的个数随列表一起返回 */
export type IncidentFilter = "all" | "active" | "unclear" | "repeated" | "resolved" | "unowned" | "postmortem";
const FILTER_PARAMS: Record<IncidentFilter, Partial<IncidentListParams>> = {
  all: {},
  active: { phase: "active" },
  unclear: { cause: "unclear" },
  repeated: { repeated: true },
  resolved: { phase: "resolved" },
  unowned: { owner: "none" },
  postmortem: { postmortem: "pending" },
};

/** 事件列表：前 limit 起（按开始时间倒序，受影响的折叠进源头）与总数；加载更多时 limit 变大，换页期间保留上一份。
 * 计划内的中断默认不列（收成的几行随列表给），expected = only 时只列它们 */
export function incidentPageQuery(clusterId: string, limit: number, filter: IncidentFilter = "all", expected: "exclude" | "only" = "exclude") {
  return queryOptions({
    queryKey: aiopsKeys.incidentPage(clusterId, limit, filter, expected),
    queryFn: ({ signal }) => getIncidentPage({ cluster: clusterId, limit, grouped: true, active_first: "true", ...FILTER_PARAMS[filter], expected }, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    // 只在「再加载 N 起」（同一集群、同一个筛选，只差条数）时先留着上一份；换筛选不留，免得新筛选下先显示上一个筛选的行与总数
    placeholderData: (previous, previousQuery) =>
      isSameFilterOtherPage(previousQuery, { clusterId, filter, expected, limit, offset: 0 }) ? previous : undefined,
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
/** 读原文要调代码托管，与调查结果分开取；键跟着报告走，换了结论才重取 */
export function incidentCodeFixesQuery(incidentId: string, reportId: number, enabled: boolean) {
  return queryOptions({
    queryKey: aiopsKeys.codeFixes(incidentId, reportId),
    queryFn: ({ signal }) => getIncidentCodeFixes(incidentId, signal),
    staleTime: REFRESH.slow,
    enabled: enabled && incidentId !== "",
  });
}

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

/** 就当新的平时 / 撤回：成功后重取这起事件与事件列表；后端说事件已经不是看到的样子（409）时同样重取 */
export function incidentNewUsualMutation(incidentId: string) {
  const refresh = (client: QueryClient) => {
    void client.invalidateQueries({ queryKey: aiopsKeys.incidentDetail(incidentId) });
    void client.invalidateQueries({ queryKey: ["aiops", "incident-page"] });
  };
  return mutationOptions({
    mutationFn: (action: { kind: "accept"; items: Parameters<typeof acceptNewUsual>[1] } | { kind: "undo" }) =>
      action.kind === "accept" ? acceptNewUsual(incidentId, action.items) : undoNewUsual(incidentId),
    onSuccess: (_done, _action, _r, context) => refresh(context.client),
    onError: (e, _action, _r, context) => {
      if (isAxiosError(e) && e.response?.status === 409) refresh(context.client);
    },
  });
}

/** 认领 / 转交 / 放手（带页面看到的处理人版本）：成功后重取这起事件的详情与事件列表（处理人与时间线都变了）；
 *  后端回冲突（处理人已变、事件已不在进行中）时同样重取，页面换成最新的处理人 */
export function incidentOwnerMutation(incidentId: string) {
  const refresh = (client: QueryClient) => {
    void client.invalidateQueries({ queryKey: aiopsKeys.incidentDetail(incidentId) });
    void client.invalidateQueries({ queryKey: ["aiops", "incident-page"] });
  };
  return mutationOptions({
    mutationFn: (action: ({ kind: "claim" } | { kind: "release" } | { kind: "handoff"; toUserId: number; note: string }) & { ownerVersion: number }) => {
      switch (action.kind) {
        case "claim":
          return claimIncident(incidentId, action.ownerVersion);
        case "release":
          return releaseIncident(incidentId, action.ownerVersion).then(() => null);
        case "handoff":
          return handoffIncident(incidentId, action.toUserId, action.note, action.ownerVersion);
      }
    },
    onSuccess: (_owner, _action, _r, context) => refresh(context.client),
    onError: (e, _action, _r, context) => {
      if (isAxiosError(e) && e.response?.status === 409) refresh(context.client);
    },
  });
}
