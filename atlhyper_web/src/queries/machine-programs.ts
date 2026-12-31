/**
 * 一台节点或机器上谁在用（要 programs.read；没有时不发请求）
 */
import { queryOptions } from "@tanstack/react-query";
import { getMachinePrograms, getNodePrograms } from "@/api/machines";
import type { ChartSpan } from "@/api/node-metrics";
import { withFields } from "@/lib/unreadable";
import { infraKeys, machineKeys } from "./keys";
import { REFRESH } from "./refresh";

export function machineProgramsQuery(id: string, span: ChartSpan, canRead: boolean) {
  return queryOptions({
    queryKey: machineKeys.programs(id, span),
    queryFn: async ({ signal }) => withFields((await getMachinePrograms(id, span, signal)).data, "state", "lists", "notCounted"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: id !== "" && canRead,
  });
}

export function nodeProgramsQuery(clusterId: string, nodeName: string, span: ChartSpan, canRead: boolean) {
  return queryOptions({
    queryKey: infraKeys.nodePrograms(clusterId, nodeName, span),
    queryFn: async ({ signal }) => withFields((await getNodePrograms(clusterId, nodeName, span, signal)).data, "state", "lists", "notCounted"),
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "" && nodeName !== "" && canRead,
  });
}
