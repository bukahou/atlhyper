// atlhyper_master_v2/notifier/template/notice_renderer.go
// 说明类消息的渲染：复用单条告警的模板（标题 + 逐行字段 + 事件链接）
package template

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/notifier/channel"
)

// RenderNotice 把一条说明渲染成发给某类接收人的一条消息：[集群] 主体 · 一句话，下面是逐行的字段与事件链接
func (r *AlertRenderer) RenderNotice(receiverType string, n *alert.Notice, now time.Time) (*channel.Message, error) {
	tmpl, ok := r.templates["single_"+receiverType]
	if !ok {
		return nil, fmt.Errorf("没有适用于接收人类型 %q 的模板", receiverType)
	}
	// 人名、留言、方案标题来自用户输入与模型，不可信：发往 Slack 的每一段动态文字都先转义
	escape := func(text string) string { return text }
	format := "text"
	if receiverType == database.NotifyReceiverSlack {
		escape, format = escapeSlack, "markdown"
	}

	subject := n.Subject
	if subject == "" {
		subject = n.Title
	}
	// 主体与方案改的对象写成与告警同一种说法（类型 命名空间/名字）
	head := aiops.DescribeEntity(subject)
	fields := []fieldView{{"变化", NoticeKindText(n.Kind)}}
	add := func(label, value string) {
		if value != "" {
			fields = append(fields, fieldView{label, escape(value)})
		}
	}
	add("主体", head)
	add("留言", n.Detail(alert.NoticeDetailNote))
	add("方案", n.Detail(alert.NoticeDetailPlanTitle))
	add("对象", aiops.DescribeEntity(n.Detail(alert.NoticeDetailPlanTarget)))
	add("时间", r.formatTime(n.CreatedAt))

	view := messageView{
		Title: escape(fmt.Sprintf("[%s] %s · %s", n.ClusterID, head, NoticeSentence(n))),
		Items: []itemView{{Fields: fields, Link: r.incidentLinkByID(n.IncidentID)}},
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, view); err != nil {
		return nil, fmt.Errorf("渲染模板失败: %w", err)
	}
	body := strings.TrimSpace(buf.String())
	if receiverType == database.NotifyReceiverSlack {
		body = truncateRunes(body, slackBodyLimit)
	}
	return &channel.Message{Subject: view.Title, Body: body, Format: format}, nil
}

