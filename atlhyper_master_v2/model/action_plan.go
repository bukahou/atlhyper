// atlhyper_master_v2/model/action_plan.go
// 方案（A1）：一个具体改动 → 批准 → 执行 → 观察 → 达标或改回去
package model

import "time"

// 方案的状态
const (
	PlanProposed       = "proposed"
	PlanExecuting      = "executing"
	PlanWatching       = "watching"
	PlanSucceeded      = "succeeded"
	PlanFailed         = "failed"
	PlanRollingBack    = "rolling_back"
	PlanRolledBack     = "rolled_back"
	PlanRollbackFailed = "rollback_failed"
	PlanKept           = "kept"
	PlanExpired        = "expired"
	// PlanWithdrawn 批准之后、指令被 Agent 取走之前撤掉的：集群没有改动。结束状态，要再执行得另建方案
	PlanWithdrawn = "withdrawn"
)

// PlanWatchMarker 观察里的标记步：状态不变，只记下从哪一刻起盯、在等什么、或执行时事件已经恢复，不是一次新的执行
func PlanWatchMarker(code string) bool {
	switch code {
	case PlanCodeRolloutDone, PlanCodeAwaitingController, PlanCodeControllerCaughtUp, PlanCodeRecoveredAfterTaken, PlanCodeConflictingReceipts:
		return true
	}
	return false
}

// PlanActorSystem AtlHyper 自己做的那几步（下发、观察、改回去，以及 3 档按白名单自己执行的批准）在步骤里记的操作人
const PlanActorSystem = "atlhyper"

// PlanActor 批准方案的人：UserID 记进指令历史（0 = atlhyper 自己），Name 记进方案的步骤
type PlanActor struct {
	UserID int64
	Name   string
}

// 方案的来源
const (
	PlanSourceInvestigation = "investigation" // 调查报告里的建议（标题与理由是 AI 写的）
	PlanSourceCapacity      = "capacity"      // 容量页「生成方案」（标题与理由由规则生成）
	PlanSourceManual        = "manual"        // 手动建（POST /plans）
	// PlanSourceProfileSuggestion 服务慢而 CPU 不高时 AtlHyper 建议抓一次协程剖析（规则建，理由在 reason）
	PlanSourceProfileSuggestion = "profile_suggestion"
)

// PlanCreateRequest POST /api/v2/plans 的请求体
type PlanCreateRequest struct {
	ClusterID string     `json:"clusterId"`
	Change    PlanChange `json:"change"`
}

// PlanInFlight 处在「批准之后、结束之前」的状态：同一个对象同时只能有一个
var PlanInFlight = []string{PlanExecuting, PlanWatching, PlanRollingBack}

// PlanOpenStatuses 还没结束的状态：待批准，或已批准还在执行、观察、改回去
var PlanOpenStatuses = append([]string{PlanProposed}, PlanInFlight...)

// PlanIsOpen 这个状态是不是还没结束
func PlanIsOpen(status string) bool {
	for _, s := range PlanOpenStatuses {
		if s == status {
			return true
		}
	}
	return false
}

// PlanStep 方案的一步（状态变化）
type PlanStep struct {
	At        string `json:"at"`
	Status    string `json:"status"`
	Actor     string `json:"actor"` // 用户名 / atlhyper
	CommandID string `json:"commandId"`
	// Code 这一步的说明代码（如 criteria_met / criteria_not_met / command_failed），没有为空串
	Code string `json:"code"`
	// Unmet 下结论的那一步：哪几条成功条件没达标或没法判、当时读到多少（几个服务各判各的，按它写清是哪个）；其余的步与改版前的为空数组
	Unmet []PlanCriterionResult `json:"unmet"`
	// Note 人写的一句话（核实时看到了什么）；其余的步为空串
	Note string `json:"note"`
	// TakenOver 对象被别处接管、因此停下的那一步：是谁、什么时候；其余的步为 null
	TakenOver *PlanTakenOver `json:"takenOver"`
}

// NotIssued 方案的最后一步是「指令没能下发」（失败、代码 PlanCodeNotIssued）：集群没有改动，指令历史里也没有这条指令
func (p *ActionPlan) NotIssued() bool {
	if p == nil || len(p.Steps) == 0 {
		return false
	}
	last := p.Steps[len(p.Steps)-1]
	return last.Status == PlanFailed && last.Code == PlanCodeNotIssued
}

