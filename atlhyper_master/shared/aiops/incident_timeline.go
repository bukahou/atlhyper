// incident_timeline.go 事件的时间线：记进库里的种类与各种结构化的内容，与给页面展示的条目。

package aiops

import "time"

// IncidentTimeline 事件时间线条目
type IncidentTimeline struct {
	ID         int64     `json:"id"`
	IncidentID string    `json:"incidentId"`
	Timestamp  time.Time `json:"timestamp"`
	EventType  string    `json:"eventType"`
	EntityKey  string    `json:"entityKey"`
	Detail     string    `json:"detail"`
}

// 时间线事件类型常量
const (
	TimelineAnomalyDetected     = "anomaly_detected"
	TimelineStateChange         = "state_change"
	TimelineMetricSpike         = "metric_spike"
	TimelineRootCauseIdentified = "root_cause_identified"
	TimelineRecoveryStarted     = "recovery_started"
	// TimelineRiskCleared 这一段异常结束：风险降到清除门槛以下、之后一直保持到进入恢复观察的那一刻（进入恢复观察时补记，
	// 时刻早于同时写的 recovery_started；之前的版本没有这一条，异常结束按 recovery_started 算）。展示条目的种类与它同名
	TimelineRiskCleared    = "risk_cleared"
	TimelineRecurrence     = "recurrence"
	TimelineSeverityRaised = "severity_raised"
	// TimelineSeverityCapped 严重度被封顶（风险已到更高一档）；Detail 为 SeverityCap 的 JSON，每起事件一条。展示条目的种类与它同名
	TimelineSeverityCapped = "severity_capped"
	// 处理流程：Detail 是 OwnerChangeDetail 的 JSON
	TimelineClaimed   = "claimed"
	TimelineHandedOff = "handed_off"
	TimelineReleased  = "released"
	// TimelineConditionMatched 告警条件并入；Detail 为 ConditionMatchDetail 的 JSON
	TimelineConditionMatched = "condition_matched"
	// 方案的几步（方案模块写；实体键是改动的对象，Detail 是 PlanStepDetail 的 JSON）
	TimelinePlanApproved       = "plan_approved"        // 批准并开始执行（AtlHyper 按白名单自己执行的，批准人为 atlhyper）
	TimelinePlanExecuted       = "plan_executed"        // 执行完成，开始观察
	TimelinePlanSucceeded      = "plan_succeeded"       // 观察期满，达标，改动保留
	TimelinePlanFailed         = "plan_failed"          // 失败（下发失败、对象不在、没法判或没达标又改不回去；原因在说明代码）
	TimelinePlanRolledBack     = "plan_rolled_back"     // 没达标，已改回原值
	TimelinePlanRollbackFailed = "plan_rollback_failed" // 没达标，改回原值也失败了
	// 改回去之后再盯一段的结果（没法判的原因在说明代码）
	TimelinePlanRollbackRecovered    = "plan_rollback_recovered"
	TimelinePlanRollbackNotRecovered = "plan_rollback_not_recovered"
	TimelinePlanRollbackUnjudged     = "plan_rollback_unjudged"
	// TimelinePlanWithdrawn 批准之后、指令被 Agent 取走之前撤掉了（谁撤的在 Detail 的 actor，为什么在说明代码）
	TimelinePlanWithdrawn = "plan_withdrawn"
	// TimelinePlanReceipt 方案下结论之后才到的执行回执（成没成、与结论反不反在说明代码 late_* / conflicting_receipts）
	TimelinePlanReceipt = "plan_receipt"
	// TimelinePlanVerified 有人核实了待核实的方案：实际生效了没有在说明代码 verified_*，谁核实的在 actor，写的那句话在 note
	TimelinePlanVerified = "plan_verified"
	// TimelinePlanRecoveredAfterTaken 批准之后事件已经恢复，但指令当时已被 Agent 取走，照做
	TimelinePlanRecoveredAfterTaken = "plan_recovered_after_taken"
	TimelinePlanAutoHeld            = "plan_auto_held" // 白名单里的方案没有自动执行：原因在说明代码（model.PlanHeld*）；自动执行要的几项没齐时没有代码，缺的几项在 Detail 的 gaps
	// TimelineInvestigationSkipped 没有（重新）自动调查：距上次太近、24 小时内次数够了、归成一组只查代表、调用前额度已用完、主体在测试工具名单里；
	// Detail 为 InvestigationSkip 的 JSON。展示条目的种类与它同名
	TimelineInvestigationSkipped = "investigation_skipped"
	// TimelineFollowedBy 恢复后稳定够久又出问题，另开了一起，这一起到此结束（关闭，原因为已恢复）；
	// Detail 为 FollowedByDetail 的 JSON。展示条目的种类与它同名
	TimelineFollowedBy = "followed_by"
	// TimelineExpectedOverdue 计划内的中断转成正常故障；Detail 为 ExpectedOverdueDetail 的 JSON。展示条目的种类与它同名
	TimelineExpectedOverdue = "expected_overdue"
	// TimelineNewUsual 人认作了新的平时、这一起就此关闭；TimelineNewUsualUndone 之后又撤回了。
	// Detail 都是 NewUsualDetail 的 JSON，展示条目的种类与它们同名
	TimelineNewUsual       = "new_usual"
	TimelineNewUsualUndone = "new_usual_undone"
)

