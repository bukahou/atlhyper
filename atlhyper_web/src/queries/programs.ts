/**
 * 外部程序的连接：已连接的程序、断开，与允许页
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { endOtherLogins } from "@/api/auth";
import { allowProgram, continueConnection, denyProgram, disconnectAllOwnPrograms, disconnectOwnProgram, getOwnPrograms, type ConnectDecision } from "@/api/programs";
import { programKeys } from "./keys";

export type { ConnectedProgram, ConnectPrompt, ConnectStep, MCPDataKind, OwnPrograms } from "@/api/programs";

/** 本人已连接的程序；userId 进键：换了账号就是另一份。没登录时给 undefined，不发请求 */
export function ownProgramsQuery(userId: number | undefined) {
  return queryOptions({
    queryKey: programKeys.own(userId ?? 0),
    queryFn: async ({ signal }) => (await getOwnPrograms(signal)).data.data,
    enabled: userId !== undefined,
  });
}

/** 没断干净时它可能已经不在列表里了，也重取 */
const reload = (client: QueryClient) => void client.invalidateQueries({ queryKey: programKeys.all });

/** 断开一个 */
export function disconnectProgramMutation() {
  return mutationOptions({
    mutationFn: async (programId: string) => void (await disconnectOwnProgram(programId)),
    onSettled: (_done, _error, _id, _onMutateResult, context) => reload(context.client),
  });
}

/** 退出别处的登录，这台留着；连着的外部程序一起断开（没断干净写在结果里） */
export function endOtherLoginsMutation() {
  return mutationOptions({
    mutationFn: async () => (await endOtherLogins()).data.data,
    onSettled: (_ended, _error, _none, _onMutateResult, context) => reload(context.client),
  });
}

/** 断开全部（改密码、退出别处的登录时没断干净，再来一次） */
export function disconnectAllProgramsMutation() {
  return mutationOptions({
    mutationFn: async () => void (await disconnectAllOwnPrograms()),
    onSettled: (_done, _error, _none, _onMutateResult, context) => reload(context.client),
  });
}

/**
 * 允许页：要问什么。里面是一次性的凭证，离开这一页就从缓存里丢掉；不自己重取 —— 每取一次换一张凭证，正在看的那一张也还能用
 */
export function connectStepQuery(request: string, userId: number | undefined) {
  return queryOptions({
    queryKey: programKeys.connect(request, userId ?? 0),
    queryFn: async ({ signal }) => (await continueConnection(request, signal)).data.data,
    enabled: request !== "" && userId !== undefined,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  });
}

/** 点了允许或拒绝：返回浏览器要去的地址（带着一次性的授权码，不留在缓存里） */
export function decideConnectionMutation() {
  return mutationOptions({
    gcTime: 0,
    mutationFn: async ({ allow, decision, leave }: { allow: boolean; decision: ConnectDecision; leave: (address: string) => void }) => {
      const { redirectUrl } = (await (allow ? allowProgram(decision) : denyProgram(decision))).data.data;
      leave(redirectUrl ?? "");
    },
  });
}
