/**
 * 服务详情「剖析」页签的取数与抓取。能抓哪些 Pod 访客也能看（apm.summary.read）；结果要 profiles.read；抓要 cluster.operate。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { captureProfile, getProfile, getProfileTargets, listProfiles, type ProfileCaptureRequest, type ProfileService } from "@/api/profiles";
import { profileKeys } from "./keys";
import { REFRESH } from "./refresh";

export function profileTargetsQuery({ clusterId, namespace, service, env }: ProfileService) {
  return queryOptions({
    queryKey: profileKeys.targets(clusterId, namespace, service, env),
    queryFn: ({ signal }) => getProfileTargets({ clusterId, namespace, service, env }, signal),
    refetchInterval: REFRESH.minute,
    enabled: clusterId !== "",
  });
}

export function profileListQuery({ clusterId, namespace, service, env }: ProfileService, canRead: boolean) {
  return queryOptions({
    queryKey: profileKeys.list(clusterId, namespace, service, env),
    queryFn: ({ signal }) => listProfiles({ clusterId, namespace, service, env }, signal),
    enabled: canRead && clusterId !== "",
  });
}

export function profileDetailQuery(id: string | null, canRead: boolean) {
  return queryOptions({
    queryKey: profileKeys.detail(id ?? ""),
    queryFn: ({ signal }) => getProfile(id ?? "", signal),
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
