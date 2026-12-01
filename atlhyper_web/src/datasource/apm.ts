/**
 * 旧界面用的两个链路小工具（延迟分布、从拓扑取某服务的依赖）。新界面的读函数在 queries/apm-fetch.ts。
 * 旧界面删除时一并删除。
 */
import { mockGetLatencyDistribution } from "@/mock/apm";
import type { Dependency, Topology, TraceSummary } from "@/types/model/apm";

/** 延迟分布直方图 — 纯计算，入参为已加载的 traces */
export function getLatencyDistribution(traces: TraceSummary[]) {
  return mockGetLatencyDistribution(traces);
}

/** 从 topology 数据派生某服务的依赖列表 */
export function getDependenciesFromTopology(serviceName: string, topology: Topology | null): Dependency[] {
  if (!topology) return [];

  const nodeMap = new Map(topology.nodes.map((n) => [n.id, n]));

  // 找出该服务作为 source 的所有 edges
  const deps: Dependency[] = [];
  for (const edge of topology.edges) {
    // source 格式: "namespace/serviceName"，匹配 serviceName
    const sourceService = edge.source.split("/").pop() ?? "";
    if (sourceService !== serviceName) continue;

    const targetNode = nodeMap.get(edge.target);
    const name = targetNode?.name ?? edge.target;
    const type = targetNode?.type ?? "service";

    deps.push({
      name,
      type,
      callCount: edge.callCount,
      avgMs: edge.avgMs,
      errorRate: edge.errorRate,
      impact: 0, // 后面统一计算
    });
  }

  // 计算 impact
  const maxTotal = Math.max(...deps.map((d) => d.callCount * d.avgMs), 1);
  for (const dep of deps) {
    dep.impact = (dep.callCount * dep.avgMs) / maxTotal;
  }

  return deps;
}