// NoticeSentence 一条说明的一句话（由结构化字段写成，⛔ 不从别的文字里取）
func NoticeSentence(n *alert.Notice) string {
	actor, plan := n.Detail(alert.NoticeDetailActor), planRef(n)
	takenOver := n.Detail(alert.NoticeDetailPlanTakenOver)
	if takenOver != "" {
		takenOver = "（" + takenOver + "）"
	}
	execution := model.PlanExecText(n.Detail(alert.NoticeDetailPlanExecution))
	if execution != "" {
		which := "；指令："
		if n.Kind == aiops.ActivityPlanRolledBack {
			which = "；改回去的指令："
		}
		execution = which + execution
	}
	switch n.Kind {
	case aiops.ActivityClaimed:
		return actor + " 认领了这起事件"
	case aiops.ActivityHandedOff:
		return fmt.Sprintf("%s 把这起事件转交给 %s", actor, n.Detail(alert.NoticeDetailTo))
	case aiops.ActivityReleased:
		return actor + " 放手了，这起事件现在没人处理"
	case aiops.ActivityPlanAuto:
		if n.Detail(alert.NoticeDetailPlanChange) == model.ChangeCaptureProfile {
			return fmt.Sprintf("AtlHyper 按白名单自己执行了方案%s（只读，不改任何东西）", plan)
		}
		return fmt.Sprintf("AtlHyper 按白名单自己执行了方案%s，观察期满后判断是否达标", plan)
	case aiops.ActivityPlanSucceeded:
		if n.Detail(alert.NoticeDetailPlanCode) == model.PlanCodeProfileCaptured {
			return fmt.Sprintf("方案%s抓到了剖析，结果挂在事件里", plan)
		}
		return fmt.Sprintf("方案%s观察期满，指标达标%s", plan, execution)
	case aiops.ActivityPlanFailed:
		switch n.Detail(alert.NoticeDetailPlanCode) {
		case model.PlanCodeProfileUnreached:
			return fmt.Sprintf("方案%s没抓到剖析：连不上剖析端口或超时", plan)
		case model.PlanCodeNoProfileTarget:
			return fmt.Sprintf("方案%s没抓到剖析：这个服务已经没有能抓的 Pod", plan)
		case model.PlanCodeCommandFailed:
			return fmt.Sprintf("方案%s下发失败", plan)
		case model.PlanCodeNotDelivered:
			return fmt.Sprintf("方案%s的指令没被 Agent 及时取走，已撤回，集群没有改动", plan)
		case model.PlanCodeNotIssued:
			return fmt.Sprintf("方案%s的指令没能下发，集群没有改动", plan)
		case model.PlanCodeChangedElsewhere:
			return fmt.Sprintf("方案%s的对象被别处改过%s，为了不覆盖别人的改动，没有自动改回或重发，需要人看", plan, takenOver)
		case model.PlanCodeNoData:
			return fmt.Sprintf("方案%s观察期满后一直没拿到能拿来判断的新数据，没法判断，没有改回，需要人看", plan)
		case model.PlanCodeTargetMissing:
			return fmt.Sprintf("方案%s要改的对象已经不在了", plan)
		case model.PlanCodeContainerGone:
			return fmt.Sprintf("方案%s要改的容器已不在（改名或删掉了），对象变了，没法判断有没有效；没有改回，需要人看", plan)
		case model.PlanCodeTargetReplaced:
			return fmt.Sprintf("方案%s要改的对象已被删掉、又建了同名的，现在的不是方案改的那一个，没有下发、没有改回，需要人看", plan)
		case model.PlanCodeTargetChanged:
			return fmt.Sprintf("方案%s要改的对象的设定在下发之后被改过，Agent 没有执行、没有改回，需要人看", plan)
		case model.PlanCodeResultUnverified:
			return fmt.Sprintf("方案%s没达标，而改动的执行结果没传回来（或两份回执相反），不知道改成没有：没有自动改回，待核实——请到集群里看一眼，在方案上点「我核实过了」", plan)
		case model.PlanCodeTooFewRequests:
			return fmt.Sprintf("方案%s观察期满，判定窗口里请求太少，没法判延迟 / 错误率；没有改回，需要人看", plan)
		case model.PlanCodeResumeUnverified:
			return fmt.Sprintf("方案%s在 Master 重启后接手时，查不清上一条下发的指令（执行或改回去）有没有执行，对象也还不是那条指令要设的值，没有重发，需要人看", plan)
		case model.PlanCodeLeftTooLong:
			return fmt.Sprintf("方案%s很久没有人看着（主控停了很久才起来，或还原了那时候的备份），这段时间发生过什么不知道：没有自动改回，也没有重新下发，需要人看", plan)
		case model.PlanCodeResumeManaged:
			return fmt.Sprintf("方案%s在 Master 重启后接手时，对象已归 HPA 或自动同步 / 自动纠偏的 Argo CD 管，重发会被改回，没有重发，需要人看", plan)
		case model.PlanCodeRollbackManaged:
			return fmt.Sprintf("方案%s观察期满没达标，但对象已归别处管%s，改回去会被改走，没有改回，需要人看", plan, takenOver)
		case model.PlanCodeRestartUnconfirmed:
			return fmt.Sprintf("方案%s观察期满，服务指标达标，但重启有没有执行没法确认（没有执行回执，也没看到下发之后新起的 Pod），达标不记在这次重启上，需要人看", plan)
		case model.PlanCodeIncidentReopened:
			return fmt.Sprintf("方案%s没达标，但这起事件已结束、同一个对象又另开了一起，改回会动到新事件正在看的对象，没有自动改回，需要人看", plan)
		case model.PlanCodeControllerBehind:
			return fmt.Sprintf("方案%s观察期满，K8s 仍没处理到这次改动（副本数还是改动之前的），说不上有没有效；没有改回，需要人看", plan)
		case model.PlanCodePodsRebuilt:
			return fmt.Sprintf("方案%s观察期满，滚动完成之后 Pod 又被删掉重建过，重启 / 内存超限看不全，没法判断；没有改回，需要人看", plan)
		}
		return fmt.Sprintf("方案%s观察期满没达标，这次改动改不回去，需要人看", plan)
	case aiops.ActivityPlanRolledBack:
		return fmt.Sprintf("方案%s观察期满没达标，已改回原值%s", plan, execution)
	case aiops.ActivityPlanRollbackFailed:
		return fmt.Sprintf("方案%s没达标，改回去也失败了，需要人处理", plan)
	case aiops.ActivityPlanRollbackNotRecovered, aiops.ActivityPlanRollbackUnjudged:
		return fmt.Sprintf("方案%s%s，需要人看", plan, model.PlanAfterRollbackText(n.Detail(alert.NoticeDetailPlanCode)))
	default:
		return string(n.Kind)
	}
}

// planRef 说明里提到方案的写法：「标题」，知道改动类型时再带上（同一起事件几份方案的结果才分得开）
func planRef(n *alert.Notice) string {
	ref := "「" + n.Detail(alert.NoticeDetailPlanTitle) + "」"
	if change := n.Detail(alert.NoticeDetailPlanChange); change != "" {
		ref += "（" + model.PlanChangeLabel(change) + "）"
	}
	return ref
}

// NoticeKindText 说明种类的中文说法
func NoticeKindText(kind aiops.ActivityKind) string {
	switch kind {
	case aiops.ActivityClaimed:
		return "认领"
	case aiops.ActivityHandedOff:
		return "转交"
	case aiops.ActivityReleased:
		return "放手"
	case aiops.ActivityPlanAuto:
		return "自己执行方案"
	case aiops.ActivityPlanSucceeded:
		return "方案达标"
	case aiops.ActivityPlanFailed:
		return "方案失败"
	case aiops.ActivityPlanRolledBack:
		return "方案已改回"
	case aiops.ActivityPlanRollbackFailed:
		return "方案改回失败"
	case aiops.ActivityPlanRollbackNotRecovered:
		return "改回后还没恢复"
	case aiops.ActivityPlanRollbackUnjudged:
		return "改回后没法判断恢复没有"
	default:
		return string(kind)
	}
}
