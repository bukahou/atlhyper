/**
 * 事件时间线的类型（事件详情的响应字段；结论与名称由前端按 i18n 渲染）
 */
import type { components } from "@/types/api.gen";

/** 时间线展示形态的条目类型 */
export type IncidentTimelineKind =
  | "created"
  | "escalated"
  | "severity_raised"
  /** 风险已到更高一档，严重度封顶（原因、本来该到的档、副本数在 cap；封在哪一档也在 severity） */
  | "severity_capped"
  /** 风险降到门槛以下、这一段异常到此结束（之后保持一段时间没回升才进入恢复观察） */
  | "risk_cleared"
  | "recovery_started"
  | "recurred"
  | "closed"
  | "closed_stale"
  | "anomaly"
  /** 其余（旧版本写下的类型），原文在 detail */
  | "note"
  | "claimed"
  /** 转交给自己的那一起点了「我来处理」（接手） */
  | "accepted"
  | "handed_off"
  | "released"
  /** 告警条件命中了这起事件的对象，并进来（条件名在 condition，严重度在 severity） */
  | "condition_matched"
  /** 方案的几步（内容在 plan，批准人在 actor）：批准 / 执行完成 / 达标 / 没成功 / 已改回 / 改回也失败 */
  | "plan_approved"
  | "plan_executed"
  | "plan_succeeded"
  | "plan_failed"
  | "plan_rolled_back"
  | "plan_rollback_failed"
  | "plan_rollback_recovered"
  | "plan_rollback_not_recovered"
  | "plan_rollback_unjudged"
  /** 批准之后、指令被 Agent 取走之前撤回了（谁撤的在 actor；AtlHyper 自己撤的 plan.auto 为真，为什么在 plan.code） */
  | "plan_withdrawn"
  /** 批准之后事件已经恢复，指令当时已被取走，照常执行 */
  | "plan_recovered_after_taken"
  /** 方案下结论之后才到的执行回执（成没成在 plan.code） */
  | "plan_receipt"
  /** 有人核实了待核实的方案（谁在 actor，生效了没有在 plan.code，写的那句话在 note） */
  | "plan_verified"
  /** 白名单里的方案没有自动执行：原因在 plan.code；自动执行要的几项没齐时没有代码，缺的几项在 plan.gaps */
  | "plan_auto_held"
  /** 复发了、但没有重新自动调查（原因与上次的时刻在 skip） */
  | "investigation_skipped"
  /** 恢复后稳定够久又出问题，另开了一起，这一起到此结束（后一起与稳定了多久在 followedBy） */
  | "followed_by"
  /** 调查没产出结论就结束了（原因在 failure；人点的谁点的在 actor、补充说明在 note） */
  | "investigation_failed"
  /** 计划内的中断转成正常故障（原来算哪一种、为什么转在 expected） */
  | "expected_overdue"
  | "new_usual"
  | "new_usual_undone";

/** 时间线展示形态：状态与严重度的变化 + 合并后的检测记录 */
export interface IncidentTimelineItem {
  at: string;
  kind: IncidentTimelineKind;
  /** @unit 百分制 [0, 100]；anomaly 条目没有 */
  risk?: number | null;
  /** created / severity_raised 带：low / medium / high / critical */
  severity?: string | null;
  /** anomaly：合并了几条检测 */
  count?: number | null;
  /** anomaly：合并范围的首条时刻 */
  firstAt?: string | null;
  /** anomaly：合并范围的末条时刻 */
  lastAt?: string | null;
  /** recovery_started：subject_deleted = 对象已删除（不是风险回落）；note：unreadable = 这一条结构化记录读不出来（不给原文） */
  reason?: string | null;
  /** claimed / handed_off / released：谁做的 */
  actor?: string | null;
  /** handed_off：转给谁 */
  target?: string | null;
  /** handed_off：留言 */
  note?: string | null;
  /** condition_matched：哪条告警条件 */
  condition?: string | null;
  /** condition_matched：看的人没有通知设置权限，条件名不给（condition 为空） */
  conditionHidden?: boolean;
  /** condition_matched：自带检测并进来时是哪一项、哪个域名 */
  detector?: { key: "probe_unreachable" | "cert_expiring" | "machine_silent" | "machine_script_failed" | "machine_script_late" | "machine_container_stopped" | "disk_filling" | "hardware_failing" | "middleware_trouble"; target: string } | null;
  /** plan_*：哪个方案、改什么、改哪个对象、结果的说明代码 */
  plan?: IncidentTimelinePlan | null;
  /** investigation_skipped：为什么没有（重新）自动调查（距上次太近 / 24 小时内次数够了 / 归成一组 / 额度用完）、上次在几点、当时的间隔与上限（结构见规格） */
  skip?: components["schemas"]["InvestigationSkip"] | null;
  /** followed_by：另开的后一起、恢复后稳定了多久（秒）、当时「多久之内算同一起」的门槛（秒） */
  followedBy?: { nextIncidentId: string; stableSeconds: number; recurWithinSeconds: number } | null;
  /** investigation_failed：哪一步、人点的还是自动、原因（错误码）、开始时刻与退回的情况（结构见规格） */
  failure?: components["schemas"]["IncidentInvestigationFailure"] | null;
  /** new_usual / new_usual_undone：是哪几项、各是多少（谁做的在 actor） */
  newUsual?: components["schemas"]["NewUsualItem"][];
  /** expected_overdue：原来算哪一种计划内、叫什么、为什么转 */
  expected?: components["schemas"]["ExpectedOverdueDetail"] | null;
  /** severity_capped：原因码、按风险本来该到的档、封在哪一档、当时的可用与期望副本数 */
  cap?: components["schemas"]["SeverityCap"] | null;
}

/** 时间线里方案那几条的内容 */
export interface IncidentTimelinePlan {
  id: string;
  change: string;
  namespace: string;
  name: string;
  /** 结果的说明代码；没有为空串 */
  code: string;
  /** plan_approved：AtlHyper 按白名单自己执行的（不是人批准的） */
  auto: boolean;
  /** plan_approved：批准那一刻缺的几项（人批准照常执行）；plan_auto_held：缺了哪几项所以没自动执行（后端给码） */
  gaps: PlanNeedGap[];
  /** plan_failed：对象被谁接管了、所以停下；没有为 null */
  takenOver: components["schemas"]["PlanTakenOver"] | null;
  /** 这一步说的那条指令执行没有、凭什么知道的（后端给码）；没有为空串 */
  execution: components["schemas"]["PlanFacts"]["execution"];
}

/** 方案执行前缺的一项（码由后端给） */
export type PlanNeedGap = components["schemas"]["PlanNeedGap"];
