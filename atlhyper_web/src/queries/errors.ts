/**
 * 错误合并的取数与「标为已知」。列表与详情要 apm.summary.read（访客也有）；堆栈、样例、日志由后端按权限给或不给。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { getErrorGroup, listErrorGroups, markErrorGroupKnown, type ErrorListFilter } from "@/api/errors";
import type { TimeRangeParams } from "@/lib/time-range";
import { errorKeys } from "./keys";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

export function errorListQuery(clusterId: string, range: TimeRangeParams, filter: ErrorListFilter, enabled = true) {
  return queryOptions({
    queryKey: errorKeys.list(clusterId, range, filter),
    queryFn: async ({ signal }) => withFields(await listErrorGroups(clusterId, range, filter, signal), "items", "summary", "services", "perStep"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "",
  });
}

export function errorDetailQuery(clusterId: string, fingerprint: string, range: TimeRangeParams) {
  return queryOptions({
    queryKey: errorKeys.detail(clusterId, fingerprint, range),
    queryFn: async ({ signal }) => withFields(await getErrorGroup(clusterId, fingerprint, range, signal), "group", "locks"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && fingerprint !== "",
  });
}

/** 标为已知；成功后列表与这一种的详情重取 */
export function markErrorKnownMutation() {
  return mutationOptions({
    mutationFn: ({ clusterId, fingerprint }: { clusterId: string; fingerprint: string }) => markErrorGroupKnown(clusterId, fingerprint),
    onSuccess: (_r, { clusterId }, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: errorKeys.cluster(clusterId) }),
  });
}
