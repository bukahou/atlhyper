// hosts.go 同一个对象已经有一起开着时，新过线的这一条并进去，还是另开一起。
// 并进去的不另外告诉人，所以只有那一起说的就是这件事（同一项指标），或者前后脚坏的、不比它轻的，才替得了它说；
// 一直开着的轻事（证书快到期、压在线上的条件、没到要说的程度的）挡不住别的
package alertcond

import (
	"context"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/model_v3/probe"
)

const metricCertDaysLeft = "probe.cert_days_left"

// signalOfMetric 系统自己发现的事件说的是哪一类信号时，与这一项指标是同一件事
var signalOfMetric = map[string]string{
	"service.error_rate":   aiops.SignalAPMErrors,
	"service.p95":          aiops.SignalAPMLatency,
	"service.rps":          aiops.SignalRequestDrop,
	"pod.memory_limit_pct": aiops.SignalMemoryFilling,
}

// openHost 一起进行中的事件
type openHost struct {
	*aiops.Incident
	metric string          // 条件、自带检测开的：看的是哪一项指标；系统发现的、条件已经删了的为空
	root   *aiops.Incident // 它归在哪一起进行中的事件下面；没有为 nil
}

// about 说的是不是这一项指标的事
func (h openHost) about(metric string) bool {
	if h.metric != "" {
		return h.metric == metric
	}
	return h.What != nil && h.What.Signal != "" && h.What.Signal == signalOfMetric[metric]
}

const (
	// mostlyFailing 一半以上的请求都失败了，与从外面打不开是一回事
	mostlyFailing = 50
	// expectedRuns 这么多请求失败的这一段里，按比例算会碰巧连着失败这么多次的回数，不到它才算真的打不开
	expectedRuns = 0.01
)

// saysUnreachable 系统发现的这一起，或它归到的源头，说的事已经够让从外面连着 failures 次打不开：背后的副本全断了，
// 一半以上的请求失败，或照这个比例失败了这么久、碰巧也会有一回连着这么多次
func (h openHost) saysUnreachable(failures float64, now time.Time) bool {
	failing, since := 0.0, now.Add(-time.Hour)
	for _, inc := range []*aiops.Incident{h.Incident, h.root} {
		if inc == nil || inc.What == nil {
			continue
		}
		if r := inc.What.Replicas; r != nil && r.Desired > 0 && r.Down >= r.Desired {
			return true
		}
		if n := inc.What.Number; inc.What.Kind == aiops.WhatFailing && n != nil && n.Now != nil {
			failing = max(failing, *n.Now)
			if inc.StartedAt.Before(since) {
				since = inc.StartedAt
			}
		}
	}
	tries := now.Sub(since).Seconds() / probe.DefaultInterval
	return failing >= mostlyFailing || failures < probe.MaxFailAfter && tries*math.Pow(failing/100, failures) >= expectedRuns
}

// claim 新过线的这一条：看哪一项指标、多重、现在的值、从什么时候起过线
type claim struct {
	metric, severity string
	value            float64
	since            time.Time
}

// speaksFor 这一起替不替得了新过线的这一条说
func (h openHost) speaksFor(c claim, now time.Time) bool {
	switch {
	case h.about(c.metric):
		return true
	case c.metric == MetricProbeFailures && h.saysUnreachable(c.value, now):
		return true
	case h.metric == metricCertDaysLeft:
		return false // 证书快到期会一直开到续期，与别的都不是一回事
	case h.State == aiops.StateWarning && now.Sub(h.StartedAt) >= aiops.RootLongBefore:
		return false // 开了这么久还没到要告诉人的程度
	}
	return severity.AtLeast(h.Severity, c.severity) && c.since.Sub(h.StartedAt) < aiops.RootLongBefore
}

// openHosts 进行中的事件按（集群, 对象），早开的在前；active 是它们的编号。读不到时 active 为 nil
type openHosts struct {
	by     map[string][]openHost
	active map[string]bool
}

// ended 并进的那一起已经不在进行
func (h openHosts) ended(st *condState) bool {
	return st.phase == phaseAttached && h.active != nil && !h.active[st.incidentID]
}

func hostKey(clusterID, subject string) string { return clusterID + "\x00" + subject }

// lookup 给一条条件用的查找：同一对象正在进行（预警或事件中）、替得了它说的事件，这条条件（或自带条件）自己开的不算；
// 读不到进行中的事件时一律没有（各开各的）
func (h openHosts) lookup(st *condState, conditionID string, c *model.AlertCondition, v verdict, now time.Time) hostLookup {
	return func(subject string) string {
		if c == nil {
			return ""
		}
		mine := claim{metric: c.Metric, severity: c.Severity, value: v.worst.value, since: st.breachSince}
		if mine.since.IsZero() {
			mine.since = now
		}
		for _, inc := range h.by[hostKey(st.clusterID, subject)] {
			if ownerOf(inc.Incident) == conditionID {
				continue
			}
			one := mine
			if st.phase == phaseAttached && inc.ID == st.incidentID {
				one.since = inc.StartedAt // 已经并进去了的：中间回到过线内也不重新比先后
			}
			if inc.speaksFor(one, now) {
				return inc.ID
			}
		}
		return ""
	}
}

// openIncidentsBySubject 进行中的事件（预警或事件中；恢复观察中的不算，条件此时满足应当另开）
func (s *Service) openIncidentsBySubject(ctx context.Context, conds map[string]*model.AlertCondition) openHosts {
	list, _, err := s.sink.GetIncidents(ctx, aiops.IncidentQueryOpts{Phase: aiops.PhaseActive, Limit: maxOpenIncidents})
	if err != nil {
		log.Warn("读进行中的事件失败，这一轮条件各开各的事件", "err", err)
		return openHosts{}
	}
	out, active := openHosts{by: map[string][]openHost{}, active: map[string]bool{}}, map[string]*aiops.Incident{}
	for _, inc := range list {
		active[inc.ID] = inc
	}
	for _, inc := range list {
		if inc.ResolvedAt != nil || (inc.State != aiops.StateWarning && inc.State != aiops.StateIncident) {
			continue
		}
		host := openHost{Incident: inc, root: active[inc.RootIncidentID]}
		if c := conds[inc.ConditionID]; c != nil {
			host.metric = c.Metric
		} else if inc.Detector != nil {
			if spec, ok := specOf(inc.Detector.Key); ok {
				host.metric = spec.metric
			}
		}
		key := hostKey(inc.ClusterID, inc.Subject)
		out.by[key], out.active[inc.ID] = append(out.by[key], host), true
	}
	for _, hosts := range out.by {
		slices.SortStableFunc(hosts, func(a, b openHost) int { return a.StartedAt.Compare(b.StartedAt) }) // 有几起时并进最早的那起
	}
	return out
}

// maxOpenIncidents 一轮最多看多少起进行中的事件（远多于正常情况）
const maxOpenIncidents = 1000