// StateChangeDetail 状态、严重度变化那几类时间线的内容：state_change、severity_raised、recovery_started、recurrence。
// 老记录的 Detail 是一句话，读法见 detect/aiops/incident 的 oldStateChange
type StateChangeDetail struct {
	To       EntityState `json:"to,omitempty"`       // 变成哪个状态；severity_raised 状态没变，不写
	Severity string      `json:"severity,omitempty"` // severity_raised：新的档位
	Risk     *int        `json:"risk,omitempty"`     // 那一刻的风险分 0–100；建事件、关闭、对象已删除的不写
	// Reason 关闭：为什么关（CloseReason*）；recovery_started：subject_deleted = 对象已删除，不是风险回落
	Reason string `json:"reason,omitempty"`
}

// ExpectedOverdueDetail 转成正常故障那一条：原来算哪一种计划内（ExpectedKind*）、叫什么、为什么转（Overdue*）
type ExpectedOverdueDetail struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Reason string `json:"reason"`
	// LabelHidden 看的人没有通知设置的权限，维护时段的名字不给（Label 为空串）；只在出接口时标，不落库
	LabelHidden bool `json:"labelHidden,omitempty"`
}

// FollowedByDetail 另开了一起那一条：后一起的编号、从恢复到后一起开始稳定了多久、当时「多久之内算同一起」的门槛
type FollowedByDetail struct {
	NextIncidentID     string `json:"nextIncidentId"`
	StableSeconds      int64  `json:"stableSeconds"`
	RecurWithinSeconds int    `json:"recurWithinSeconds"`
}

// TimelinePlanKinds 方案那几种时间线类型（展示条目的种类与它同名）
var TimelinePlanKinds = []string{
	TimelinePlanApproved, TimelinePlanExecuted, TimelinePlanSucceeded, TimelinePlanFailed, TimelinePlanRolledBack, TimelinePlanRollbackFailed,
	TimelinePlanRollbackRecovered, TimelinePlanRollbackNotRecovered, TimelinePlanRollbackUnjudged,
	TimelinePlanWithdrawn, TimelinePlanRecoveredAfterTaken, TimelinePlanReceipt, TimelinePlanVerified, TimelinePlanAutoHeld,
}

