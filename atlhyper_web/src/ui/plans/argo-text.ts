/**
 * 对象归 Argo CD 管时的第一句话（纯函数，只做展示映射）：拦不拦、会不会被改回由后端判好（blocked / reverted），
 * 这里按同步策略选一句。方案与资源页的操作弹窗各有一套文案，键相同。
 */
import type { ActionPlan } from "@/api/plans";
import { fill } from "@/lib/format/template";

type Argo = NonNullable<ActionPlan["argo"]>;

export interface ArgoLeadText {
  /** 读不到同步策略 */
  unknown: string;
  /** 会很快被改回：开了自动纠偏 */
  selfHeal: string;
  /** 会很快被改回：只开了自动同步（git 有新提交时同步） */
  autoSync: string;
  /** 没开自动同步：照常生效，下次同步改回 */
  reverted: string;
  /** 不改清单的动作（重启）：不受同步影响。没有这一句的（方案）不说 */
  unaffected?: string;
}

export function argoLead(argo: Argo, s: ArgoLeadText): string {
  const tpl = !argo.policyKnown ? s.unknown : argo.blocked ? (argo.selfHeal ? s.selfHeal : s.autoSync) : argo.reverted ? s.reverted : (s.unaffected ?? "");
  return tpl ? fill(tpl, { app: argo.app }) : "";
}
