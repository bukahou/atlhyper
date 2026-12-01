/**
 * 外部探测（S1）的查询键
 */
export const probeKeys = {
  all: ["probes"] as const,
  list: (clusterId: string) => ["probes", "list", { clusterId }] as const,
  config: (clusterId: string) => ["probes", "config", { clusterId }] as const,
  series: (clusterId: string, host: string, window: string) => ["probes", "series", { clusterId, host, window }] as const,
};
