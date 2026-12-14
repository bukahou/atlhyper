/**
 * K8s 资源的个数（GET /api/v2/resources/counts）：基础设施页签与资源左侧分类，顺序由后端给。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type ResourceCounts = components["schemas"]["ResourceCounts"];
export type ResourceKind = components["schemas"]["ResourceKind"];
export type ResourceGroup = components["schemas"]["ResourceGroup"];
/** 页签里不是这一轮采到的一类（后端给，页签据它标「数不全」） */
export type ResourceGroupGap = ResourceCounts["groups"][number]["incomplete"][number];

export function getResourceCounts(clusterId: string, signal?: AbortSignal) {
  return get<ResourceCounts>("/api/v2/resources/counts", { cluster_id: clusterId }, signal);
}
