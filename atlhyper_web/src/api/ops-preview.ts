/**
 * 写操作弹窗里的事实与提醒（GET /api/v2/ops/preview，cluster.operate，只读）。类型由 api/openapi.yaml 生成。
 */
import type { components, paths } from "@/types/api.gen";
import { get } from "./request";

export type OpsPreview = components["schemas"]["OpsPreview"];
export type OpsPreviewPhrase = components["schemas"]["OpsPreviewPhrase"];
export type OpsPreviewCode = components["schemas"]["OpsPreviewCode"];
type PreviewQuery = paths["/api/v2/ops/preview"]["get"]["parameters"]["query"];
export type OpsPreviewKind = PreviewQuery["kind"];
export type OpsPreviewAction = PreviewQuery["action"];

export interface OpsPreviewTarget {
  kind: OpsPreviewKind;
  action: OpsPreviewAction;
  /** node 为空 */
  namespace: string;
  name: string;
  /** 只在调副本数时给：弹窗里填的数（后端据此算节点放不放得下）；还没填时不给 */
  replicas?: PreviewQuery["replicas"];
}

export function getOpsPreview(clusterId: string, target: OpsPreviewTarget, signal?: AbortSignal) {
  const { namespace, ...rest } = target;
  return get<OpsPreview>("/api/v2/ops/preview", { cluster_id: clusterId, ...rest, ...(namespace ? { namespace } : {}) }, signal);
}
