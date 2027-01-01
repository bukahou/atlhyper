/**
 * 调副本数而对象归 HPA 管时的一句话（纯函数，只做展示映射）：拦不拦由后端判好（方案带 hpa 即不执行）。
 */
import type { ActionPlan } from "@/api/plans";
import { fill } from "@/lib/format/template";

type HPA = NonNullable<ActionPlan["hpa"]>;

export function hpaLead(hpa: HPA, tpl: string): string {
  return fill(tpl, { name: hpa.name, min: hpa.minReplicas, max: hpa.maxReplicas, current: hpa.currentReplicas });
}
