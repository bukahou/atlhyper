/**
 * 变更列表空着时写什么（变更页、首页、资源抽屉与服务详情共用）：看的这段时间里才开始看这个集群时，
 * 再往前没在看，不说成「没有变更」。从什么时候开始看由后端给（recordedSince，一直在看的不带）。
 */
import type { ChangeRowsResponse } from "@/api/changes";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";

export function changesEmptyText(data: Pick<ChangeRowsResponse, "recordedSince"> | undefined, none: string, since: string): string {
  return data?.recordedSince ? fill(since, { at: shortDateTime(data.recordedSince, new Date()) }) : none;
}
