/**
 * 侧栏写哪个集群（纯函数）：「没取到列表」「还没报上来」「确实没有」分开说。
 */
export type ClusterLabel =
  | { kind: "current"; clusterId: string }
  /** 列表还没有结果：先写上次选中的 */
  | { kind: "remembered"; clusterId: string }
  /** 列表取到了但是空的，而这台浏览器上次选过一个：后端重启后集群要过一会儿才报上来 */
  | { kind: "awaiting"; clusterId: string }
  | { kind: "loading" }
  | { kind: "unknown" }
  | { kind: "none" };

export function clusterLabel(input: { clusterId: string; list: { clusterId: string }[] | undefined; failed: boolean }): ClusterLabel {
  const { clusterId, list, failed } = input;
  if (!list) {
    if (clusterId) return { kind: "remembered", clusterId };
    return failed ? { kind: "unknown" } : { kind: "loading" };
  }
  if (list.some((c) => c.clusterId === clusterId)) return { kind: "current", clusterId };
  return clusterId ? { kind: "awaiting", clusterId } : { kind: "none" };
}
