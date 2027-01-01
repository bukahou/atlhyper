// atlhyper_master_v2/notifier/template/notice_renderer.go
// 说明类消息的渲染：复用单条告警的模板（标题 + 逐行字段 + 事件链接）
package template

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// RenderNotice 把一条说明渲染成发给某类接收人的一条消息：[集群] 主体 · 一句话，下面是逐行的字段与事件链接
func (r *AlertRenderer) RenderNotice(receiverType string, n *alert.Notice, now time.Time) (*channel.Message, error) {
	layout := "single"
	if len(n.Waiting) > 1 {
		layout = "group" // 几份方案在等批准：逐份列出
	}
	tmpl, ok := r.templates[layout+"_"+receiverType]
	if !ok {
		return nil, fmt.Errorf("没有适用于接收人类型 %q 的模板", receiverType)
	}
	// 人名、留言、方案标题来自用户输入与模型，不可信：每一段动态文字都先处理
	escape, format := outgoingText(receiverType)

	c := wording.Of(r.language())
	label := &c.Message.Labels
	subject := n.Subject
	if subject == "" {
		subject = n.Title
	}
	// 主体与方案改的对象写成与告警同一种说法（类型 命名空间/名字）
	head := aiops.DescribeEntityIn(c, subject)
	fields := []fieldView{{label.Kind, NoticeKindText(c, n.Kind)}}
	add := func(label, value string) {
		if value != "" {
			fields = append(fields, fieldView{label, escape(value)})
		}
	}
	add(label.Subject, head)
	if note := noteLines(n.Detail(alert.NoticeDetailNote), escape); note != "" {
		fields = append(fields, fieldView{label.Note, note})
	}
	add(label.Plan, planTitle(c, n))
	add(label.PlanTarget, aiops.DescribeEntityIn(c, n.Detail(alert.NoticeDetailPlanTarget)))
	add(label.At, r.formatTime(n.CreatedAt))

	view := messageView{
		Title:     escape(fmt.Sprintf("[%s] %s · %s", n.ClusterID, head, NoticeSentence(c, n))),
		Items:     []itemView{{Fields: fields, Link: r.incidentLinkByID(n.IncidentID)}},
		LinkLabel: c.Message.LinkLabel, LinkText: c.Message.LinkText,
	}
	if len(n.Waiting) > 0 { // 第一行就说有方案在等批准，要改哪个对象在那句话里
		view.Title, view.Items = escape(fmt.Sprintf("[%s] %s", n.ClusterID, NoticeSentence(c, n))), r.planWaitingItems(c, n, now, escape)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, view); err != nil {
		return nil, fmt.Errorf("渲染模板失败: %w", err)
	}
	body := strings.TrimSpace(buf.String())
	if receiverType == database.NotifyReceiverSlack {
		body = truncateRunes(body, slackBodyLimit)
	}
	return &channel.Message{Subject: view.Title, Body: body, Format: format, Language: string(c.Language)}, nil
}

// noteLines 留言是处理人写的，照他分的行显示，每行各自处理
func noteLines(note string, escape func(string) string) string {
	lines := strings.Split(strings.TrimSpace(note), "\n")
	for i, line := range lines {
		lines[i] = escape(line)
	}
	return strings.Join(lines, "\n")
}

// NoticeSentence 一条说明的一句话（由结构化字段写成，⛔ 不从别的文字里取）；换镜像时镜像仓库也变了的，后面写明
func NoticeSentence(c *wording.Copy, n *alert.Notice) string {
	sentence := noticeSentence(c, n)
	if to := n.Detail(alert.NoticeDetailRepositoryTo); to != "" {
		sentence += wording.Fill(c.Notice.RepositoryChanged, "from", n.Detail(alert.NoticeDetailRepositoryFrom), "to", to)
	}
	return sentence
}

