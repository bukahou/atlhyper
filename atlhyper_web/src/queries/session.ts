/**
 * 会话级数据的取数描述（全站只需要一份）
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { getAuthProviders, login } from "@/api/auth";
import { getClusterList } from "@/api/cluster";
import type { LoginRequest } from "@/types/auth";

// 外部登录的发起地址：只是拼一个地址（整页跳转用），不发请求。登录框从这里取，不直接碰 api 层
export { externalLoginURL } from "@/api/auth";
import { sessionKeys } from "./keys";
import { REFRESH } from "./refresh";
import { listField } from "@/lib/unreadable";

/** 已接入的集群列表。慢速轮询：新接入的集群与 OTel 可用性变化会自己出现；空着时问得勤一点（后端刚重启，集群一会儿就报上来） */
export function clusterListQuery() {
  return queryOptions({
    queryKey: sessionKeys.clusterList(),
    queryFn: async ({ signal }) => listField((await getClusterList(signal)).data?.clusters),
    refetchInterval: (query) => (query.state.data?.length === 0 ? REFRESH.fast : REFRESH.slow),
    staleTime: REFRESH.slow,
  });
}

/**
 * 外部登录方式（未启用时为空列表）。只有登录页用。
 * 有哪几种不会变；暂时连不上的（available 为假）隔一会儿再问，恢复了按钮自己能点。
 */
export function authProvidersQuery() {
  return queryOptions({
    queryKey: sessionKeys.authProviders(),
    queryFn: async ({ signal }) => (await getAuthProviders(signal)).data.data ?? [],
    refetchInterval: (query) => (query.state.data?.some((p) => !p.available) ? REFRESH.fast : false),
    staleTime: REFRESH.slow,
  });
}

/** 用户名密码登录。返回访问令牌、它的有效时长与用户，由调用方写进 authStore */
export function loginMutation() {
  return mutationOptions({
    mutationFn: async (credentials: LoginRequest) => (await login(credentials)).data.data,
  });
}
