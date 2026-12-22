/**
 * 服务详情「剖析」页签的取数与抓取。能抓哪些 Pod 访客也能看（apm.summary.read）；结果要 profiles.read；抓要 cluster.operate。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { captureProfile, getProfile, getProfileTargets, listProfiles, type ProfileCaptureRequest, type ProfileService } from "@/api/profiles";
import { profileKeys } from "./keys";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

export function profileTargetsQuery({ clusterId, namespace, service, env }: ProfileService) {
  return queryOptions({
    queryKey: profileKeys.targets(clusterId, namespace, service, env),
    queryFn: async ({ signal }) => withFields(await getProfileTargets({ clusterId, namespace, service, env }, signal), "instrumented"),
    refetchInterval: REFRESH.minute,
    enabled: clusterId !== "",
  });
}

export function profileListQuery({ clusterId, namespace, service, env }: ProfileService, canRead: boolean) {
  return queryOptions({
    queryKey: profileKeys.list(clusterId, namespace, service, env),
    queryFn: async ({ signal }) => withFields(await listProfiles({ clusterId, namespace, service, env }, signal), "items"),
    enabled: canRead && clusterId !== "",
  });
}

export function profileDetailQuery(id: string | null, canRead: boolean) {
  return queryOptions({
    queryKey: profileKeys.detail(id ?? ""),
    queryFn: async ({ signal }) => withFields(await getProfile(id ?? "", signal), "kind"),
    enabled: canRead && !!id,
    staleTime: Infinity, // 抓到的结果不会再变
  });
}

/** 抓一次；成功后重取列表 */
export function captureProfileMutation() {
  return mutationOptions({
    mutationFn: (req: ProfileCaptureRequest) => captureProfile(req),
    onSuccess: (_p, req, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: profileKeys.list(req.clusterId, req.namespace, req.service) }),
  });
}
