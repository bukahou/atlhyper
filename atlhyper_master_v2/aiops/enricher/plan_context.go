// atlhyper_master_v2/aiops/enricher/plan_context.go
// 事件里的方案写进调查与复盘起草的上下文：谁批准的、改了什么、经过与结果（模型据此写「怎么恢复的」）
package enricher

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

const planActorSystem = model.PlanActorSystem

// planCodeTexts 方案步骤说明代码的意思
var planCodeTexts = map[string]string{
	model.PlanCodeCriteriaMet:       "达标",
	model.PlanCodeCriteriaNotMet:    "没达标",
	model.PlanCodeCommandFailed:     "指令执行失败",
	model.PlanCodeNotDelivered:      "指令没被 Agent 取走，什么都没改",
	model.PlanCodeWithdrawn:         "有人撤回，指令还没被 Agent 取走，什么都没改",
	model.PlanCodeIncidentRecovered: "批准后事件已恢复或关闭，指令还没被 Agent 取走，撤掉了，什么都没改",
	model.PlanCodeAutoDisabled:      "自动执行已关掉或不再允许这种改动，指令还没被 Agent 取走，撤掉了，什么都没改",

	model.PlanCodeLateSuccess:         "下结论之后才收到执行回执：Agent 回报执行成功（结论不变）",
	model.PlanCodeLateFailure:         "下结论之后才收到执行回执：Agent 回报执行失败，这次改动没有执行（结论不变）",
	model.PlanCodeLateRollbackSuccess: "下结论之后才收到改回去的执行回执：Agent 回报执行成功（结论不变）",
	model.PlanCodeLateRollbackFailure: "下结论之后才收到改回去的执行回执：Agent 回报执行失败，没有改回去（结论不变）",
	model.PlanCodeConflictingReceipts: "同一条指令先后回报了相反的结果，两条都留着，以先收到的为准",
	model.PlanCodeRecoveredAfterTaken: "批准后事件已恢复，指令当时已经被 Agent 取走，照常执行；事件恢复不一定是这次改动的作用",

	model.PlanCodeNotIssued:          "指令没能下发，什么都没改",
	model.PlanCodeResultUnknown:      "指令的结果没回来，照常观察",
	model.PlanCodeResumed:            "Master 重启后接着观察",
	model.PlanCodeChangedElsewhere:   "对象被别处改过，没有自动改回或重发",
	model.PlanCodeResumeUnverified:   "Master 重启后接手时查不清上一条下发的指令（执行或改回去）有没有执行，对象还不是那条指令要设的值，没有重发",
	model.PlanCodeResumeManaged:      "Master 重启后接手时对象已归 HPA 或自动纠偏的 Argo CD 管，没有重发",
	model.PlanCodeRollbackManaged:    "没达标，但要改回去时对象已归 HPA 或自动同步 / 自动纠偏的 Argo CD 管，改回去会被改走，没有改回",
	model.PlanCodeIncidentReopened:   "没达标，但原来的事件已结束、同一个对象又另开了一起，改回会动到新事件正在看的对象，没有自动改回",
	model.PlanCodeNoData:             "观察期满后读不到数据，没法判断",
	model.PlanCodeTargetMissing:      "对象不在了",
	model.PlanCodeContainerGone:      "要改的容器已不在（改名或删掉了），对象变了，没法判断这次改动有没有效，没有改回",
	model.PlanCodeTargetReplaced:     "对象已被删掉、又建了同名的，现在的不是方案改的那一个，没有下发或改回",
	model.PlanCodeTargetChanged:      "Agent 写之前核对出对象的设定在下发之后被改过，没有执行或改回",
	model.PlanCodeIncidentClosed:     "事件已关闭，没批准的方案作废",
	model.PlanCodeNotApprovedInTime:  "到期没人批准，作废",
	model.PlanCodeSuperseded:         "有了新的调查结论，这份作废",
	model.PlanCodeRolloutDone:        "滚动完成（从滚动完成起盯的从这时起算）",
	model.PlanCodeAwaitingController: "K8s 还没处理到这次改动，副本数还是改动之前的，先等",
	model.PlanCodeControllerCaughtUp: "K8s 处理到了这次改动，从这时起重新盯",
	model.PlanCodeControllerBehind:   "到观察期结束 K8s 仍没处理到这次改动，说不上有没有效，没有改回",
	model.PlanCodeResultUnverified:   "没达标，但改动的指令没有执行回执（或两份回执相反），不知道是没执行还是执行了没用，没有自动改回，等人核实",
	model.PlanCodePreviousUnverified: "同一对象上一次的执行结果变成了待核实，指令还没被取走，AtlHyper 自己撤回了，什么都没改",
	model.PlanCodeVerifiedEffective:  "有人去集群里核实过：实际生效了",
	model.PlanCodeVerifiedNoEffect:   "有人去集群里核实过：实际没生效",
	model.PlanCodeTooFewRequests:     "判定窗口里请求太少，没法判断，没有改回",
	model.PlanCodeRestartUnconfirmed: "服务指标达标，但重启有没有执行没法确认（没有执行回执，也没看到下发之后新起的 Pod），达标不算这次重启的效果",
	model.PlanCodePodsRebuilt:        "滚动完成之后 Pod 又被删掉重建过，重启 / 内存超限看不全，没法判断，没有改回",
	model.PlanCodeProfileCaptured:    "抓到了剖析",
	model.PlanCodeProfileUnreached:   "连不上剖析端口或超时",
	model.PlanCodeNoProfileTarget:    "这个服务已经没有能抓的 Pod",
}