// PlanStepDetail 方案那几条时间线的内容（结构化，读回时不解析文字）
type PlanStepDetail struct {
	PlanID string `json:"planId"`
	Change string `json:"change"`          // 改动类型（scale / update_image / restart / set_resources / rollback_image）
	Actor  string `json:"actor,omitempty"` // plan_approved：谁批准的（atlhyper = AtlHyper 按白名单自己执行）；plan_withdrawn：谁撤回的（atlhyper = 理由不成立了自己撤的）；plan_verified：谁核实的
	Code   string `json:"code,omitempty"`  // 结果的说明代码（如 criteria_met、command_failed）；没有为空
	// Gaps plan_approved：批准那一刻缺的几项（自动执行要的几项；空数组 = 都齐，改版前的为 null）；plan_auto_held：缺的几项
	Gaps []PlanNeedGap `json:"gaps,omitempty"`
	// Note plan_verified：核实的人写的那句话
	Note string `json:"note,omitempty"`
	// TakenOver plan_failed：对象被谁接管了、所以停下；没有为 nil
	TakenOver *PlanTakenOver `json:"takenOver,omitempty"`
	// Execution 这一步说的那条指令执行没有、凭什么知道的（model.PlanExec*；已改回、改回失败说的是改回去那条）；改版前的没有
	Execution string `json:"execution,omitempty"`
}

// PlanTakenOver 方案的对象被谁、在什么时候接管了
type PlanTakenOver struct {
	Kind string `json:"kind"` // model.PlanTakenBy*
	By   string `json:"by"`   // 谁：客户端名、指令号、HPA 或 Argo 应用名；对象被重建的为空串
	At   string `json:"at"`   // 什么时候（RFC 3339，UTC）；不知道（HPA、Argo）为空串，按那一步的时刻说「发现」
}

// PlanNeedGap 方案执行前缺的一项（Need 取 model.PlanNeed* 之一）
type PlanNeedGap struct {
	Need string `json:"need"`
	// Unverified 核对不了（读不到、读库出错）：按缺算
	Unverified bool `json:"unverified"`
}

// 时间线展示条目的种类
const (
	TimelineItemCreated          = "created"
	TimelineItemEscalated        = "escalated"
	TimelineItemSeverityRaised   = "severity_raised"
	TimelineItemRecoveryStarted  = "recovery_started"
	TimelineItemRiskCleared      = TimelineRiskCleared
	TimelineItemRecurred         = "recurred"
	TimelineItemClosed           = "closed"
	TimelineItemClosedStale      = "closed_stale"
	TimelineItemAnomaly          = "anomaly" // 合并后的检测记录
	TimelineItemNote             = "note"    // 其余（旧版本写下的类型），原文放在 Detail
	TimelineItemClaimed          = "claimed"
	TimelineItemAccepted         = "accepted" // 转交给自己的那一起点了「我来处理」（接手）
	TimelineItemHandedOff        = "handed_off"
	TimelineItemReleased         = "released"
	TimelineItemConditionMatched = "condition_matched"
	TimelineItemFollowedBy       = TimelineFollowedBy
	// TimelineItemInvestigationSkipped 复发了、但没有重新自动调查（内容在 Skip）
	TimelineItemInvestigationSkipped = TimelineInvestigationSkipped
	// TimelineItemSeverityCapped 严重度被封顶（内容在 Cap）
	TimelineItemSeverityCapped = TimelineSeverityCapped
	// TimelineItemExpectedOverdue 计划内的中断转成正常故障（内容在 Expected）
	TimelineItemExpectedOverdue = TimelineExpectedOverdue
	// TimelineItemNewUsual / TimelineItemNewUsualUndone 认作新的平时、撤回（谁在 Actor，哪几项在 NewUsual）
	TimelineItemNewUsual       = TimelineNewUsual
	TimelineItemNewUsualUndone = TimelineNewUsualUndone
)

// OwnerChangeDetail 认领 / 转交 / 放手那一条时间线的内容（结构化，读回时不解析文字）
// ConditionMatchDetail 告警条件并入的时间线详情（结构化，读时不解析文字）
type ConditionMatchDetail struct {
	ConditionID string `json:"conditionId"` // 条件编号（同一段里不重复记）；自带检测为空串
	Condition   string `json:"condition"`   // 条件名；自带检测为空串
	Severity    string `json:"severity"`    // 条件的严重度
	// DetectorKey / Target 自带检测并入时：哪一项、哪个域名（用户条件为空串）
	DetectorKey string `json:"detectorKey,omitempty"`
	Target      string `json:"target,omitempty"`
}

