/**
 * 写操作弹窗打开时取一次「现在的状态」。每次打开都重取（不用缓存里的旧数），失败不重试：弹窗照样能执行。
 */
import { queryOptions } from "@tanstack/react-query";
import { getOpsPreview, type OpsPreviewTarget } from "@/api/ops-preview";
import { opsKeys } from "./keys-ui";

export function opsPreviewQuery(clusterId: string, target: OpsPreviewTarget) {
  return queryOptions({
    queryKey: opsKeys.preview(clusterId, target),
    queryFn: async ({ signal }) => (await getOpsPreview(clusterId, target, signal)).data,
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    enabled: clusterId !== "" && target.name !== "",
  });
}
