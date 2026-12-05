/**
 * 变更时间线（GET /api/v2/changes）：快照比对发现的变更 + AtlHyper 下发的写指令。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type ChangeItem = components["schemas"]["ChangeItem"];
export type ChangeKind = components["schemas"]["ChangeKind"];
export type ChangeListResponse = components["schemas"]["ChangeListResponse"];
export type ChangeOrigin = components["schemas"]["ChangeOrigin"];

export interface ChangeListParams {
  from?: string;
  to?: string;
  /** namespace/type/name */
  entity?: string;
  namespace?: string;
  kinds?: ChangeKind[];
  origins?: ChangeOrigin[];
  limit?: number;
  offset?: number;
}

export function getChanges(clusterId: string, params: ChangeListParams = {}, signal?: AbortSignal) {
  const { kinds, origins, ...rest } = params;
  return get<ChangeListResponse>(
    "/api/v2/changes",
    { cluster_id: clusterId, ...rest, ...(kinds?.length ? { kinds: kinds.join(",") } : {}), ...(origins?.length ? { origins: origins.join(",") } : {}) },
    signal,
  );
}
