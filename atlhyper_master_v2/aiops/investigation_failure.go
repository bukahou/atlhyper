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

// InvestigationFailure 没查完的那一次：哪一步、怎么发起的、原因（ai 的错误分类）、什么时候开始的、交的报告被退回的情况
type InvestigationFailure struct {
	Role    string `json:"role"`    // InvestigationRole*
	Trigger string `json:"trigger"` // manual / auto_escalation / incident_created / state_escalated
	// Auto 自动发起的（不是人点的）；写入时按 trigger 定，读的一方不再推
	Auto      bool      `json:"auto"`
	ErrorCode string    `json:"errorCode"`
	StartedAt time.Time `json:"startedAt"`
	// ReportRejections 交的报告被退回了几次（errorCode = ai_report_rejected 时大于 0）；RejectedParts 最后一次不合格的栏
	ReportRejections int      `json:"reportRejections"`
	RejectedParts    []string `json:"rejectedParts"`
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
	return d, nil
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
