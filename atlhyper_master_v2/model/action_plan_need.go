// atlhyper_master_v2/model/action_plan_need.go
// 方案执行前要齐的几项：自动执行（3 档）缺一项就不执行、方案留在待批准；人批准照常放行，页面标出缺的、批准时记下
package model

import (
	"errors"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 要齐的几项（PlanNeedGap.Need）。哪几项对哪种方案适用、怎么核对只在 actions 里定一处
const (
	// PlanNeedFreshData 目标数据是新的：快照读得到、不太旧、对象那一类这一轮真采到了；调副本还要 HPA 一类这一轮采到了
	PlanNeedFreshData = "fresh_data"
	// PlanNeedIncidentOpen 事件仍需处理：方案挂的事件没关、没进恢复观察（风险没回落）
	PlanNeedIncidentOpen = "incident_open"
	// PlanNeedEvidence 动作有依据：给出建议的调查报告是结构化的、有证实了的判断、对根因的把握不低于 PlanAutoMinConfidence
	PlanNeedEvidence = "evidence"
	// PlanNeedChangeEvidence 这条改动指得到依据：来源报告里有一条证实了的判断说的就是它改的对象（按实体键对，见 actions/change_evidence.go）
	PlanNeedChangeEvidence = "change_evidence"
	// PlanNeedLatestReport 给出建议的调查报告仍是那起事件最新的深度分析（没被更新的调查取代）
	PlanNeedLatestReport = "latest_report"
	// PlanNeedAuthorized 执行那一刻档位仍是「自己动手」、白名单仍含这一类（只对自动执行核对）
	PlanNeedAuthorized = "authorized"
	// PlanNeedSequencedAgent 集群的快照带序号（Agent 是能排出先后的版本）：不带序号的旧版 Agent 晚到的旧快照会盖掉新的，
	// 判断据以下结论的数据可能是旧的
	PlanNeedSequencedAgent = "sequenced_agent"
	// PlanNeedTargetUID 改的对象带 UID（Agent 不是旧版本）：旧版 Agent 不带 UID，是不是同一个对象只能按创建时间核对（弱核对：
	// 同一秒删掉重建的认不出）
	PlanNeedTargetUID = "target_uid"
	// PlanNeedOwnerKnown 认得准对象归不归 Argo CD 管、它会不会把改动改回：读不到应用、读到的不是最新的、几个应用同名分不清时缺
	// （认不准按归它管，不自动动手；人批准照常放行）
	PlanNeedOwnerKnown = "owner_known"
	// PlanNeedPreviousVerified 同一对象上一次的执行结果已核实（没有待核实的方案）：没弄清上一次改没改成之前不再自动动手
	PlanNeedPreviousVerified = "previous_verified"
)

// PlanNeeds 全部几项（规格的枚举与页面的说法按它）
var PlanNeeds = []string{PlanNeedFreshData, PlanNeedSequencedAgent, PlanNeedTargetUID, PlanNeedOwnerKnown, PlanNeedPreviousVerified, PlanNeedIncidentOpen, PlanNeedEvidence, PlanNeedChangeEvidence, PlanNeedLatestReport, PlanNeedAuthorized}

// planNeedLabels 几项的叫法（给模型的时间线文字用；页面按码取中日文）
var planNeedLabels = map[string]string{
	PlanNeedFreshData:        "目标数据是新的",
	PlanNeedIncidentOpen:     "事件仍需处理",
	PlanNeedEvidence:         "调查有依据",
	PlanNeedChangeEvidence:   "这条改动指得到依据（调查证实了的判断里有一条说的就是它改的对象）",
	PlanNeedLatestReport:     "调查是最新的",
	PlanNeedAuthorized:       "仍在自己动手档与白名单里",
	PlanNeedSequencedAgent:   "集群的快照带序号（版本较旧的 Station 或 v3 的 Agent 不带）",
	PlanNeedTargetUID:        "改的对象带 UID（版本较旧的 Station 或 v3 的 Agent 不带；没有时只能按创建时间核对是不是同一个对象）",
	PlanNeedOwnerKnown:       "认得准对象归不归 Argo CD 管",
	PlanNeedPreviousVerified: "同一对象上一次的执行结果已核实",
}

// PlanNeedGapsText 缺的几项写成一句（给模型看）：「目标数据是新的、调查有依据（核对不了）」
func PlanNeedGapsText(gaps []PlanNeedGap) string {
	out := ""
	for i, g := range gaps {
		if i > 0 {
			out += "、"
		}
		label, ok := planNeedLabels[g.Need]
		if !ok {
			label = g.Need
		}
		out += label
		if g.Unverified {
			out += "（核对不了）"
		}
	}
	return out
}

// PlanAutoMinConfidence 自动执行要求调查报告对根因的把握至少多少（0–1）
const PlanAutoMinConfidence = 0.8

// PlanNeedGap 缺的一项（定义在 aiops：事件时间线里方案那几条也带它）
type PlanNeedGap = aiops.PlanNeedGap

var (
	// ErrPlanSuperseded 批准时方案来源的调查报告已被更新的调查取代：方案作废（superseded），没有执行
	ErrPlanSuperseded = errors.New("方案来自的调查已被更新的调查取代，方案已作废，没有执行")
	// ErrPlanAutoHeld 自动执行要的几项没齐：没有自动执行，方案留在待批准（只记进审计，不对外返回）
	ErrPlanAutoHeld = errors.New("自动执行要的几项没齐，没有自动执行，方案留在待批准")
	// 只拦自动执行的三道（人批准不经过）：方案留在待批准
	ErrPlanSystemNamespace = errors.New("对象在系统命名空间或 AtlHyper 自己的命名空间里，不自动执行")
	ErrPlanScaleToZero     = errors.New("要把副本调到 0，不自动执行")
	ErrPlanUnrelated       = errors.New("对象与调查的事件没有记录上的关系，不自动执行")
)
