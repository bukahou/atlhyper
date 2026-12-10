/**
 * 代码改动的取数（code.read；没有权限时不发请求）
 */
import { queryOptions } from "@tanstack/react-query";
import { getCodeChanges, type CodeChangesParams } from "@/api/code";
import { REFRESH } from "./refresh";

export function codeChangesQuery(clusterId: string, p: CodeChangesParams, enabled = true) {
  return queryOptions({
    queryKey: ["code-changes", clusterId, p],
    queryFn: ({ signal }) => getCodeChanges(clusterId, p, signal),
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "" && (!!p.service || !!p.workload),
  });
}
