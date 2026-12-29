/**
 * 环境体检：这个集群是什么样，每一样数据到没到、没到的为什么、怎么开。判断全在后端。类型由 api/openapi.yaml 生成。
 */
import type { EnvironmentBrief, EnvironmentCheck, EnvironmentCluster, EnvironmentKey } from "@/types/environment";
import { get, put } from "./request";

export async function getEnvironmentCheck(clusterId: string, signal?: AbortSignal): Promise<EnvironmentCheck> {
  return (await get<EnvironmentCheck>("/api/v2/environment", { cluster_id: clusterId }, signal)).data;
}

export async function getEnvironmentBrief(clusterId: string, signal?: AbortSignal): Promise<EnvironmentBrief> {
  return (await get<EnvironmentBrief>("/api/v2/environment/brief", { cluster_id: clusterId }, signal)).data;
}

export async function listEnvironmentClusters(signal?: AbortSignal): Promise<{ clusters: EnvironmentCluster[] }> {
  return (await get<{ clusters: EnvironmentCluster[] }>("/api/v2/environment/clusters", undefined, signal)).data;
}

/** 总览最上面那一条里的这几样先不管：记在自己的账号上 */
export async function dismissEnvironmentNotice(clusterId: string, items: EnvironmentKey[]): Promise<void> {
  await put("/api/v2/environment/dismissed", { clusterId, items });
}
