/**
 * 写操作弹窗打开时取一次「现在的状态」（调副本数时填的数变了再取）。每次打开都重取（不用缓存里的旧数），失败不重试：弹窗照样能执行。
 */
import { keepPreviousData, queryOptions } from "@tanstack/react-query";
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
    // 调副本数时填的数一变就重取：取到之前先留着上一份，弹窗不闪
    placeholderData: keepPreviousData,
    enabled: clusterId !== "" && target.name !== "",
  });
}
