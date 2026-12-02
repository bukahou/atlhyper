/**
 * 集群资源的取数描述 —— 核心资源（Pod / Node / Deployment / Service / Namespace / Ingress / Event）
 *
 * 每个工厂返回一份 queryOptions：键、取数函数、轮询间隔、启用条件。
 * - 列表：按默认档轮询；没有选定集群（clusterId 为空）时不启用
 * - 详情：键里带 namespace 与 name，目标不完整时不启用；不轮询（只在弹窗打开期间存在）
 *
 * 工作负载 / 存储 / 策略类资源按侧边栏分组放在 cluster-*.ts；
 * 经指令通道读取的内容（日志、ConfigMap / Secret 的值）在 cluster-content.ts。
 */
import { queryOptions } from "@tanstack/react-query";
import { getEventOverview, getEventsByResource } from "./cluster-fetch";
import { clusterKeys, type EventSubject } from "./keys";
import { REFRESH } from "./refresh";

// ============================================================
// Event
// ============================================================

/** 集群事件概览（实时） */
export function eventOverviewQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.events(clusterId),
    queryFn: ({ signal }) => getEventOverview({ ClusterID: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

/** 某个资源自己的事件时间线（详情弹窗的「事件」标签页）。只在标签页打开时取一次 */
export function resourceEventsQuery(clusterId: string, subject: EventSubject) {
  return queryOptions({
    queryKey: clusterKeys.resourceEvents(clusterId, subject),
    queryFn: ({ signal }) =>
      getEventsByResource(
        { cluster_id: clusterId, kind: subject.kind, namespace: subject.namespace, name: subject.name },
        signal,
      ),
    enabled: clusterId !== "" && subject.name !== "",
  });
}
