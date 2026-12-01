/**
 * 告警条件的取数与写操作（设置 · 通知「告警条件」页签）。要 notify.manage —— 有没有由调用方传进来；
 * 没有时页面用演示数据（不经过这里）。「现在」一列随条件判断每 30 秒变，列表按同样的节奏刷新。
 */
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import { createCondition, deleteCondition, listConditions, previewCondition, updateCondition, type ConditionInput } from "@/api/conditions";
import { REFRESH } from "./refresh";
import { notifyKeys } from "./keys";

export function conditionsQuery(clusterId: string, canManageNotifications: boolean) {
  return queryOptions({
    queryKey: notifyKeys.conditions(clusterId),
    queryFn: ({ signal }) => listConditions(clusterId, signal),
    refetchInterval: REFRESH.slow,
    enabled: canManageNotifications && clusterId !== "",
  });
}

/** 新建（id 为空）或修改一条条件；成功后重取列表 */
export function saveConditionMutation() {
  return mutationOptions({
    mutationFn: ({ id, input }: { id: string | null; input: ConditionInput }) => (id ? updateCondition(id, input) : createCondition(input)),
    onSuccess: (_saved, { input }, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: notifyKeys.conditions(input.clusterId) }),
  });
}

export function deleteConditionMutation() {
  return mutationOptions({
    mutationFn: ({ id }: { id: string; clusterId: string }) => deleteCondition(id),
    onSuccess: (_r, { clusterId }, _onMutateResult, context) => context.client.invalidateQueries({ queryKey: notifyKeys.conditions(clusterId) }),
  });
}

/** 回放过去 7 天（只读，点了才查：要经 Agent 聚合 7 天的历史） */
export function previewConditionMutation() {
  return mutationOptions({ mutationFn: (input: ConditionInput) => previewCondition(input) });
}
