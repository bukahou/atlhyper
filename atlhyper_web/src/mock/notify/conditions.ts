/**
 * 告警条件的演示数据（没有 notify.manage 时整页展示，均为虚构）
 */
import type { ConditionList } from "@/api/conditions";

const at = "2026-11-26T03:00:00Z";

export const MOCK_CONDITIONS: ConditionList = {
  conditions: [
    { id: "cond-demo-1", clusterId: "demo", name: "下单错误率", source: "metric", target: { kind: "service", namespace: "shop", name: "checkout" }, metric: "service.error_rate", op: "gt", threshold: { value: 5, unit: "percent" }, forSeconds: 300, severity: "critical", enabled: true, current: { value: 0.4, unit: "percent", ratio: 0.08, breached: false, entity: "shop/service/checkout", matched: 1 }, incidentId: "", overlap: null, targetError: null, createdBy: "admin", createdAt: at, updatedAt: at },
    { id: "cond-demo-2", clusterId: "demo", name: "数据库内存顶到上限", source: "metric", target: { kind: "pod", namespace: "data", name: "" }, metric: "pod.memory_limit_pct", op: "gt", threshold: { value: 85, unit: "percent" }, forSeconds: 600, severity: "high", enabled: true, current: { value: 97, unit: "percent", ratio: 1.14, breached: true, entity: "data/pod/inventory-db-0", matched: 4 }, incidentId: "", overlap: null, targetError: null, createdBy: "admin", createdAt: at, updatedAt: at },
    { id: "cond-demo-3", clusterId: "demo", name: "节点过热", source: "metric", target: { kind: "node", namespace: "", name: "" }, metric: "node.temperature", op: "gt", threshold: { value: 80, unit: "celsius" }, forSeconds: 300, severity: "medium", enabled: false, current: null, incidentId: "", overlap: null, targetError: null, createdBy: "admin", createdAt: at, updatedAt: at },
  ],
  services: [{ namespace: "shop", name: "checkout", workload: "Deployment/checkout", environments: [] }],
  options: {
    metrics: [
      { key: "service.error_rate", source: "metric", targetKind: "service", unit: "percent" },
      { key: "service.p95", source: "metric", targetKind: "service", unit: "ms" },
      { key: "service.rps", source: "metric", targetKind: "service", unit: "rps" },
      { key: "pod.memory_limit_pct", source: "metric", targetKind: "pod", unit: "percent" },
      { key: "pod.cpu_limit_pct", source: "metric", targetKind: "pod", unit: "percent" },
      { key: "node.cpu", source: "metric", targetKind: "node", unit: "percent" },
      { key: "node.memory", source: "metric", targetKind: "node", unit: "percent" },
      { key: "node.disk", source: "metric", targetKind: "node", unit: "percent" },
      { key: "node.temperature", source: "metric", targetKind: "node", unit: "celsius" },
      { key: "pvc.usage_pct", source: "metric", targetKind: "pvc", unit: "percent" },
      { key: "probe.consecutive_failures", source: "probe", targetKind: "host", unit: "count" },
      { key: "probe.cert_days_left", source: "probe", targetKind: "host", unit: "days" },
      { key: "error_group.count_5m", source: "error_group", targetKind: "error_group", unit: "count", windowSeconds: 300 },
      { key: "error_group.count_15m", source: "error_group", targetKind: "error_group", unit: "count", windowSeconds: 900 },
      { key: "error_group.count_1h", source: "error_group", targetKind: "error_group", unit: "count", windowSeconds: 3600 },
    ],
    forSeconds: [0, 60, 300, 600, 1800],
    severities: ["medium", "high", "critical"],
  },
};