// planConfirmedTexts 非重启的改动下结论时，改动生效靠什么确认的（没记的不写）
var planConfirmedTexts = map[string]string{
	model.PlanConfirmedByReceipt:      "Agent 回报执行成功",
	model.PlanConfirmedByCurrentValue: "没有执行回执，只凭对象现值是方案设的值（也可能是别处改成了同样的值）",
}

// planVerifyTexts 待核实的原因
var planVerifyTexts = map[string]string{
	model.PlanVerifyContradicted:    "后来到的执行回执与结论相反",
	model.PlanVerifyConflicting:     "同一条指令先后回报了相反的结果",
	model.PlanVerifyResultUnknown:   "改动的指令没有执行回执，不知道执行没执行",
	model.PlanVerifyRollbackUnknown: "改回去的指令没有执行回执，不知道改回没改回",
}

func planCodeText(code string) string {
	if t, ok := planCodeTexts[code]; ok {
		return t
	}
	return "原因未登记"
}

// planStatusLabels 改过对象的方案现在的状态（只读的见 readOnlyStatusLabels；取用经 planStatusText）
var planStatusLabels = map[string]string{
	model.PlanProposed:       "待批准（还没人批准）",
	model.PlanExecuting:      "执行中",
	model.PlanWatching:       "观察中",
	model.PlanSucceeded:      "达标，改动保留",
	model.PlanFailed:         "失败",
	model.PlanRollingBack:    "没达标，正在改回",
	model.PlanRolledBack:     "没达标，已改回原值", // 改回之后恢复没有见 afterRollbackNow
	model.PlanRollbackFailed: "没达标，改回原值也失败了",
	model.PlanKept:           "只要方案，没有执行",
	model.PlanExpired:        "已作废",
	model.PlanWithdrawn:      "批准后撤回了，没有执行",
}

// readOnlyStatusLabels 只读的方案（抓剖析）现在的状态：没有观察、没有达标与改回；没列的照 planStatusLabels
var readOnlyStatusLabels = map[string]string{
	model.PlanExecuting: "正在抓剖析",
	model.PlanSucceeded: "抓到了剖析",
	model.PlanFailed:    "没抓到剖析",
}

// planStatusText 方案的状态写成短句。「达标、改动保留」只说动过对象的方案，与事件「按方案恢复」同一个判断（PlanChange.ChangesTarget）
func planStatusText(c model.PlanChange, status string) string {
	switch {
	case c.IsReadOnly():
		if t, ok := readOnlyStatusLabels[status]; ok {
			return t
		}
	case !c.ChangesTarget() && status == model.PlanSucceeded:
		return "执行完成（认不出改的是什么，不能当成改过对象）"
	}
	return planStatusLabels[status]
}

// planStatusNote 「现在」那一行另要说明的：只读的方案做成没做成都没有改任何东西
func planStatusNote(c model.PlanChange, status string) string {
	if !c.IsReadOnly() {
		return ""
	}
	switch status {
	case model.PlanSucceeded:
		return "（只读，没有改任何东西，事件恢复不恢复都不是它的作用）"
	case model.PlanFailed:
		return "（只读，没有改任何东西）"
	}
	return ""
}

