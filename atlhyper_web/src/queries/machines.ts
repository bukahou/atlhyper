/**
 * 不在 K8s 里的机器的取数与写操作
 */
import { infiniteQueryOptions, mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import {
  addMachine, getMachine, getMachineHistory, getMachines, queryMachineLogs, removeMachine, rotateMachineToken, setMachineAutoUpdate, setMachineItemQuiet,
  updateAllMachinePrograms, updateMachine, updateMachineProgram,
  type Machine, type MachineAddInput, type MachineIssued, type MachineItemQuietInput, type MachineLogPage, type MachineLogQuery, type MachineUpdateInput,
} from "@/api/machines";
import type { HistorySpan } from "@/api/node-metrics";
import { withFields } from "@/lib/unreadable";
import { infraKeys, machineKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 一个集群下面的机器 */
export function machinesQuery(clusterId: string) {
  return queryOptions({
    queryKey: machineKeys.list(clusterId),
    queryFn: async ({ signal }) => withFields((await getMachines(clusterId, signal)).data, "machines", "intake", "updates"),
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

/** 一台的详情 */
export function machineQuery(id: string) {
  return queryOptions({
    queryKey: machineKeys.detail(id),
    queryFn: async ({ signal }) => withFields((await getMachine(id, signal)).data, "machine", "silences", "scripts", "containers"),
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: id !== "",
  });
}

/** 一台这一段的曲线（与节点的同一个样子） */
export function machineHistoryQuery(id: string, span: HistorySpan) {
  return queryOptions({
    queryKey: machineKeys.history(id, span),
    queryFn: ({ signal }) => getMachineHistory(id, span, signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: id !== "",
  });
}

const LOGS_PER_PAGE = 50;

/** 一页日志：字段缺了、不是数组时当成读不懂，不当成没有 */
const readLogs = async (id: string, query: MachineLogQuery, signal?: AbortSignal) => withFields((await queryMachineLogs(id, query, signal)).data, "logs", "points", "origins", "window");

/**
 * 一台机器的日志，按后端给的 nextOffset 往前翻；往前翻的页都在第一页的那段时间里。
 * 不自动刷新：每看一次都记审计
 */
export function machineLogPagesQuery(id: string, filter: MachineLogQuery, canRead: boolean) {
  return infiniteQueryOptions({
    queryKey: machineKeys.logs(id, filter),
    queryFn: ({ signal, pageParam }) => readLogs(id, { ...filter, ...pageParam, limit: LOGS_PER_PAGE }, signal),
    initialPageParam: {} as MachineLogQuery,
    getNextPageParam: (last: MachineLogPage, pages: MachineLogPage[]): MachineLogQuery | undefined =>
      last.nextOffset === null ? undefined : { offset: last.nextOffset, since: undefined, startTime: pages[0].window.from, endTime: pages[0].window.to },
    staleTime: Infinity,
    enabled: id !== "" && canRead,
  });
}

/** 一台机器最近一天的几条错误日志；不自动刷新，同上 */
export function machineErrorLogsQuery(id: string, canRead: boolean) {
  return queryOptions({
    queryKey: machineKeys.errorLogs(id),
    queryFn: ({ signal }) => readLogs(id, { level: "error", since: "24h", limit: 5 }, signal),
    staleTime: REFRESH.minute,
    enabled: id !== "" && canRead,
  });
}

/** 登记、改、拿掉之后：机器自己的与节点页那张表一起重取 */
function refresh(client: QueryClient) {
  void client.invalidateQueries({ queryKey: machineKeys.all });
  void client.invalidateQueries({ queryKey: infraKeys.all });
}

/** 令牌明文只交给调用方一次。⛔ 不作为 mutation 的返回值：那会留在 MutationCache 里 */
type Deliver = { deliver: (issued: MachineIssued) => void };

/** 登记一台 */
export function addMachineMutation() {
  return mutationOptions({
    mutationFn: async ({ deliver, ...input }: MachineAddInput & Deliver): Promise<Machine> => {
      const issued = (await addMachine(input)).data;
      deliver(issued);
      return issued.machine;
    },
    onSuccess: (_machine, _input, _onMutateResult, context) => refresh(context.client),
  });
}

/** 换一枚令牌 */
export function rotateMachineTokenMutation() {
  return mutationOptions({
    mutationFn: async ({ id, deliver }: { id: string } & Deliver): Promise<Machine> => {
      const issued = (await rotateMachineToken(id)).data;
      deliver(issued);
      return issued.machine;
    },
    onSuccess: (_machine, _input, _onMutateResult, context) => refresh(context.client),
  });
}

/** 改它平时会不会关机，或收什么；一次改一样 */
export function updateMachineMutation() {
  return mutationOptions({
    mutationFn: async ({ id, ...change }: { id: string } & MachineUpdateInput) => {
      await updateMachine(id, change);
    },
    onSuccess: (_nothing, _input, _onMutateResult, context) => refresh(context.client),
  });
}

/** 吊销并拿掉 */
export function removeMachineMutation() {
  return mutationOptions({
    mutationFn: async (id: string) => {
      await removeMachine(id);
    },
    onSuccess: (_nothing, _id, _onMutateResult, context) => refresh(context.client),
  });
}

/** 叫一台把上面的程序换成主控带着的那一版 */
export function updateProgramMutation() {
  return mutationOptions({
    mutationFn: async (id: string) => {
      await updateMachineProgram(id);
    },
    onSettled: (_nothing, _error, _id, _onMutateResult, context) => refresh(context.client),
  });
}

/** 一个集群里能换的全部；返回排上了几台 */
export function updateAllProgramsMutation() {
  return mutationOptions({
    mutationFn: async (clusterId: string) => (await updateAllMachinePrograms(clusterId)).data,
    onSettled: (_result, _error, _clusterId, _onMutateResult, context) => refresh(context.client),
  });
}

/** 开、关一个集群的自动更新 */
export function autoUpdateMutation() {
  return mutationOptions({
    mutationFn: async ({ clusterId, enabled }: { clusterId: string; enabled: boolean }) => {
      await setMachineAutoUpdate(clusterId, enabled);
    },
    onSuccess: (_nothing, _input, _onMutateResult, context) => refresh(context.client),
  });
}

/** 上面的一个脚本、一个容器不提醒，或重新提醒 */
export function quietMachineItemMutation() {
  return mutationOptions({
    mutationFn: async ({ id, item }: { id: string; item: MachineItemQuietInput }) => {
      await setMachineItemQuiet(id, item);
    },
    onSuccess: (_nothing, _input, _onMutateResult, context) => refresh(context.client),
  });
}