// ActionPlan 一个方案
type ActionPlan struct {
	ID         string     `json:"id"`
	ClusterID  string     `json:"clusterId"`
	IncidentID string     `json:"incidentId"`
	Source     string     `json:"source"` // investigation / manual
	ReportID   int64      `json:"reportId"`
	Title      string     `json:"title"`
	Rationale  string     `json:"rationale"`
	Change     PlanChange `json:"change"`
	// Before 批准时记下的原值（同一形状的改动，用来改回去）；还没批准或不能改回去时为 null
	Before *PlanChange `json:"before"`
	// Impact 批准前看「会发生什么」；只给待批准的方案，对象不在快照里时也为 null
	Impact *PlanImpact `json:"impact"`
	// Argo 对象归 Argo CD 管时：按同步策略是拦下、照常执行并提示会被改回，还是读不到策略；不归 Argo 管或不是待批准时为 null
	Argo *PlanArgo `json:"argo"`
	// HPA 调副本数而对象归 HPA 管时（调的数会被改回：方案不执行，3 档也不自动执行）；不是调副本数、不归 HPA 管或不是待批准时为 null
	HPA *PlanHPA `json:"hpa"`
	// ManualEdit 待批准、但批准了也不会执行的方案要人去哪里改（PlanEdit*）；批准了就会执行、不是待批准时为空串
	ManualEdit string `json:"manualEdit"`
	// RepositoryChange 待批准的换镜像方案：镜像仓库和现在的不同（只提醒，不拦）；同一个仓库、别的改动与不是待批准时为 null
	RepositoryChange *PlanRepositoryChange `json:"repositoryChange"`
	Criteria         []PlanCriterion       `json:"criteria"`
	WatchSeconds     int                   `json:"watchSeconds"`
	// WatchFrom 观察从什么时候起算（WatchFrom*，由条件推出）
	WatchFrom string `json:"watchFrom"`
	// CriteriaNote 条件的说明（CriteriaNote*）：为什么这次没有服务指标条件；没有说明为空串
	CriteriaNote string `json:"criteriaNote"`
	Reversible   bool   `json:"reversible"`
	// IrreversibleReason 待批准的方案为什么改不回去（PlanIrreversible*）；能改回去或不是待批准时为空串
	IrreversibleReason string `json:"irreversibleReason"`
	Status             string `json:"status"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
	ApprovedBy         string `json:"approvedBy"`
	ApprovedAt         string `json:"approvedAt"`
	// ExpiresAt 待批准、不挂在事件上的方案在这个时刻之前没人批准就作废（挂在事件上的随事件关闭作废）；其余为空串
	ExpiresAt string     `json:"expiresAt"`
	Steps     []PlanStep `json:"steps"`
	// ReasonHidden 看的人没有查看 AI 分析的权限：AI 写的标题与理由已清空
	ReasonHidden bool `json:"reasonHidden"`
	// Reason 规则建的方案为什么建（说法代码 + 参数，页面写成话）；其余为 null
	Reason *Phrase `json:"reason"`
	// Result 抓剖析的方案抓到了什么；其余（与还没抓到的）为 null
	Result *PlanProfileResult `json:"result"`
	// ChangeGone 达标、改动保留（或没达标、因为同一对象另开了一起事件而没有改回）之后，对象现在的值已经不是方案改成的了（常见是被同步回 git 里的值）；快照里看不到对象时为 false
	ChangeGone bool `json:"changeGone"`
	// Gaps 待批准的方案按现在的数据缺哪几项（自动执行要都齐；人批准照常放行）；不是待批准时为空数组
	Gaps []PlanNeedGap `json:"gaps"`
	// ApprovalGaps 批准那一刻缺的几项（空数组 = 都齐）；还没批准、或批准时还没记这一项（改版前）为 null
	ApprovalGaps []PlanNeedGap `json:"approvalGaps"`
	// ConfirmedBy 非重启的改动下结论（达标、没达标要改回）时，改动生效是靠什么确认的：PlanConfirmedBy*；
	// 还没下结论、重启与抓剖析、别处改过、改版前下的结论为空串
	ConfirmedBy string `json:"confirmedBy"`
	// Facts 三件事分开说：指令执行没有、指标达标没有、事件的恢复能不能算它的作用
	Facts PlanFacts `json:"facts"`
	// NeedsVerification 待核实：不知道那条指令到底执行没执行（没有执行回执、回执与结论相反、两份回执相反，PlanVerify*）。
	// 不改原结论、不重新执行，有人核实之前同一个对象不再自动动手；没有为空串，核实过后清空
	NeedsVerification string `json:"needsVerification"`
	// VerifyAbout 待核实的是哪一条指令（PlanVerifyAbout*）；没有待核实为空串
	VerifyAbout string `json:"verifyAbout"`
	// Verifiable 现在能不能点「我核实过了」（待核实、方案已结束）；VerifyNoteMax 那句话最多几个字，不能核实时为 0
	Verifiable    bool `json:"verifiable"`
	VerifyNoteMax int  `json:"verifyNoteMax"`
	// PreviousUnverified 待批准的方案：同一对象上一次（几次）执行结果还没核实的；没有与其余状态为空数组
	PreviousUnverified []PlanUnverified `json:"previousUnverified"`
	// Evidence 调查给的方案：那份报告证实了的判断里，说的就是这条改动的对象的那几条（建方案时对好的；空数组 = 一条都没有，不自动执行）。
	// 不是调查给的、改版前建的、没读到报告、看的人没有查看 AI 分析的权限时为 null
	Evidence []PlanEvidence `json:"evidence"`
	// Withdrawable 现在能不能撤回：执行中、指令还没被 Agent 取走（取走之后撤不掉）
	Withdrawable bool `json:"withdrawable"`
	// AfterRollback 改回去之后再盯一段的结果（PlanAfterRollback*）；没改回过、升级前就已改回的为空串
	AfterRollback string `json:"afterRollback"`
	// TargetUID / TargetCreatedAt 改的是哪一个对象（建方案时按快照记、批准时重记；不对外）：UID 旧版 Agent 不带时为空串，
	// 创建时间读不到为零；改版前的方案都没记
	TargetUID       string    `json:"-"`
	TargetCreatedAt time.Time `json:"-"`
}

// 改动生效靠什么确认的（判断都先比对象现值是不是方案设的值；这里只记有没有执行回执）
const (
	// PlanConfirmedByReceipt Agent 回报执行成功（当场，或之后写进指令历史）
	PlanConfirmedByReceipt = "receipt"
	// PlanConfirmedByCurrentValue 没有执行回执（结果没回来、重启后接手时查不清），只凭对象现值是方案设的值：可能是别处改成了同样的值
	PlanConfirmedByCurrentValue = "current_value"
)

// PlanProfileResult 抓剖析的方案的结果（按剖析的 requested_by = plan:<方案编号> 现查）
type PlanProfileResult struct {
	ProfileID  string `json:"profileId"`
	CapturedAt string `json:"capturedAt"`
	Kind       string `json:"kind"`
	Pod        string `json:"pod"`
	// Namespace / Service / Environment 抓的是哪个服务（剖析记下的服务身份；页面「看剖析」按它去服务详情）；过期时为空，
	// 环境不知道（加环境之前抓的）时不给
	Namespace   string  `json:"namespace"`
	Service     string  `json:"service"`
	Environment *string `json:"environment,omitempty"`
	// Note 那一句结论（含函数名，属内容级）：看的人没有 profiles.read 时为 null 且 Locked
	Note   *ProfileNote `json:"note"`
	Locked bool         `json:"locked"`
	// Expired 剖析过了保留期已删（ProfileID 照留，别的为空）
	Expired bool `json:"expired"`
}

// Redacted 按看的人能看什么裁剪出的副本（不改原对象）。
// operators=false：去掉批准人与每一步的操作人；reasoning=false：调查给出的方案清空 AI 写的标题与理由并标 ReasonHidden
// （容量页、规则建的方案，标题与理由由规则生成，不裁）；profiles=false：抓剖析的结论（含函数名）去掉并标 Locked
func (p *ActionPlan) Redacted(operators, reasoning, profiles bool) *ActionPlan {
	cp := *p
	if !profiles && p.Result != nil {
		r := *p.Result
		r.Note, r.Locked = nil, true
		cp.Result = &r
	}
	if !operators {
		cp.ApprovedBy = ""
		cp.Steps = make([]PlanStep, len(p.Steps))
		for i, st := range p.Steps {
			st.Actor, st.Note = "", "" // 核实时写的那句话与谁写的同一档
			cp.Steps[i] = st
		}
	}
	if !reasoning && p.Source == PlanSourceInvestigation {
		cp.Title, cp.Rationale, cp.Evidence, cp.ReasonHidden = "", "", nil, true
	}
	return &cp
}
