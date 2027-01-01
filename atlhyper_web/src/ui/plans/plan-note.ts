/**
 * 方案行下面那一句说明（纯函数，只做展示映射）：待批准且有期限的写到期时刻；其余按最后一步的说明代码出话。
 */
import type { ActionPlan } from "@/api/plans";
import type { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { unmetText } from "./criteria-text";

type StepCode = Exclude<ActionPlan["steps"][number]["code"], "">;

// 规格里的全部步骤说明代码与要不要另写一句（达标 / 没达标由状态本身说清）：漏了一个编译不过，测试再核对要写的中日文都有
const STEP_CODES: Record<StepCode, boolean> = {
  criteria_met: false,
  criteria_not_met: false,
  command_failed: true,
  resumed: true,
  not_delivered: true,
  not_issued: true,
  result_unknown: true,
  changed_elsewhere: true,
  no_data: true,
  target_missing: true,
  container_gone: true,
  incident_closed: true,
  not_approved_in_time: true,
  superseded: true,
  rollout_done: true,
  awaiting_controller: true,
  controller_caught_up: true,
  controller_behind: true,
  too_few_requests: true,
  pods_rebuilt: true,
  restart_unconfirmed: true,
  resume_unverified: true,
  resume_managed: true,
  left_too_long: true,
  rollback_managed: true,
  incident_reopened: true,
  target_replaced: true,
  target_changed: true,
  profile_captured: false,
  profile_unreached: true,
  no_profile_target: true,
  rollback_recovered: false, // 改回后的结果由 afterRollbackText 说
  rollback_not_recovered: false,
  withdrawn: true,
  incident_recovered: true,
  auto_disabled: true,
  recovered_after_taken: false, // 之后还有别的步，另由 recoveredAfterTakenText 一直写着
  late_success: true,
  late_failure: true,
  late_rollback_success: true,
  late_rollback_failure: true,
  conflicting_receipts: true,
  result_unverified: true,
  previous_unverified: true,
  verified_effective: false, // 核实由 verificationText 说
  verified_not_effective: false,
};
export const PLAN_STEP_CODES = (Object.keys(STEP_CODES) as StepCode[]).filter((c) => STEP_CODES[c]);

type IrreversibleReason = Exclude<ActionPlan["irreversibleReason"], "">;

// 规格里改不回去的全部原因：漏了一个编译不过，测试再核对每一种都有中日文
const IRREVERSIBLE_REASONS: Record<IrreversibleReason, true> = {
  restart: true,
  unset_before: true,
  target_missing: true,
  target_unverified: true,
  read_only: true,
};
export const PLAN_IRREVERSIBLE_REASONS = Object.keys(IRREVERSIBLE_REASONS) as IrreversibleReason[];

/** 批准弹窗里「没达标会怎样」：能改回去说会改回；改不回去按后端给的原因说 */
export function confirmRevertText(p: ActionPlan, s: (typeof incidentsZh)["plans"]): string {
  if (p.reversible) return s.confirmRevert;
  return (p.irreversibleReason && s.irreversible[p.irreversibleReason]) || s.confirmNoRevert;
}

// 下结论之后补记的执行回执：状态不变，不是新的结论
const RECEIPT_CODES = new Set<string>(["late_success", "late_failure", "late_rollback_success", "late_rollback_failure", "conflicting_receipts"] satisfies StepCode[]);

// 有人核实过：同样不改状态
const VERIFIED_CODES = new Set<string>(["verified_effective", "verified_not_effective"] satisfies StepCode[]);

/** 现在这个状态是哪一步定下的（跳过之后补记的回执与人的核实） */
function conclusionStep(p: ActionPlan): ActionPlan["steps"][number] | undefined {
  return p.steps.findLast((st) => !RECEIPT_CODES.has(st.code) && !VERIFIED_CODES.has(st.code));
}

/** 对象被谁、什么时候接管了；没有为空串 */
export function takenOverText(by: ActionPlan["steps"][number]["takenOver"], s: (typeof incidentsZh)["plans"], now: Date): string {
  return by ? fill(s.takenOver[by.kind], { by: by.by, time: by.at ? shortDateTime(by.at, now) + " " : "" }) : "";
}

/** 最近一次核实：谁、什么时候、实际生效了没有、看到了什么；没核实过为空串 */
export function verificationText(p: ActionPlan, s: (typeof incidentsZh)["plans"], now: Date): string {
  const st = p.steps.findLast((x) => VERIFIED_CODES.has(x.code));
  if (!st) return "";
  const text = fill(s.verify.verified, { who: st.actor || s.verify.someone, time: shortDateTime(st.at, now), outcome: st.code === "verified_effective" ? s.verify.outcome.effective : s.verify.outcome.not_effective });
  return st.note ? `${text}${s.noteSep}${fill(s.verify.verifiedNote, { note: st.note })}` : text;
}

/** 补记的回执，一份一句 */
export function receiptNotes(p: ActionPlan, s: (typeof incidentsZh)["plans"]): string[] {
  return p.steps.filter((st) => RECEIPT_CODES.has(st.code)).map((st) => s.codes[st.code]);
}

export function planNote(p: ActionPlan, s: (typeof incidentsZh)["plans"], now: Date): string {
  if (p.status === "proposed" && p.expiresAt) return fill(s.expiresAt, { time: shortDateTime(p.expiresAt, now) });
  // 已改回之后的那几步（盯恢复没有）由 afterRollbackText 说
  const code = p.status !== "rolled_back" ? (conclusionStep(p)?.code ?? "") : "";
  // 还待核实时，为什么没有自动改回已经写在待核实那一句里
  const note = (code && !(code === "result_unverified" && p.needsVerification) && s.codes[code]) || "";
  return [note, takenOverText(conclusionStep(p)?.takenOver ?? null, s, now)].filter(Boolean).join(s.noteSep);
}

/** 批准之后事件已恢复、指令当时已被取走：有过这一步就一直写着（之后的步不盖掉它） */
export function recoveredAfterTakenText(p: ActionPlan, s: (typeof incidentsZh)["plans"]): string {
  return p.steps.some((st) => st.code === "recovered_after_taken") ? s.codes.recovered_after_taken : "";
}

/** 改回去之后服务恢复没有（后端按同一套条件再盯一段的结果）；没改回过、升级前就已改回的为 null */
export function afterRollbackText(p: ActionPlan, s: (typeof incidentsZh)["plans"]): { text: string; tone: "ok" | "crit" | "warn" | "mut2" } | null {
  const last = conclusionStep(p);
  switch (p.afterRollback) {
    case "":
      return null;
    case "watching":
      return { text: s.afterRollback.watching, tone: "mut2" };
    case "recovered":
      return { text: s.afterRollback.recovered, tone: "ok" };
    case "not_recovered":
      return { text: [s.afterRollback.not_recovered, unmetText(last?.unmet ?? [], s)].filter(Boolean).join(s.noteSep), tone: "crit" };
    case "unjudged":
      return { text: [fill(s.afterRollback.unjudged, { why: s.afterRollback.why[last?.code ?? ""] ?? s.afterRollback.whyUnknown }), unmetText(last?.unmet ?? [], s)].filter(Boolean).join(s.noteSep), tone: "warn" };
  }
}
