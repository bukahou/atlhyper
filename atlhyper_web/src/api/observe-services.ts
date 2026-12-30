/**
 * 新界面的服务列表（GET /api/v2/observe/services）：按应用分块，每行可直接渲染。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type ServiceListView = components["schemas"]["ServiceListView"];
export type ServiceRow = components["schemas"]["ServiceRow"];
/** 清单上的一块：一个应用在一组环境里的服务 */
export type ServiceApp = components["schemas"]["ServiceApp"];
export type ServiceOperation = components["schemas"]["ServiceOperation"];
export type ServiceDetailView = components["schemas"]["ServiceDetailView"];
export type ServiceCall = components["schemas"]["ServiceCall"];
export type ServiceCallsUnresolved = components["schemas"]["ServiceCallsUnresolved"];
export type ServiceMapView = components["schemas"]["ServiceMapView"];
export type ServiceMapNode = ServiceMapView["nodes"][number];

/** 顶栏的时间：相对范围传 time_range（如 "1h"），绝对范围传起止时间；都不传 = 最近 15 分钟（快照） */
export interface ServiceWindowParams {
  time_range?: string;
  start_time?: string;
  end_time?: string;
}

/** envGroup：只看这一组环境的；空串 = 全部 */
export function getServiceRows(clusterId: string, window: ServiceWindowParams, envGroup = "", signal?: AbortSignal) {
  return get<ServiceListView>("/api/v2/observe/services", { cluster_id: clusterId, ...window, ...(envGroup ? { env_group: envGroup } : {}) }, signal);
}

/** env：看哪个环境（空串 = 未标环境）；不给时后端按这个服务有几个环境定（只有一个就看它，几个时让人选） */
export function getServiceDetail(clusterId: string, namespace: string, name: string, window: ServiceWindowParams, env?: string, signal?: AbortSignal) {
  return get<ServiceDetailView>(
    `/api/v2/observe/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`,
    { cluster_id: clusterId, ...window, ...(env !== undefined ? { env } : {}) },
    signal,
  );
}

export type ServiceReleases = components["schemas"]["ServiceReleases"];
export type ServiceRelease = components["schemas"]["ServiceRelease"];

/** 服务详情图上的发布标记与每次发布前后的对比（时间窗与详情同一种写法） */
export function getServiceReleases(clusterId: string, namespace: string, name: string, window: ServiceWindowParams, signal?: AbortSignal) {
  return get<ServiceReleases>(`/api/v2/observe/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/releases`, { cluster_id: clusterId, ...window }, signal);
}

export function getServiceMap(clusterId: string, window: ServiceWindowParams, signal?: AbortSignal) {
  return get<ServiceMapView>("/api/v2/observe/services/map", { cluster_id: clusterId, ...window }, signal);
}