func noticeSentence(c *wording.Copy, n *alert.Notice) string {
	t := &c.Notice
	actor, plan := n.Detail(alert.NoticeDetailActor), planRef(c, n)
	execution := model.PlanExecTextIn(c, n.Detail(alert.NoticeDetailPlanExecution))
	if execution != "" {
		which := t.Execution
		if n.Kind == aiops.ActivityPlanRolledBack {
			which = t.Rollback
		}
		execution = wording.Fill(which, "text", execution)
	}
	code := n.Detail(alert.NoticeDetailPlanCode)
	switch n.Kind {
	case aiops.ActivityClaimed:
		return wording.Fill(t.Claimed, "actor", actor)
	case aiops.ActivityHandedOff:
		return wording.Fill(t.HandedOff, "actor", actor, "to", n.Detail(alert.NoticeDetailTo))
	case aiops.ActivityReleased:
		return wording.Fill(t.Released, "actor", actor)
	case aiops.ActivityPlanWaiting:
		return plansWaitingSentence(c, n)
	case aiops.ActivityPlanAuto:
		if n.Detail(alert.NoticeDetailPlanChange) == model.ChangeCaptureProfile {
			return wording.Fill(t.PlanAutoCapture, "plan", plan)
		}
		return wording.Fill(t.PlanAuto, "plan", plan)
	case aiops.ActivityPlanSucceeded:
		if code == model.PlanCodeProfileCaptured {
			return wording.Fill(t.PlanCaptured, "plan", plan)
		}
		return wording.Fill(t.PlanSucceeded, "plan", plan, "execution", execution)
	case aiops.ActivityPlanFailed:
		sentence, ok := t.PlanFailed[code]
		if !ok {
			sentence = t.PlanFailedElse
		}
		return wording.Fill(sentence, "plan", plan, "takenOver", takenOverText(c, n))
	case aiops.ActivityPlanRolledBack:
		return wording.Fill(t.PlanRolledBack, "plan", plan, "execution", execution)
	case aiops.ActivityPlanRollbackFailed:
		return wording.Fill(t.PlanRollbackFailed, "plan", plan)
	case aiops.ActivityPlanRollbackNotRecovered, aiops.ActivityPlanRollbackUnjudged:
		return wording.Fill(t.PlanRollbackOutcome, "plan", plan, "after", model.PlanAfterRollbackTextIn(c, code))
	default:
		return string(n.Kind)
	}
}

// takenOverText 对象被谁接管了，写在括号里；没有为空串。以前的说明里已经写成一句的照原文
func takenOverText(c *wording.Copy, n *alert.Notice) string {
	text := n.Detail(alert.NoticeDetailPlanTakenOver)
	if kind := n.Detail(alert.NoticeDetailTakenOverKind); kind != "" {
		text = model.PlanTakenOverTextIn(c, &model.PlanTakenOver{Kind: kind, By: n.Detail(alert.NoticeDetailTakenOverBy)}, "")
	}
	if text == "" {
		return ""
	}
	return wording.Fill(c.Notice.TakenOver, "text", text)
}

// planRef 说明里提到方案的写法：「标题」，知道改动类型时再带上（同一起事件几份方案的结果才分得开）
func planRef(c *wording.Copy, n *alert.Notice) string {
	title, change := planTitle(c, n), n.Detail(alert.NoticeDetailPlanChange)
	if change == "" {
		return wording.Fill(c.Notice.PlanRef, "title", title)
	}
	return wording.Fill(c.Notice.PlanRefChange, "title", title, "change", model.PlanChangeLabelIn(c, change))
}

// planTitle 方案叫什么：有标题用标题，规则建的（没有标题）写改动的叫法；不是方案的说明为空串
func planTitle(c *wording.Copy, n *alert.Notice) string {
	if title := n.Detail(alert.NoticeDetailPlanTitle); title != "" {
		return title
	}
	if change := n.Detail(alert.NoticeDetailPlanChange); change != "" {
		return model.PlanChangeLabelIn(c, change)
	}
	return ""
}

// NoticeKindText 说明种类的说法；没登记的照原码
func NoticeKindText(c *wording.Copy, kind aiops.ActivityKind) string {
	if text, ok := c.Notice.Kinds[string(kind)]; ok {
		return text
	}
	return string(kind)
}