// afterRollbackNow 「现在」那一行：改回去之后服务恢复没有（没盯过的不写）
var afterRollbackNow = map[string]string{
	model.PlanAfterRollbackWatching:     "，改回后还在盯恢复没有",
	model.PlanAfterRollbackRecovered:    "，改回后恢复了",
	model.PlanAfterRollbackNotRecovered: "，改回后还没恢复",
	model.PlanAfterRollbackUnjudged:     "，改回后没法判断恢复没有",
}

// resourceNames requests / limits 的键
var resourceNames = map[string]string{"cpu": "CPU", "memory": "内存"}

// describePlanChange 改动写成一句话：对象、容器、改成什么
func describePlanChange(c model.PlanChange) string {
	target := c.Target.Kind + " " + c.Target.Namespace + "/" + c.Target.Name
	switch c.Kind {
	case model.ChangeScale:
		if c.Replicas != nil {
			return fmt.Sprintf("%s 的副本数改成 %d", target, *c.Replicas)
		}
	case model.ChangeUpdateImage:
		return fmt.Sprintf("%s 的容器 %s 换成镜像 %s", target, c.Container, c.Image)
	case model.ChangeRollbackImage:
		return fmt.Sprintf("%s 的容器 %s 回到上一次的镜像 %s", target, c.Container, c.Image)
	case model.ChangeRestart:
		return target + " 滚动重启"
	case model.ChangeSetResources:
		var parts []string
		for _, side := range []struct {
			label string
			items map[string]string
		}{{"请求", c.Requests}, {"上限", c.Limits}} {
			keys := make([]string, 0, len(side.items))
			for k := range side.items {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				name, ok := resourceNames[k]
				if !ok {
					name = k
				}
				parts = append(parts, fmt.Sprintf("%s%s改成 %s", side.label, name, side.items[k]))
			}
		}
		return fmt.Sprintf("%s 的容器 %s：%s", target, c.Container, strings.Join(parts, "、"))
	}
	return target + " " + model.PlanChangeLabel(c.Kind)
}

// planStepText 方案的一步写成短句；不值得写的一步（如滚动完成）返回空串
func planStepText(c model.PlanChange, st model.PlanStep) string {
	if model.PlanReceiptStep(st.Code) {
		return planCodeText(st.Code)
	}
	if model.PlanVerificationStep(st.Code) {
		return verifiedText(st.Actor, st.Code, st.Note)
	}
	switch st.Status {
	case model.PlanProposed:
		if st.Actor == planActorSystem || st.Actor == "" {
			return "AtlHyper 给出方案"
		}
		return st.Actor + " 建了方案"
	case model.PlanExecuting:
		if st.Actor == planActorSystem {
			return "AtlHyper 按白名单自己执行"
		}
		return who(st.Actor) + " 批准"
	case model.PlanWatching:
		switch st.Code {
		case "":
			return "执行完成，开始观察"
		case model.PlanCodeRolloutDone:
			return ""
		case model.PlanCodeAwaitingController, model.PlanCodeControllerCaughtUp, model.PlanCodeRecoveredAfterTaken:
			return planCodeText(st.Code)
		}
		return "执行完成，开始观察（" + planCodeText(st.Code) + "）"
	case model.PlanRollingBack:
		return "没达标，开始改回" + planUnmetNote(st)
	case model.PlanRolledBack:
		switch {
		case st.Code == model.PlanCodeRolloutDone:
			return ""
		case model.PlanWatchMarker(st.Code):
			return planCodeText(st.Code)
		case st.Code != "":
			return model.PlanAfterRollbackText(st.Code) + planUnmetNote(st)
		}
	}
	text := planStatusText(c, st.Status)
	if st.Code != "" && st.Status != model.PlanSucceeded {
		text += "（" + planCodeText(st.Code) + "）"
	}
	return text + planUnmetNote(st)
}

// verifiedText 有人核实那一步：谁、生效了没有、看到了什么
func verifiedText(actor, code, note string) string {
	text := who(actor) + " 核实：" + planCodeText(code)
	if note != "" {
		text += "（" + note + "）"
	}
	return text
}

// planUnmetNote 这一步记下的、没达标或没法判的是哪几条（几个服务时写清是哪个）；没记为空串
func planUnmetNote(st model.PlanStep) string {
	if text := model.PlanUnmetText(st.Unmet); text != "" {
		return "（没算达标的：" + text + "）"
	}
	return ""
}

// planEvidence 这起事件的方案读到什么：listing 读到的；failed 没读到（读库失败）。两样都是零值 = 没接上方案
type planEvidence struct {
	listing *model.PlanListing
	failed  bool
}

