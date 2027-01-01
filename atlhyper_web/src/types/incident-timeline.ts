/**
 * 事件时间线的类型（事件详情的响应字段；结论与名称由前端按 i18n 渲染）
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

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
export type IncidentTimelineItem = Schemas["AIOpsIncidentTimelineItem"];

/** 时间线里方案那几条的内容 */
export type IncidentTimelinePlan = Schemas["AIOpsIncidentTimelinePlan"];

/** 方案执行前缺的一项（码由后端给） */
export type PlanNeedGap = components["schemas"]["PlanNeedGap"];
