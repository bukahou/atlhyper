/**
 * 每页顶上那句结论的句子模板（代码 → 句子）。代码清单与后端一致（规格里的 InsightCode），日文在 ui-insight-ja.ts。
 */
import type { InsightCode } from "@/api/insight";

export const insightZh = {
  // 少一个或多一个代码都编译不过（与生成的 InsightCode 对齐）
  codes: {
    "infra.offline": "{offline} 个节点离线（共 {total} 个）。",
    "infra.memory_tight": "{total} 个节点都在线，{node} 内存吃紧。",
    "infra.disk": "{total} 个节点都在线，{node} 的磁盘要注意。",
    "infra.ok": "{total} 个节点都在线，资源充裕。",
    "infra.node_memory": "它的内存用到了 {pct}%。",
    "infra.node_disk": "它的主磁盘用到了 {pct}%。",
    "infra.pod_restarting": "上面的 {pod} 已经重启了 {restarts} 次。",
    "infra.usage": "CPU 用了 {cpuPct}%，内存 {memoryPct}%。",
    "infra.hardware": "{node} {part}，建议检查一下。",
    "infra.hardware_more": "另外还有 {count} 个节点的硬件要注意。",
    "infra.nodes_no_reading": "{count} 个节点没有读数。",
    "node.memory_tight": "内存用到 {pct}%。",
    "node.pressure_from": "压力来自 {pod}。",
    "node.disk": "主磁盘用到 {pct}%。",
    "node.ok": "一切正常。",
    "node.no_reading": "这个节点现在没有读数。",
    "node.usage": "CPU 用了 {cpuPct}%，内存 {memoryPct}%。",
    "node.pod_restarting": "{pod} 已经重启了 {restarts} 次。",
    "node.others_ok": "节点上其他 {count} 个 Pod 都没重启过。",
    "node.hardware": "这个节点{part}，建议检查一下。",
    "node.hardware_ok": "硬件检查全部通过。",
  } satisfies Record<InsightCode, string> as Record<InsightCode, string>,
  parts: {
    disk_await: "有一块磁盘响应变慢",
    cpu_temp: "CPU 温度偏高",
    disk_temp: "磁盘温度偏高",
    other_temp: "有部件温度偏高",
    undervolt: "供电不足",
    fan: "风扇异常",
    cpu_freq: "CPU 被降频",
  } as Record<string, string>,
  actions: {
    view_node: "看 {ref}",
    view_capacity: "看容量",
  },
  unavailable: "AtlHyper 现在还说不出这一页的结论。",
};
