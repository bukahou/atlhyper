package aiops

import (
	"encoding/json"
	"time"
)

// TimelineInvestigationFailed 调查没产出结论就结束了（预算用完、模型出错、超时、报告都被退回等）：每次一条，不合并；
// Detail 为 InvestigationFailedDetail 的 JSON。展示条目的种类与它同名。没查完的那一次只记在这里（重启不丢），
// 调查结果里的 failed 与 lastFailure 都从它读
const TimelineInvestigationFailed = "investigation_failed"

// TimelineItemInvestigationFailed 调查没有完成（内容在 Failure，谁点的与补充说明在 Actor / Note）
const TimelineItemInvestigationFailed = TimelineInvestigationFailed

// 没查完的是哪一步（与分析报告的 role 同一套取值）
const (
	InvestigationRoleAnalysis   = "analysis"   // 深度分析：人点的调查、自动带出的深度分析（调查卡上的结论来自它）
	InvestigationRoleBackground = "background" // 后台分析：自动调查的第一步
)

// 分析的触发来源（写入报告的 trigger 字段，前端据此显示触发方式）
const (
	TriggerIncidentCreated = "incident_created" // 自动调查：建事件时（后台分析；后台分析没做成时直接做的深度分析也记这个）
	TriggerStateEscalated  = "state_escalated"  // 自动调查：事件升级时（同上）
	// TriggerSeverityRaised 自动调查：严重度升档后第一次够到深度分析的自动门槛（开立时没到），只做深度分析、不另做摘要
	TriggerSeverityRaised = "severity_raised"
	TriggerManual         = "manual"          // 深度分析：用户点「深入调查」
	TriggerAutoEscalation = "auto_escalation" // 深度分析：后台分析做完后按角色预算配置自动带出
	TriggerAutoRegroup    = "auto_regroup"    // 深度分析：一组的代表有结论之后又有组员加入，自动重查一次（每组最多一次）
)

// InvestigationFailure 没查完的那一次：哪一步、怎么发起的、原因（ai 的错误分类）、什么时候开始的、交的报告被退回的情况
type InvestigationFailure struct {
	Role    string `json:"role"`    // InvestigationRole*
	Trigger string `json:"trigger"` // manual / auto_escalation / auto_regroup / incident_created / state_escalated / severity_raised
	// Auto 自动发起的（不是人点的）；写入时按 trigger 定，读的一方不再推
	Auto      bool      `json:"auto"`
	ErrorCode string    `json:"errorCode"`
	StartedAt time.Time `json:"startedAt"`
	// ReportRejections 交的报告被退回了几次（errorCode = ai_report_rejected 时大于 0）；RejectedParts 最后一次不合格的栏
	ReportRejections int      `json:"reportRejections"`
	RejectedParts    []string `json:"rejectedParts"`
	// Rejections 报告被退回而没查完时，每一次交报告被退回的各处（按先后）；其余为空数组。工具返回的摘要不存
	Rejections []InvestigationRejectedPoint `json:"rejections"`
}

// InvestigationRejectedPoint 交的报告被退回的一处：第几轮交的、在参数里的位置、属于哪一栏、哪一类、为什么不行
type InvestigationRejectedPoint struct {
	Round    int    `json:"round"`
	Field    string `json:"field"`    // 如 proposals[0].change.image；schema 校验没过时为空串
	Section  string `json:"section"`  // 栏（与 rejectedParts 同一套；分不出为 structure）
	Category string `json:"category"` // schema / too_long / empty / too_many / out_of_range / invalid_value
	// Detail 为什么不行：程序写的话，但会带上模型交的值、集群里的对象名，按读调查结论的权限给（WithoutInvestigationText）
	Detail string `json:"detail"`
}

// InvestigationFailedDetail 库里那一条：InvestigationFailure + 谁点的、那一次的补充说明（自动的为空）
type InvestigationFailedDetail struct {
	InvestigationFailure
	RequestedBy string `json:"requestedBy,omitempty"`
	Note        string `json:"note,omitempty"`
}

// ParseInvestigationFailed 读回库里那一条（展示、调查结果、重启后接着定都经这里）
func ParseInvestigationFailed(detail string) (InvestigationFailedDetail, error) {
	var d InvestigationFailedDetail
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		return d, err
	}
	if d.RejectedParts == nil {
		d.RejectedParts = []string{}
	}
	if d.Rejections == nil {
		d.Rejections = []InvestigationRejectedPoint{}
	}
	return d, nil
}

// WithoutRejectionText 被退回各处去掉原因的副本（位置、栏、类别照留）
func WithoutRejectionText(points []InvestigationRejectedPoint) []InvestigationRejectedPoint {
	out := make([]InvestigationRejectedPoint, len(points))
	for i, p := range points {
		p.Detail = ""
		out[i] = p
	}
	return out
}

// investigationFailedWithoutText 原文去掉被退回各处的原因（别的照留）；读不出来的整条清空
func investigationFailedWithoutText(raw string) string {
	d, err := ParseInvestigationFailed(raw)
	if err != nil {
		return ""
	}
	d.Rejections = WithoutRejectionText(d.Rejections)
	out, err := json.Marshal(d)
	if err != nil {
		return ""
	}
	return string(out)
}

// investigationFailedWithoutOperators 原文去掉谁点的与补充说明（原因、人点的还是自动照留）；读不出来的整条清空
func investigationFailedWithoutOperators(raw string) string {
	d, err := ParseInvestigationFailed(raw)
	if err != nil {
		return ""
	}
	out, err := json.Marshal(d.InvestigationFailure)
	if err != nil {
		return ""
	}
	return string(out)
}
