/**
 * 代码改动与代码来源的取数（code.read；没有权限时不发请求）；登记（github.manage）成功后重取代码来源
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import {
  deleteCodeRegistration,
  getCodeChanges,
  getCodeSource,
  getCodeSources,
  putCodeRegistrations,
  type CodeChangesParams,
  type CodeRegistrationRequest,
} from "@/api/code";
import { codeSourceKeys } from "./keys";
import { REFRESH } from "./refresh";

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
    queryFn: ({ signal }) => getCodeSource(clusterId, namespace, name, env, signal),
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
