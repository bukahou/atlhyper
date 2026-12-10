/**
 * 已有条件 → 修改的请求体（启用开关与编辑弹窗共用）
 */
import type { AlertCondition, ConditionInput } from "@/api/conditions";

export function toConditionInput(c: AlertCondition, patch: Partial<ConditionInput> = {}): ConditionInput {
  return {
    clusterId: c.clusterId,
    name: c.name,
    source: c.source,
    target: c.target,
    metric: c.metric,
    op: c.op,
    threshold: c.threshold.value,
    forSeconds: c.forSeconds,
    severity: c.severity,
    enabled: c.enabled,
    ...patch,
  };
}
