/**
 * 不在 K8s 里的机器的取数与写操作
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import {
  addMachine, getMachine, getMachineHistory, getMachines, removeMachine, rotateMachineToken, setMachineItemQuiet, updateMachine,
  type Machine, type MachineAddInput, type MachineIssued, type MachineItemQuietInput, type MachineUpdateInput,
} from "@/api/machines";
import { withFields } from "@/lib/unreadable";
import { machineKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 一个集群下面的机器 */
export function machinesQuery(clusterId: string) {
  return queryOptions({
    queryKey: machineKeys.list(clusterId),
    queryFn: async ({ signal }) => withFields((await getMachines(clusterId, signal)).data, "machines", "intake"),
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

/** 一台的详情 */
export function machineQuery(id: string) {
  return queryOptions({
    queryKey: machineKeys.detail(id),
    queryFn: async ({ signal }) => withFields((await getMachine(id, signal)).data, "machine", "silences", "scripts"),
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: id !== "",
  });
}

/** 一台最近 hours 小时的曲线（与节点的同一个样子） */
export function machineHistoryQuery(id: string, hours: number) {
  return queryOptions({
    queryKey: machineKeys.history(id, hours),
    queryFn: ({ signal }) => getMachineHistory(id, hours, signal),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: id !== "",
  });
}

const refresh = (client: QueryClient) => void client.invalidateQueries({ queryKey: machineKeys.all });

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

/** 上面的一个脚本不提醒，或重新提醒 */
export function quietMachineItemMutation() {
  return mutationOptions({
    mutationFn: async ({ id, item }: { id: string; item: MachineItemQuietInput }) => {
      await setMachineItemQuiet(id, item);
    },
    onSuccess: (_nothing, _input, _onMutateResult, context) => refresh(context.client),
  });
}
