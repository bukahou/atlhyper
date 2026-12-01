/**
 * 新界面的服务列表（GET /api/v2/observe/services）：每行可直接渲染，按影响排序。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type ServiceListView = components["schemas"]["ServiceListView"];
export type ServiceRow = components["schemas"]["ServiceRow"];
export type ServiceDetailView = components["schemas"]["ServiceDetailView"];
export type ServiceCall = components["schemas"]["ServiceCall"];
export type ServiceMapView = components["schemas"]["ServiceMapView"];
export type ServiceMapNode = ServiceMapView["nodes"][number];

export function getServiceRows(clusterId: string, signal?: AbortSignal) {
  return get<ServiceListView>("/api/v2/observe/services", { cluster_id: clusterId }, signal);
}

export function getServiceDetail(clusterId: string, namespace: string, name: string, signal?: AbortSignal) {
  return get<ServiceDetailView>(`/api/v2/observe/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`, { cluster_id: clusterId }, signal);
}

export function getServiceMap(clusterId: string, signal?: AbortSignal) {
  return get<ServiceMapView>("/api/v2/observe/services/map", { cluster_id: clusterId }, signal);
}
