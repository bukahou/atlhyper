package atlhyper_master_v2

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 人的动作：把服务缩到 0 再开回来、退回上一版、认作新的平时之后又变

const (
	calmZero      = "缩到 0 再开回来"
	calmRollback  = "发布后退回上一版"
	faultRollback = "新版本起不来，退回上一版"
	faultAccepted = "变差之后认作新的平时"
)

const (
	thenStays  = "停在那里"
	thenWorse  = "又差了一截"
	thenBetter = "自己好了，几小时后又变差"
	// acceptedRest 认下之后过这么久才有变化；betterFor 好了多久又变差
	acceptedRest = 4 * time.Hour
	betterFor    = 5 * time.Hour
)

func (plan *randomPlan) drawPeople(d draw) {
	a := plan.uncalled(d)
	if d.chance(0.4) && a != nil {
		if plan.load(a.name) < 0.5 {
			a.direct = d.spread(0.5, 30)
		}
		a.batch, a.office = nil, false   // 一天里有几小时没人用、有批处理的，另算
		a.medianMs = max(a.medianMs, 40) // 几毫秒的服务慢几倍，平台本来就不报
		e := randomEvent{kind: faultAccepted, target: a.name, at: time.Duration(d.between(float64(10*time.Minute), float64(90*time.Minute))).Truncate(10 * time.Second), reason: pick(d, []string{"变慢", "失败"})}
		e.then, e.turns = pick(d, []string{thenStays, thenWorse, thenWorse, thenBetter}), e.at+25*time.Hour+acceptedRest
		if e.amount = d.between(2, 4); e.reason == "失败" {
			e.amount = d.between(0.05, 0.15)
		}
		plan.lasts = e.turns + 9*time.Hour
		plan.events = append(plan.events, e)
		plan.some(d, 1+d.IntN(2), []weighted{{calmRelease, 2}, {calmScale, 1}}, func(o randomEvent) bool { return o.target != e.target })
		return
	}
	for tries, want := 0, 2+d.IntN(3); want > 0 && tries < 40; tries++ {
		b := pick(d, plan.apps)
		e := randomEvent{kind: drawKind(d, []weighted{{calmZero, 5}, {calmRollback, 3}, {faultRollback, 3}, {calmLimit, 1}, {faultCrash, 1}}), target: b.name}
		switch e.kind {
		case calmZero:
			if len(plan.callers(b.name)) > 0 {
				continue
			}
			e.at, e.lasts = plan.window(d, 10*time.Minute, 4*time.Hour)
		case calmRollback, faultRollback:
			if b.stateful {
				continue
			}
			e.at, e.lasts = plan.window(d, 8*time.Minute, 90*time.Minute)
			e.reason = map[bool]string{true: pick(d, []string{"拉不到镜像", "一直没就绪", "起来就退出"})}[e.is(faultRollback)]
		case calmLimit:
			e.at, e.lasts = plan.window(d, 2*time.Minute, 3*time.Minute)
			e.lasts = releaseTakes(b)
		default:
			e.at = time.Duration(d.between(float64(5*time.Minute), float64(plan.lasts-100*time.Minute))).Truncate(10 * time.Second)
			if !plan.fillIn(d, &e) {
				continue
			}
		}
		if plan.put(e) {
			want--
		}
	}
}

// acceptedLevel 认作新的平时的那件事此刻坏到几成：1 = 认下的那个水平
func (e *liveEvent) acceptedLevel(now time.Time) float64 {
	turns := e.from.Add(e.turns - e.at)
	switch {
	case now.Before(e.from) || !e.to.IsZero() && !now.Before(e.to):
		return 0
	case now.Before(turns) || e.then == thenStays:
		return 1
	case e.then == thenWorse:
		return 2.5
	case now.Before(turns.Add(betterFor)):
		return 0
	}
	return 1
}

// acceptAsUsual 人把它现在的水平认作新的平时；认不了的记下为什么
func (r *randomPlay) acceptAsUsual(e *liveEvent) {
	note := func(format string, args ...any) {
		r.truth.accepting = append(r.truth.accepting, fmt.Sprintf(format, args...))
	}
	open, err := r.engine.OpenIncidents(context.Background())
	if err != nil {
		note("读事件：%v", err)
		return
	}
	i := slices.IndexFunc(open, func(inc *aiops.Incident) bool {
		return nameOf(inc.Subject) == e.target && strings.Contains(inc.Subject, "/service/") && (inc.State == aiops.StateWarning || inc.State == aiops.StateIncident)
	})
	if i < 0 {
		note("%s 没有开着的可认", e.target)
		return
	}
	detail, err := r.engine.GetIncidentDetail(context.Background(), open[i].ID)
	if err != nil || detail == nil || detail.NewUsual == nil || detail.NewUsual.Status != aiops.NewUsualStatusAvailable {
		note("%s 开着，但不能认：%v %+v", e.target, err, detail.NewUsual)
		return
	}
	seen := []aiops.NewUsualKey{}
	for _, item := range detail.NewUsual.Items {
		seen = append(seen, item.Key())
	}
	if err := r.engine.AcceptNewUsual(context.Background(), detail.ID, "alice", seen); err != nil {
		note("认下 %s：%v", e.target, err)
		return
	}
	r.truth.acceptedAt = time.Now()
	r.settle()
}

// rollback 退回上一版：沿用原来的 ReplicaSet（版本号变成最新的），还留着的旧 Pod 不动
func (a *sceneApp) rollback(now time.Time) {
	old := a.rev - 1
	a.release(now, nil)
	if a.reuses == nil {
		a.reuses = map[int]int{}
	}
	a.reuses[a.rev] = old
	for _, p := range a.pods {
		if p.rev == old {
			p.rev = a.rev
		}
	}
}

// template 这个版本用的是第几个版本的样子（退回去的沿用原来的）
func (a *sceneApp) template(rev int) int {
	for {
		old, ok := a.reuses[rev]
		if !ok {
			return rev
		}
		rev = old
	}
}

// replaced 这个版本的 ReplicaSet 已经被后来退回去的沿用了
func (a *sceneApp) replaced(rev int) bool {
	for later, old := range a.reuses {
		if later != rev && old == rev {
			return true
		}
	}
	return false
}
