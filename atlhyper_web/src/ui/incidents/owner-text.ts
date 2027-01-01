/**
 * 处理人一栏与时间线里方案那几条的写法（纯函数，只做展示映射）：状态、谁批准的、AtlHyper 自己执行的都由后端判好。
 */
import type { Incident } from "@/api/aiops";
import type { IncidentTimelinePlan } from "@/types/incident-view";
import { fill } from "@/lib/format/template";

export interface OwnerCopy {
  none: string;
  selfRecovered: string;
  /** 没人认领、因失联关闭的（关闭不等于恢复） */
  lostClosed: string;
  /** 计划内的中断，不需要认领 */
  notNeeded: string;
  planRecovered: string;
  planRecoveredHidden: string;
  /** 恢复了，有达标的方案，但说不清是不是它的作用 */
  planUnclear: string;
  atlhyper: string;
  namesSep: string;
}

/** 没人认领时处理人一栏的那句：按方案恢复（谁批准了几份）/ 自己恢复的 / 因失联关闭的 / 计划内的不需要认领 / 没人认领 */
export function recoveredText(status: Incident["ownerStatus"], rec: Incident["planRecovery"], copy: OwnerCopy): string {
  if (status === "plan_recovered" && rec) {
    const names = [...rec.approvedBy, ...(rec.auto ? [copy.atlhyper] : [])];
    return names.length > 0 ? fill(copy.planRecovered, { names: names.join(copy.namesSep), n: rec.plans }) : fill(copy.planRecoveredHidden, { n: rec.plans });
  }
  if (status === "plan_unclear" && rec) return fill(copy.planUnclear, { n: rec.plans });
  if (status === "lost_closed") return copy.lostClosed;
  if (status === "not_needed") return copy.notNeeded;
  return status === "self_recovered" ? copy.selfRecovered : copy.none;
}

/** 时间线里方案那几条；不是方案的条目返回 null */
export function planTimelineText(
  x: { kind: string; actor?: string | null; plan?: IncidentTimelinePlan | null },
  copy: Record<string, string>,
  changes: Record<string, string>,
  someone: string,
): string | null {
  if (!x.plan) return null;
  const key = x.plan.auto && copy[`${x.kind}_auto`] ? `${x.kind}_auto` : x.kind;
  // 抓剖析（只读）没有观察、没有达标：有它自己的说法时用它
  // 有没有执行回执分开写：没有回执的不写成执行完成
  const template = (x.plan.change === "capture_profile" && copy[`${key}_capture`]) || copy[`${key}_${x.plan.execution}`] || copy[key];
  if (!template) return null;
  return fill(template, { actor: x.actor || someone, change: changes[x.plan.change] ?? x.plan.change, object: `${x.plan.namespace}/${x.plan.name}` });
}
