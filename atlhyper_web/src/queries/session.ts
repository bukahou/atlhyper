/**
 * 会话级数据的取数描述（全站只需要一份）
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { acceptSetupCode, changeOwnPassword, confirmIdentity, getAccountRules, getAuthProviders, login, takeRefusedAccount } from "@/api/auth";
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

/** 刚才没让进来的是哪个账号。后端只给一次，所以取到就不再问；没有时为 null */
export function refusedAccountQuery(enabled: boolean) {
  return queryOptions({
    queryKey: sessionKeys.refusedAccount(),
    queryFn: async () => (await takeRefusedAccount()).data.data, // ⛔ 不随卸载取消：取消了再取就没有了
    staleTime: Infinity,
    retry: false,
    enabled,
  });
}

/** 登录与密码的规则（密码几位、设定码管多久、错几次起锁）：不随时间变 */
export function accountRulesQuery() {
  return queryOptions({
    queryKey: sessionKeys.accountRules(),
    queryFn: async ({ signal }) => (await getAccountRules(signal)).data.data,
    staleTime: Infinity,
  });
}

/** 交密码的几个：用完马上从缓存里丢掉（缓存留着提交的内容） */
const FORGET_AT_ONCE = { gcTime: 0 } as const;

/** 凭设定码设密码。session 为 null = 设好了，但这台没登录上，要用新密码登录 */
export function acceptSetupCodeMutation() {
  return mutationOptions({
    ...FORGET_AT_ONCE,
    mutationFn: async (request: Parameters<typeof acceptSetupCode>[0]) => {
      const { data, sessionsKept, programsKept } = (await acceptSetupCode(request)).data;
      return { session: data, sessionsKept, programsKept };
    },
  });
}

/** 改自己的密码。这台的登录已在内部换成新的一条；signedIn 为假时要用新密码重新登录 */
export function changeOwnPasswordMutation() {
  return mutationOptions({
    ...FORGET_AT_ONCE,
    mutationFn: async (request: Parameters<typeof changeOwnPassword>[0]) => {
      const answer = await changeOwnPassword(request);
      return { endedSessions: answer.endedSessions, signedIn: answer.data !== null, sessionsKept: answer.sessionsKept, programsKept: answer.programsKept };
    },
  });
}

/** 确认是本人（再交一次密码） */
export function confirmIdentityMutation() {
  return mutationOptions({
    ...FORGET_AT_ONCE,
    mutationFn: async (password: string) => void (await confirmIdentity(password)),
  });
}

/** 用户名密码登录。返回访问令牌、它的有效时长与用户，由调用方写进 authStore */
export function loginMutation() {
  return mutationOptions({
    ...FORGET_AT_ONCE,
    mutationFn: async (credentials: LoginRequest) => (await login(credentials)).data.data,
  });
}
