// 「有方案等你处理」：跟着那起事件的告警路由，进自己的分组，等满分组等待、距上次说满分组间隔，同组的合成一条。
//
// 与告警分开算间隔：说它不推迟后面的告警，也不混在告警的那一条里（第一行就要说清要批准什么）。
// 被静默的先留着，静默结束还在等的再说。发之前按现在的样子重看：不在等批准了的、事件已经好了的去掉，不补说。
// 落库而没有送达记录的 = 还没说：主控重启后接着说，说过的不重复
package pipeline

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/routing"
	"AtlHyper/atlhyper_master/notify/notifier/silence"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// PlanReader 按编号读方案（只用它的当前状态）；没有为 nil, nil
type PlanReader interface {
	Get(ctx context.Context, id string) (*database.ActionPlan, error)
}

// plansWaiting 在等着说的几条
type plansWaiting struct {
	groups   map[groupKey]*planGroup
	unrouted []alert.Notice // 重启前还没来得及说的，读到配置后重新进分组
	enabled  func() bool    // 设置页的开关此刻开没开
}

func newPlansWaiting(enabled func() bool) plansWaiting {
	if enabled == nil {
		enabled = func() bool { return true }
	}
	return plansWaiting{groups: make(map[groupKey]*planGroup), enabled: enabled}
}

func (w *plansWaiting) none() bool { return len(w.groups) == 0 && len(w.unrouted) == 0 }

// planGroup 一个分组里在等着说的几条
type planGroup struct {
	notices     []alert.Notice
	firstAt     time.Time
	lastFlushAt time.Time
	timing      routing.Timing
}

func (g *planGroup) flushAt() time.Time {
	at := g.firstAt.Add(g.timing.GroupWait)
	if next := g.lastFlushAt.Add(g.timing.GroupInterval); !g.lastFlushAt.IsZero() && next.After(at) {
		return next
	}
	return at
}

// firingIncident 事件的告警正在持续时返回它；从来没有告警的（只到过警告、计划内的）、已经好了的为 nil
func (p *AlertPipeline) firingIncident(incidentID string) *alert.Alert {
	state := p.alerts[alert.IncidentFingerprint(incidentID)]
	if state == nil || state.alert.Status != alert.StatusFiring {
		return nil
	}
	a := state.alert
	return &a
}

// holdPlanWaiting 一次调查给的几份方案在等批准：落库、进分组。
// 不要求那起事件单独通知过人（归在源头或一组下面的不单独发）：这一条自己写清了要改什么、为了哪件事
func (p *AlertPipeline) holdPlanWaiting(n alert.Notice, current *settings, now time.Time) {
	key, timing, ok := p.routePlanWaiting(&n, current)
	if !ok {
		log.Info("有方案在等批准，按现在的设置不通知，或那起事件没有在持续的告警", "incident", n.IncidentID, "plans", len(n.Waiting))
		return
	}
	aboutIncident(&n, p.firingIncident(n.IncidentID), now)
	if p.storeNotice(&n) {
		p.queuePlanWaiting(n, key, timing, now)
	}
}

// routePlanWaiting 这一条进哪个分组；开关关着、事件的通知关着、不到门槛、事件没有在持续的告警时 ok 为假
func (p *AlertPipeline) routePlanWaiting(n *alert.Notice, current *settings) (key groupKey, timing routing.Timing, ok bool) {
	incident := p.firingIncident(n.IncidentID)
	if incident == nil || !p.plansWaiting.enabled() || !current.sourceEnabled(incident.Source) {
		return key, timing, false
	}
	decision := current.route(incident)
	return groupKey{ruleID: decision.RuleID(), clusterID: incident.ClusterID}, decision.Timing, !decision.BelowMinSeverity
}

func (p *AlertPipeline) queuePlanWaiting(n alert.Notice, key groupKey, timing routing.Timing, now time.Time) {
	group := p.plansWaiting.groups[key]
	if group == nil {
		group = &planGroup{}
		p.plansWaiting.groups[key] = group
	}
	if len(group.notices) == 0 {
		group.firstAt = now
	}
	group.notices, group.timing = append(group.notices, n), timing
}

// restorePlansWaiting 重启前还没来得及说的（在等分组、被静默着）；路由要读到配置之后才能做
func (p *AlertPipeline) restorePlansWaiting() {
	ctx, cancel := p.storeContext()
	defer cancel()
	rows, err := p.repos.Notices.ListUndelivered(ctx, string(aiops.ActivityPlanWaiting))
	if err != nil {
		log.Error("恢复还没说的「有方案等你处理」失败", "err", err)
		return
	}
	for _, row := range rows {
		p.plansWaiting.unrouted = append(p.plansWaiting.unrouted, *noticeFromRow(row))
	}
}

