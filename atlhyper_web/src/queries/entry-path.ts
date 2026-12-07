/**
 * 入口路径（设置 → 集群）的取数与写操作。没有 clusters.manage 时页面整页演示数据，不发请求
 */
import { mutationOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { declareEntryComponent, getEntryPath, removeEntryComponent, type EntryComponentInput } from "@/api/entry-path";
import { adminKeys } from "./keys";
import { REFRESH } from "./refresh";

function invalidate(client: QueryClient, clusterId: string): void {
  void client.invalidateQueries({ queryKey: adminKeys.entryPath(clusterId) });
}

/** 一个集群的入口路径；自动推的一段随快照变，按慢节奏刷新 */
export function entryPathQuery(clusterId: string, enabled: boolean) {
  return queryOptions({
    queryKey: adminKeys.entryPath(clusterId),
    queryFn: async ({ signal }) => (await getEntryPath(clusterId, signal)).data.data,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "",
  });
}

/** 声明一项；不合格时错误原样抛给调用方（按字段与原因代码写成话） */
export function declareEntryComponentMutation() {
  return mutationOptions({
    mutationFn: async ({ clusterId, input }: { clusterId: string; input: EntryComponentInput }) => (await declareEntryComponent(clusterId, input)).data.data,
    onSuccess: (_v, { clusterId }, _onMutateResult, context) => invalidate(context.client, clusterId),
  });
}

/** 删一项 */
export function removeEntryComponentMutation() {
  return mutationOptions({
    mutationFn: async ({ clusterId, id }: { clusterId: string; id: number }) => {
      await removeEntryComponent(clusterId, id);
    },
    onSuccess: (_v, { clusterId }, _onMutateResult, context) => invalidate(context.client, clusterId),
  });
}
