// 「有方案等你」怎么写：第一行说清是等批准还是要去别处改、要改什么、为了哪件事；下面是方案叫什么、改动写全、去哪改、多久作废与去方案的链接
package template

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
)

// planAnchor 事件详情页里方案那一栏的锚点（与前端 TodoCard 的 PLANS_ANCHOR 一致）
const planAnchor = "#incident-plans"

// plansWaitingSentence 「有一个方案等你批准：把 … 回到上一次的镜像（原因：容器反复被终止）」；几份的写第一份与另有几份
func plansWaitingSentence(c *wording.Copy, n *alert.Notice) string {
	if len(n.Waiting) == 0 {
		return NoticeKindText(c, n.Kind)
	}
	first, todo := planBecause(c, n, &n.Waiting[0]), n.Waiting[0].ManualEdit
	if len(n.Waiting) == 1 {
		return wording.Fill(c.Notice.Waiting.One[todo], "change", first)
	}
	if slices.ContainsFunc(n.Waiting, func(w aiops.WaitingPlan) bool { return w.ManualEdit != todo }) {
		todo = wording.PlanWaitingMixed
	}
	return wording.Fill(c.Notice.Waiting.Many[todo], "n", len(n.Waiting), "change", first, "more", len(n.Waiting)-1)
}

// planWhere 批准了也不会执行的方案要去哪里改、改哪几处；等批准的为空串
func planWhere(c *wording.Copy, w *aiops.WaitingPlan) string {
	t := &c.Notice.Waiting
	switch {
	case w.HPA != nil:
		return wording.Fill(t.WhereHPA, "name", w.HPA.Name, "min", w.HPA.Min, "max", w.HPA.Max, "current", w.HPA.Current)
	case w.Git != nil:
		edits := make([]string, len(w.Git.Edits))
		for i, e := range w.Git.Edits {
			edits[i] = wording.Fill(t.WhereEdit, "field", e.Field, "value", e.Value)
		}
		where := t.Where
		if w.Git.Repo != "" && w.Git.Path != "" {
			where = t.WhereRepo
		}
		return wording.Fill(where, "repo", w.Git.Repo, "path", w.Git.Path, "edits", strings.Join(edits, c.Words.ListSeparator))
	}
	return ""
}

// planBecause 要改什么（短的），因为哪件事；那起事件的告警读不到时只写要改什么
func planBecause(c *wording.Copy, n *alert.Notice, w *aiops.WaitingPlan) string {
	change := planChangeText(c, w, true)
	incident := n.About[w.ForIncident]
	if incident == nil {
		return change
	}
	return wording.Fill(c.Notice.Waiting.Because, "change", change, "why", incident.WhyText(c, w.Target))
}

// planChangeText 要改什么。short：第一行用的，不带容器与镜像
func planChangeText(c *wording.Copy, w *aiops.WaitingPlan, short bool) string {
	t := &c.Notice.Waiting
	var change model.PlanChange
	sentence, known := t.Change[w.Kind]
	if s, ok := t.ChangeShort[w.Kind]; ok && short {
		sentence = s
	}
	if err := json.Unmarshal([]byte(w.Change), &change); err != nil || !known {
		return model.PlanChangeLabelIn(c, w.Kind) + " " + aiops.DescribeEntityIn(c, w.Target)
	}
	replicas := int32(0)
	if change.Replicas != nil {
		replicas = *change.Replicas
	}
	text := wording.Fill(sentence, "object", aiops.DescribeEntityIn(c, w.Target), "container", change.Container, "n", replicas,
		"image", change.Image, "items", resourceItems(c, &change), "service", change.Service)
	if r := w.Repository; r != nil && !short {
		text += wording.Fill(c.Notice.RepositoryChanged, "from", r.From, "to", r.To)
	}
	return text
}

// resourceItems 「请求 CPU 改成 200m、上限内存改成 1Gi」
func resourceItems(c *wording.Copy, change *model.PlanChange) string {
	t := &c.Notice.Waiting
	var items []string
	for _, part := range []struct {
		name   string
		values map[string]string
	}{{"requests", change.Requests}, {"limits", change.Limits}} {
		keys := make([]string, 0, len(part.values))
		for key := range part.values {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			items = append(items, wording.Fill(t.Resource, "part", t.ResourceParts[part.name], "key", t.ResourceKeys[key], "value", part.values[key]))
		}
	}
	return strings.Join(items, c.Words.ListSeparator)
}

// planWaitingItems 逐份一项：一份时逐行写，几份时每份压成一行
func (r *AlertRenderer) planWaitingItems(c *wording.Copy, n *alert.Notice, now time.Time, escape func(string) string) []itemView {
	label := &c.Message.Labels
	items := make([]itemView, len(n.Waiting))
	for i := range n.Waiting {
		w := &n.Waiting[i]
		until := c.Notice.Waiting.Until
		switch {
		case w.ManualEdit != "":
			until = c.Notice.Waiting.UntilManual
		case w.Superseded:
			until = c.Notice.Waiting.UntilNew
		}
		item := itemView{Head: escape(planBecause(c, n, w)), Link: r.planLink(w.IncidentID)}
		add := func(label, value string) {
			if value != "" {
				item.Fields = append(item.Fields, fieldView{label, escape(value)})
			}
		}
		add(label.Kind, c.Notice.Waiting.Kind[w.ManualEdit])
		add(label.Plan, w.Title)
		add(label.PlanDoes, planChangeText(c, w, false))
		add(label.PlanWhere, planWhere(c, w))
		if incident := n.About[w.ForIncident]; incident != nil {
			said := incident.AsOf(now.In(r.location)) // 「已经多久」按发的这一刻写
			add(label.PlanFor, aiops.DescribeEntityIn(c, incident.Label(alert.LabelSubject))+" · "+said.SummaryText(c))
		}
		add(label.PlanUntil, until)
		brief := make([]string, 0, len(item.Fields))
		for _, f := range item.Fields {
			if f.Label == label.Plan || f.Label == label.PlanDoes || f.Label == label.PlanWhere || f.Label == label.PlanUntil {
				brief = append(brief, f.Label+": "+f.Value)
			}
		}
		item.Brief = strings.Join(brief, " · ")
		items[i] = item
	}
	return items
}

// planLink 事件详情页里方案那一栏；没配对外地址时为空
func (r *AlertRenderer) planLink(incidentID string) string {
	if link := r.incidentLinkByID(incidentID); link != "" {
		return link + planAnchor
	}
	return ""
}
