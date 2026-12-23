package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// 待核实与核实：方案结束了、却不知道那条指令到底执行没执行时标待核实（ActionPlan.NeedsVerification）。
// 有人去集群里看过、写下实际生效了没有之后才放开：在那之前同一个对象不再自动动手（人批准不拦，批准前看得到）

// 待核实的原因（ActionPlan.NeedsVerification）
const (
	PlanVerifyContradicted = "receipt_contradicts"  // 后来到的回执与结论相反
	PlanVerifyConflicting  = "conflicting_receipts" // 同一条指令回报了两个相反的结果
	// PlanVerifyResultUnknown 改动的那条指令没有执行回执（结果没传回来、Agent 没法确认写没写上、主控重启后查不清），方案又没算达标（没达标，或没法判：被别处接管、请求太少、一直没有数据）
	PlanVerifyResultUnknown = "result_unknown"
	// PlanVerifyRollbackUnknown 改回去的那条指令没有执行回执，对象现在也不是原值
	PlanVerifyRollbackUnknown = "rollback_unknown"
	// PlanVerifyLeftTooLong 改动执行过，但观察期没人看着、过了很久才接上：这段时间发生过什么不知道
	PlanVerifyLeftTooLong = "left_too_long"
)

// PlanVerifyReasons 全部原因（规格的枚举与它一致）
var PlanVerifyReasons = []string{PlanVerifyContradicted, PlanVerifyConflicting, PlanVerifyResultUnknown, PlanVerifyRollbackUnknown, PlanVerifyLeftTooLong}

// 核实的结论（PlanVerifyRequest.Outcome）
const (
	PlanVerifiedEffective = "effective"     // 实际生效了
	PlanVerifiedNoEffect  = "not_effective" // 实际没生效
)

// 核实的那一步的说明代码：状态不变，只补一步
const (
	PlanCodeVerifiedEffective = "verified_effective"
	PlanCodeVerifiedNoEffect  = "verified_not_effective"
)

// 要核实的是哪一条指令（ActionPlan.VerifyAbout）
const (
	PlanVerifyAboutChange   = "change"   // 改动
	PlanVerifyAboutRollback = "rollback" // 改回去
)

// PlanVerifyNoteMax 核实时写的那句话最多几个字
const PlanVerifyNoteMax = 200

var (
	// ErrPlanVerifyInvalid 核实的内容不合格（没选生效没有、没写那句话或太长）
	ErrPlanVerifyInvalid = errors.New("核实的内容不合格")
	// ErrPlanNotToVerify 方案现在不用核实（没有待核实、还没结束，或刚被别人核实过）
	ErrPlanNotToVerify = errors.New("这份方案现在不用核实：没有待核实的结果，或刚有人核实过")
)

// PlanVerifyRequest POST /api/v2/plans/{id}/verify 的请求体
type PlanVerifyRequest struct {
	Outcome string `json:"outcome"` // PlanVerified*
	Note    string `json:"note"`    // 看到了什么，必填，最多 PlanVerifyNoteMax 个字
}

// StepCode 校验并给出这一步的说明代码与去掉首尾空白的那句话
func (r PlanVerifyRequest) StepCode() (code, note string, err error) {
	note = strings.TrimSpace(r.Note)
	switch {
	case note == "":
		return "", "", fmt.Errorf("%w：要写一句看到了什么", ErrPlanVerifyInvalid)
	case utf8.RuneCountInString(note) > PlanVerifyNoteMax:
		return "", "", fmt.Errorf("%w：那句话最多 %d 个字", ErrPlanVerifyInvalid, PlanVerifyNoteMax)
	}
	switch r.Outcome {
	case PlanVerifiedEffective:
		return PlanCodeVerifiedEffective, note, nil
	case PlanVerifiedNoEffect:
		return PlanCodeVerifiedNoEffect, note, nil
	}
	return "", "", fmt.Errorf("%w：要选实际生效了还是没生效", ErrPlanVerifyInvalid)
}

// PlanVerificationStep 这一步是不是人核实写下的
func PlanVerificationStep(code string) bool {
	return code == PlanCodeVerifiedEffective || code == PlanCodeVerifiedNoEffect
}

// PlanUnverified 同一对象上一次还没核实的方案（待批准的方案上带着，批准前给人看）
type PlanUnverified struct {
	PlanID     string `json:"planId"`
	IncidentID string `json:"incidentId"` // 不挂在事件上为空串
	Source     string `json:"source"`
	EndedAt    string `json:"endedAt"`
	Reason     string `json:"reason"` // PlanVerify*
}

// verifyAbout 待核实说的是改动还是改回去的那条指令：按原因，回执相反的看最后一份补记的回执属于哪一条
func (p *ActionPlan) verifyAbout() string {
	switch p.NeedsVerification {
	case "":
		return ""
	case PlanVerifyResultUnknown, PlanVerifyLeftTooLong:
		return PlanVerifyAboutChange
	case PlanVerifyRollbackUnknown:
		return PlanVerifyAboutRollback
	}
	cmdID := ""
	for i := len(p.Steps) - 1; i >= 0 && cmdID == ""; i-- {
		if PlanReceiptStep(p.Steps[i].Code) {
			cmdID = p.Steps[i].CommandID
		}
	}
	for _, st := range p.Steps {
		if cmdID != "" && st.Status == PlanRollingBack && st.CommandID == cmdID {
			return PlanVerifyAboutRollback
		}
	}
	return PlanVerifyAboutChange
}

// FillVerification 待核实的方案补上页面要的几项：要核实的是哪一条、现在能不能核实（结束了才能）、那句话最多几个字
func (p *ActionPlan) FillVerification() {
	p.VerifyAbout, p.Verifiable, p.VerifyNoteMax = p.verifyAbout(), false, 0
	if p.NeedsVerification != "" && !PlanIsOpen(p.Status) {
		p.Verifiable, p.VerifyNoteMax = true, PlanVerifyNoteMax
	}
}

// PlanStepExtra 方案一步的附带内容（存成 JSON）
type PlanStepExtra struct {
	// Note 核实的人写的那句话
	Note string `json:"note,omitempty"`
	// TakenOver 对象被谁接管了、所以停下
	TakenOver *PlanTakenOver `json:"takenOver,omitempty"`
}

// JSON 存进库的写法；什么都没有为空串
func (e PlanStepExtra) JSON() string {
	if e == (PlanStepExtra{}) {
		return ""
	}
	b, err := json.Marshal(e)
	if err != nil {
		return "" // 都是字符串，编码不会出错
	}
	return string(b)
}

// ParsePlanStepExtra 读回库里存的；空串（没有）为零值
func ParsePlanStepExtra(s string) (PlanStepExtra, error) {
	var e PlanStepExtra
	if s == "" {
		return e, nil
	}
	err := json.Unmarshal([]byte(s), &e)
	return e, err
}