// maxFinishedPlans 给模型的已结束方案最多几份（没结束的不限；更早结束的几份写明没列）
const maxFinishedPlans = 10

// plansUnreadNote 方案没读到时给模型的说明（与「没有方案」分开）
const plansUnreadNote = "没读到（读库失败）：不能据此说这起事件没有方案，也不能说没有人批准过改动。"

// readPlans 这起事件的方案，连同同一对象上一起事件留下、没有改回的
func (e *Enricher) readPlans(ctx context.Context, incident *database.AIOpsIncident) planEvidence {
	if e.planSource == nil {
		return planEvidence{}
	}
	listing, err := e.planSource.ListPlans(ctx, incident.ClusterID, incident.ID, maxFinishedPlans)
	if err != nil {
		log.Warn("读事件的方案失败，上下文写明没读到", "incident", incident.ID, "err", err)
		return planEvidence{failed: true}
	}
	return planEvidence{listing: listing}
}

// render 「这起事件里的方案」一节：没读到、没有、只列了一部分各写各的；没接上方案为空串
func (p planEvidence) render(loc *time.Location) string {
	switch {
	case p.failed:
		return plansUnreadNote
	case p.listing == nil:
		return ""
	}
	var b strings.Builder
	if len(p.listing.Plans) == 0 && p.listing.FinishedOmitted == 0 {
		b.WriteString("没有：这起事件还没有给出过方案。\n")
	}
	b.WriteString(buildPlans(p.listing.Plans, loc))
	if n := p.listing.FinishedOmitted; n > 0 {
		fmt.Fprintf(&b, "- 另有 %d 份更早结束的方案没列出来（没结束的都在上面）。\n", n)
	}
	for _, left := range p.listing.Leftover {
		still := "改动还留在对象上"
		if left.ChangeGone {
			still = "对象之后又被改过，现在已不是它设的值"
		}
		fmt.Fprintf(&b, "上一起事件（%s）留下的，不是这起事件的方案；没有自动改回，%s：\n%s", left.IncidentID, still, buildPlans([]*model.ActionPlan{left}, loc))
	}
	return b.String()
}

// buildPlans 各份方案逐条写；没有方案为空串
func buildPlans(plans []*model.ActionPlan, loc *time.Location) string {
	if len(plans) == 0 {
		return ""
	}
	if loc == nil {
		loc = time.UTC
	}
	var b strings.Builder
	for _, p := range plans {
		fmt.Fprintf(&b, "- 「%s」：%s\n  现在：%s\n", p.Title, describePlanChange(p.Change), planStatusText(p.Change, p.Status)+afterRollbackNow[p.AfterRollback]+planStatusNote(p.Change, p.Status))
		if p.NeedsVerification != "" {
			fmt.Fprintf(&b, "  待核实：%s。改动到底有没有生效要有人去集群里看过才算数，不能当成已经确认；核实之前 AtlHyper 不会自动动这个对象\n", planVerifyTexts[p.NeedsVerification])
		}
		var steps []string
		for _, st := range p.Steps {
			text := planStepText(p.Change, st)
			if text == "" {
				continue
			}
			if by := st.TakenOver; by != nil {
				when := ""
				if at, err := time.Parse(time.RFC3339, by.At); err == nil {
					when = modeltime.Stamp(at, loc)
				}
				text += "（" + model.PlanTakenOverText(by, when) + "）"
			}
			if at, err := time.Parse(time.RFC3339, st.At); err == nil {
				text = modeltime.Stamp(at, loc) + " " + text
			}
			steps = append(steps, text)
		}
		if len(steps) > 0 {
			fmt.Fprintf(&b, "  经过：%s\n", strings.Join(steps, " → "))
		}
		// 缺项：待批准的按现在的数据（自动执行缺任何一项就不执行），批准过的按批准那一刻记下的
		if p.Status == model.PlanProposed && len(p.Gaps) > 0 {
			fmt.Fprintf(&b, "  自动执行要的几项现在缺：%s（所以 AtlHyper 没有自己执行；人批准照常执行）\n", model.PlanNeedGapsText(p.Gaps))
		}
		if len(p.ApprovalGaps) > 0 {
			fmt.Fprintf(&b, "  批准时缺：%s（照常执行了）\n", model.PlanNeedGapsText(p.ApprovalGaps))
		}
		if text, ok := planConfirmedTexts[p.ConfirmedBy]; ok {
			fmt.Fprintf(&b, "  改动生效：%s\n", text)
		}
	}
	return b.String()
}
