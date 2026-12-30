/**
 * 代码改动与代码来源的取数（code.read；没有权限时不发请求）；登记（github.manage）成功后重取代码来源
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import {
  deleteCodeRegistration,
  getCodeChanges,
  getCodeCommit,
  getCodePathHistory,
  getCodeSnippet,
  getErrorCode,
  type CodeTarget,
  getCodeSource,
  getCodeSources,
  putCodeRegistrations,
  type CodeChangesParams,
  type CodeRegistrationRequest,
} from "@/api/code";
import type { TimeRangeParams } from "@/lib/time-range";
import { codeSourceKeys } from "./keys";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

export function codeChangesQuery(clusterId: string, p: CodeChangesParams, enabled = true) {
  return queryOptions({
    queryKey: ["code-changes", clusterId, p],
    queryFn: ({ signal }) => getCodeChanges(clusterId, p, signal),
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "" && (!!p.service || !!p.workload),
  });
}

/** 一个集群的服务的代码来源 */
export function codeSourcesQuery(clusterId: string, enabled = true) {
  return queryOptions({
    queryKey: codeSourceKeys.list(clusterId),
    queryFn: ({ signal }) => getCodeSources(clusterId, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: enabled && clusterId !== "",
  });
}

/** 一个服务的代码来源（env 空串 = 没报环境） */
export function codeSourceQuery(clusterId: string, namespace: string, name: string, env: string, enabled = true) {
  return queryOptions({
    queryKey: codeSourceKeys.detail(clusterId, namespace, name, env),
    queryFn: async ({ signal }) => withFields(await getCodeSource(clusterId, namespace, name, env, signal), "source", "evidence"),
    staleTime: REFRESH.standard,
    enabled: enabled && clusterId !== "" && name !== "",
  });
}

/** 一批登记；成功后重取代码来源 */
export function registerCodeSourcesMutation() {
  return mutationOptions({
    mutationFn: (req: CodeRegistrationRequest) => putCodeRegistrations(req),
    onSuccess: (_result, _req, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: codeSourceKeys.all }),
  });
}

/** 删一条登记；成功后重取代码来源 */
export function unregisterCodeSourceMutation() {
  return mutationOptions({
    mutationFn: async ({ namespace, service, environment }: { namespace: string; service: string; environment: string | null }) => {
      await deleteCodeRegistration(namespace, service, environment);
    },
    onSuccess: (_result, _v, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: codeSourceKeys.all }),
  });
}

/** 一种错误的代码位置与新旧判断（要调 GitHub：页面懒加载，不拖慢错误详情本身） */
export function errorCodeQuery(clusterId: string, fingerprint: string, range: TimeRangeParams, enabled = true) {
  return queryOptions({
    queryKey: ["error-code", clusterId, fingerprint, range],
    queryFn: async ({ signal }) => withFields(await getErrorCode(clusterId, fingerprint, range, signal), "headline", "origin", "frames"),
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "" && fingerprint !== "",
  });
}

/** 一个文件的几行（按提交寻址，结果不会变） */
export function codeSnippetQuery(clusterId: string, t: CodeTarget, path: string, line: number, around: number, enabled = true) {
  return queryOptions({
    queryKey: ["code-snippet", clusterId, t, path, line, around],
    queryFn: async ({ signal }) => withFields(await getCodeSnippet(clusterId, t, path, line, around, signal), "lines"),
    staleTime: Infinity,
    enabled: enabled && clusterId !== "" && path !== "" && line > 0,
  });
}

/** 一个提交改了什么 */
export function codeCommitQuery(clusterId: string, t: CodeTarget, sha: string, enabled = true) {
  return queryOptions({
    queryKey: ["code-commit", clusterId, t, sha],
    queryFn: ({ signal }) => getCodeCommit(clusterId, t, sha, signal),
    staleTime: Infinity,
    enabled: enabled && clusterId !== "" && sha !== "",
  });
}

/** 文件或目录的修改历史 */
export function codeHistoryQuery(clusterId: string, t: CodeTarget, path: string, limit: number, enabled = true) {
  return queryOptions({
    queryKey: ["code-history", clusterId, t, path, limit],
    queryFn: ({ signal }) => getCodePathHistory(clusterId, t, path, limit, signal),
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "",
  });
}