// IncidentTimelineItem 时间线的一条展示记录
type IncidentTimelineItem struct {
	At       time.Time  `json:"at"`
	Kind     string     `json:"kind"`
	Risk     *int       `json:"risk,omitempty"`     // 0–100
	Severity string     `json:"severity,omitempty"` // severity_raised 的新档位
	Count    int        `json:"count,omitempty"`    // anomaly：合并了几条
	FirstAt  *time.Time `json:"firstAt,omitempty"`  // anomaly：第一条
	LastAt   *time.Time `json:"lastAt,omitempty"`   // anomaly：最后一条
	Detail   string     `json:"detail,omitempty"`   // note：原文
	Reason   string     `json:"reason,omitempty"`   // recovery_started：subject_deleted = 对象已删除（不是风险回落）
	Actor    string     `json:"actor,omitempty"`    // claimed / handed_off / released：谁做的
	Target   string     `json:"target,omitempty"`   // handed_off：转给谁
	Note     string     `json:"note,omitempty"`     // handed_off：留言；plan_verified：核实的人写的那句话
	// Condition condition_matched：哪条告警条件命中、并进了这起事件（严重度在 Severity）
	Condition string `json:"condition,omitempty"`
	// ConditionHidden condition_matched：看的人没有通知设置的权限，条件名不给（Condition 为空串）
	ConditionHidden bool `json:"conditionHidden,omitempty"`
	// Detector condition_matched：自带检测并进来时是哪一项、哪个域名（用户条件为 nil）
	Detector *IncidentDetector `json:"detector,omitempty"`
	// Plan plan_*：哪个方案、改什么、改哪个对象、结果的说明代码（批准人在 Actor）
	Plan *IncidentTimelinePlan `json:"plan,omitempty"`
	// Expected expected_overdue：原来算哪一种计划内、为什么转成正常故障
	Expected *ExpectedOverdueDetail `json:"expected,omitempty"`
	// NewUsual new_usual / new_usual_undone：认下、撤回的是哪几项
	NewUsual []NewUsualItem `json:"newUsual,omitempty"`
	// Skip investigation_skipped：为什么没有重新自动调查、上次在几点
	Skip *InvestigationSkip `json:"skip,omitempty"`
	// FollowedBy followed_by：另开的后一起、恢复后稳定了多久、当时的门槛
	FollowedBy *FollowedByDetail `json:"followedBy,omitempty"`
	// Failure investigation_failed：哪一步、人点的还是自动、原因、开始时刻（谁点的与补充说明在 Actor / Note）
	Failure *InvestigationFailure `json:"failure,omitempty"`
	// Cap severity_capped：封在哪一档、风险本来该到哪一档、原因码与当时的副本数
	Cap *SeverityCap `json:"cap,omitempty"`
}

// IncidentTimelinePlan 方案那几条时间线展示记录的内容
type IncidentTimelinePlan struct {
	ID        string `json:"id"`
	Change    string `json:"change"`    // 改动类型
	Namespace string `json:"namespace"` // 改动的对象：命名空间与名字
	Name      string `json:"name"`
	Code      string `json:"code"` // 结果的说明代码；没有为空串
	// TakenOver plan_failed：对象被谁接管了、所以停下交给人；没有为 null
	TakenOver *PlanTakenOver `json:"takenOver"`
	// Execution 这一步说的那条指令执行没有、凭什么知道的（model.PlanExec*；plan_rolled_back、plan_rollback_failed 说的是改回去那条）；
	// 别的条目、抓剖析与改版前的为空串
	Execution string `json:"execution"`
	// Auto plan_approved：AtlHyper 按白名单自己执行的（不是人批准的）
	Auto bool `json:"auto"`
	// Gaps plan_approved：批准那一刻缺的几项（自动执行要的几项；人批准照常执行）；plan_auto_held：缺了哪几项所以没自动执行。
	// 别的条目与改版前批准的为空数组
	Gaps []PlanNeedGap `json:"gaps"`
}
