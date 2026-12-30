/** 事件列表：查询参数、一页的内容与各筛选的个数 */
import type { components } from "@/types/api.gen";
import { listField } from "@/lib/unreadable";
import { get } from "./request";
import type { Incident } from "./aiops";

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
  /** unclear = 查完了但没查清的 */
  cause?: "unclear";
  /** true = 反复出现的，一个对象的一种事只给最近的一起（行上带 repeat） */
  repeated?: boolean;
  /** "true" = 还没好的排在前面 */
  active_first?: "true";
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
  /** 查完了但没查清的有几起、反复出现的有几个对象；旧版主控不给 */
  unclear?: number;
  repeated?: number;
  /** 计划内的中断（不在上面几个数里）；旧版主控不给 */
  expected?: number;
}

/** 事件列表的一页与总数（总数由后端数，不受 limit 约束） */
export interface IncidentPage {
  incidents: Incident[];
  total: number;
  counts?: IncidentCounts;
  /** 看的人没有权限看结论：各行的原因只有查到哪一步 */
  causesHidden: boolean;
  /** 计划内的中断，同一个来源的收成一行；「反复出现」看多少天、至少几次、最近多少天里又出过。旧版主控不给 */
  plannedRepeats: PlannedRepeat[];
  repeatedDays: number;
  repeatedMin: number;
  repeatedAgainDays: number;
}

export type PlannedRepeat = components["schemas"]["PlannedRepeat"];

export async function getIncidentPage({ cluster, ...rest }: IncidentListParams, signal?: AbortSignal): Promise<IncidentPage> {
  const resp = (await get<Partial<Omit<IncidentPage, "incidents">> & { data: Incident[] }>("/api/v2/aiops/incidents", { cluster_id: cluster, ...rest }, signal)).data;
  return {
    incidents: listField(resp?.data), total: resp?.total ?? 0, counts: resp?.counts, causesHidden: resp?.causesHidden ?? false,
    plannedRepeats: resp?.plannedRepeats ?? [], repeatedDays: resp?.repeatedDays ?? 30, repeatedMin: resp?.repeatedMin ?? 3, repeatedAgainDays: resp?.repeatedAgainDays ?? 7,
  };
}