// flushPlansWaiting 到点的分组：还在等批准的合成一条发出，被静默的留着，其余的不说了
func (p *AlertPipeline) flushPlansWaiting(current *settings, now time.Time) {
	for _, n := range p.plansWaiting.unrouted {
		if key, timing, ok := p.routePlanWaiting(&n, current); ok {
			p.queuePlanWaiting(n, key, timing, now)
		} else {
			p.dropPlanWaiting(n)
		}
	}
	p.plansWaiting.unrouted = nil

	for _, key := range sortedGroups(p.plansWaiting.groups) {
		group := p.plansWaiting.groups[key]
		if len(group.notices) == 0 {
			if now.Sub(group.lastFlushAt) > group.timing.GroupInterval {
				delete(p.plansWaiting.groups, key)
			}
			continue
		}
		if now.Before(group.flushAt()) {
			continue
		}
		var said, silenced []alert.Notice
		for _, n := range group.notices {
			_, _, ok := p.routePlanWaiting(&n, current)
			switch {
			case !ok:
				p.dropPlanWaiting(n)
			case silence.Match(current.silences, p.firingIncident(n.IncidentID), now) != 0:
				silenced = append(silenced, n)
			case !p.refreshPlansWaiting(&n):
				p.dropPlanWaiting(n)
			default:
				said = append(said, n)
			}
		}
		group.notices = silenced
		if len(said) > 0 {
			group.lastFlushAt = now
			p.sayPlansWaiting(said, key.ruleID, current, now)
		}
	}
}

// sayPlansWaiting 几次调查给的合成一条；路由与送达记录按最重的那一起
func (p *AlertPipeline) sayPlansWaiting(said []alert.Notice, ruleID int64, current *settings, now time.Time) {
	merged := slices.MaxFunc(said, func(a, b alert.Notice) int { return a.Severity.Rank() - b.Severity.Rank() })
	merged.Waiting = nil
	for _, n := range said {
		merged.Waiting = append(merged.Waiting, n.Waiting...)
	}
	merged.CreatedAt = now
	aboutIncident(&merged, p.firingIncident(merged.IncidentID), now)
	if !p.storeNotice(&merged) {
		return // 原来那几条还在库里、没有送达记录：重启后接着说
	}
	p.sendNotice(merged, ruleID, current, now)
	for _, n := range said {
		p.dropPlanWaiting(n)
	}
}

// dropPlanWaiting 不说了，或已经并进别的一条：库里的删掉，重启后不再当成还没说
func (p *AlertPipeline) dropPlanWaiting(n alert.Notice) {
	ctx, cancel := p.storeContext()
	defer cancel()
	if err := p.repos.Notices.Delete(ctx, n.ID); err != nil {
		log.Error("删「有方案等你处理」的说明失败，主控重启后可能再说一次", "notice", n.ID, "err", err)
	}
}

// refreshPlansWaiting 只留现在还在等批准的几份，取上各自为了哪起事件；一份都不剩时为假
func (p *AlertPipeline) refreshPlansWaiting(n *alert.Notice) bool {
	about := map[string]*alert.Alert{}
	n.Waiting = slices.DeleteFunc(slices.Clone(n.Waiting), func(w aiops.WaitingPlan) bool {
		incident := p.firingIncident(w.ForIncident)
		about[w.ForIncident] = incident
		return incident == nil || !p.planProposed(w.ID)
	})
	n.About = about
	return len(n.Waiting) > 0
}

// plansStillWaiting 库里这一条说的方案还有没有在等批准的；读不到这一条时不下结论（真）
func (p *AlertPipeline) plansStillWaiting(noticeID string) bool {
	ctx, cancel := p.storeContext()
	row, err := p.repos.Notices.Get(ctx, noticeID)
	cancel()
	return err != nil || row == nil || p.refreshPlansWaiting(noticeFromRow(row))
}

// planProposed 方案现在还在等批准；状态读不出来时照说
func (p *AlertPipeline) planProposed(id string) bool {
	if p.repos.Plans == nil {
		return true
	}
	ctx, cancel := p.storeContext()
	defer cancel()
	row, err := p.repos.Plans.Get(ctx, id)
	if err != nil {
		log.Warn("读方案的状态失败，当作还在等批准", "plan", id, "err", err)
		return true
	}
	return row != nil && row.Status == model.PlanProposed
}
