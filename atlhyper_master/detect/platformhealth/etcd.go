package platformhealth

import (
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// credible 这几条的不正常能不能当依据：里面有哪一条答过（同样的问法、同样的权限）。
// Agent 重启后它自己不记得了，主控记得见过的（round.answered）。
// 从启动起谁都没答过时分不清是坏了还是本来就不让问
func (r round) credible(all []cluster.EndpointCheck) bool {
	return slices.ContainsFunc(all, func(c cluster.EndpointCheck) bool { return c.LastOKAt != nil || r.answered[endpointKey(c)] })
}

func (r round) confirmed(c cluster.EndpointCheck, all []cluster.EndpointCheck) bool {
	return c.BadStreak >= cluster.PlatformBadRounds && r.credible(all)
}

// counting 不正常、还没到算出事的轮数：下不了结论，之前判过的先留着
func counting(c cluster.EndpointCheck) bool {
	return c.BadStreak > 0 && c.BadStreak < cluster.PlatformBadRounds
}

func endpointKey(c cluster.EndpointCheck) string {
	return c.Kind + "\x00" + c.Namespace + "\x00" + c.Target + "\x00" + c.Node
}

// judgeEtcd 每个 API server 背后的 etcd：挂在它那台节点上；多数台一起不正常时是严重。
// 没答的要先看 Agent 到那台的路通不通：不通时不下结论；已经判成 Agent 那台和别人之间不通时只作它的证据
func judgeEtcd(r round, o outlook) verdict {
	v := judgeStore(r, o)
	v.row = r.names().named(v.row)
	return v
}

func judgeStore(r round, o outlook) verdict {
	key := model.PlatformRowEtcd
	all := r.checks.Etcd
	if len(all) == 0 {
		return verdict{row: unknownRow(key, model.NewPhrase(model.PlatformEtcdNoEndpoints, nil)), unknown: true}
	}
	var usable, bad []cluster.EndpointCheck
	var waiting, unreached *cluster.EndpointCheck
	v := verdict{unknownNodes: map[string]bool{}}
	for i, c := range all {
		if c.ErrorType == cluster.EndpointErrorForbidden {
			continue
		}
		usable = append(usable, c)
		silent := !answered(c) && c.BadStreak >= cluster.PlatformBadRounds
		switch {
		case silent && (o.beyondBreak(c.Node) || !o.reaches(c.Node, o.podsOn, o.hostsOn)):
			v.unknownNodes[c.Node] = true
			if unreached == nil {
				unreached = &all[i]
			}
		// API server 明说 etcd 没过：不用以前答过也信
		case r.confirmed(c, all), c.BadStreak >= cluster.PlatformBadRounds && c.ErrorType == cluster.EndpointErrorBadAnswer:
			bad = append(bad, c)
		case counting(c):
			v.unknownNodes[c.Node] = true
			if waiting == nil {
				waiting = &all[i]
			}
		}
	}
	if len(usable) == 0 {
		return verdict{row: unknownRow(key, model.NewPhrase(model.PlatformEtcdForbidden, nil)), unknown: true}
	}
	risk := model.PlatformRiskHigh
	if len(bad)*2 > len(usable) {
		risk = model.PlatformRiskCritical
	}
	for _, c := range bad {
		if !r.nodeAway(c.Node) { // 那台不就绪、刚回来：是那台的事
			v.faults = append(v.faults, etcdFault(c, risk, r.now, r.names()))
		}
	}
	if unreached != nil && o.isolated {
		v.faults = append(v.faults, aiops.PlatformFault{SubjectKey: nodeSubject(o.from), Node: o.from, Metric: r.names().metric, Reason: aiops.PlatformAPIBeyondBreak,
			Since: sinceOr(unreached.BadSince, r.now), Risk: model.PlatformRiskEvidence, Detail: unreached.Node + " 等别的节点上的 API server 也连不上"})
	}
	return withEtcdRow(r, o, v, bad, usable, waiting, unreached)
}

// withEtcdRow 填上页面上的一行
func withEtcdRow(r round, o outlook, v verdict, bad, usable []cluster.EndpointCheck, waiting, unreached *cluster.EndpointCheck) verdict {
	key := model.PlatformRowEtcd
	real := slices.DeleteFunc(slices.Clone(v.faults), func(f aiops.PlatformFault) bool { return f.Reason == aiops.PlatformAPIBeyondBreak })
	switch {
	case len(real) > 1:
		v.row = rowOf(key, model.ToneCrit, model.PlatformEtcdMajority, map[string]any{"bad": len(bad), "total": len(usable)})
		v.row.Subject = real[0].SubjectKey
	case len(real) == 1:
		v.row = etcdBadRow(real[0], bad, r.names())
	case len(bad) > 0:
		v.row = rowOf(key, model.ToneWarn, model.PlatformEtcdNodeDown, map[string]any{"node": bad[0].Node})
		v.row.Subject = nodeSubject(bad[0].Node)
	case unreached != nil:
		v.row = o.pathRow(key)
	case waiting != nil:
		v.row = rowOf(key, model.ToneWarn, model.PlatformEtcdPending, map[string]any{"node": waiting.Node, "rounds": waiting.BadStreak, "need": cluster.PlatformBadRounds})
	case !anyOK(usable):
		v.unknown = true
		v.row = rowOf(key, model.ToneUnknown, model.PlatformEtcdNeverAnswered, map[string]any{"since": r.checks.StartedAt.UTC().Format(time.RFC3339)})
	default:
		v.row = rowOf(key, model.ToneOK, model.PlatformEtcdOK, map[string]any{"ms": slowest(usable), "count": len(usable)})
	}
	return v
}

// reason 不正常的样子 → 原因码
func (s storeNames) reason(c cluster.EndpointCheck) string {
	switch {
	case c.OK:
		return s.slow
	case c.ErrorType == cluster.EndpointErrorBadAnswer:
		return s.failed
	case c.ErrorType == cluster.EndpointErrorUnhealthy:
		return s.apiItself
	}
	return aiops.PlatformAPIUnreachable
}

func etcdFault(c cluster.EndpointCheck, risk float64, now time.Time, s storeNames) aiops.PlatformFault {
	f := aiops.PlatformFault{SubjectKey: nodeSubject(c.Node), Node: c.Node, Metric: s.metric, Reason: s.reason(c), Since: sinceOr(c.BadSince, now), Risk: risk}
	where := c.Node + " 上的"
	if c.Node == "" { // 端点对不上节点（托管的控制面等）：挂在 kubernetes 这个 Service 上
		f.SubjectKey, where = aiops.EntityKey("default", "service", "kubernetes"), ""
	}
	rounds := fmt.Sprintf("连着 %d 轮", c.BadStreak)
	switch f.Reason {
	case s.slow:
		f.Detail = fmt.Sprintf("%s%s答得很慢：%s，最近一次 %s", where, s.inWords, rounds, msText(c.LatencyMs))
	case s.failed:
		f.Detail = fmt.Sprintf("%s API server 说%s没答：%s", where, s.inWords, rounds)
	case s.apiItself:
		f.Detail = fmt.Sprintf("%s API server 说自己不正常（不是%s的事）：%s", where, s.inWords, rounds)
	default:
		f.Detail = fmt.Sprintf("%s API server 连不上：%s", where, rounds)
	}
	return f
}

func etcdBadRow(f aiops.PlatformFault, bad []cluster.EndpointCheck, s storeNames) model.PlatformRow {
	code := map[string]string{s.slow: model.PlatformEtcdSlow, s.failed: model.PlatformEtcdFailed,
		aiops.PlatformAPIUnreachable: model.PlatformEtcdAPIUnreachable, s.apiItself: model.PlatformEtcdAPIUnhealthy}[f.Reason]
	params := map[string]any{"node": f.Node}
	for _, c := range bad {
		if c.Node == f.Node && f.Reason == s.slow {
			params["ms"] = c.LatencyMs
		}
	}
	row := rowOf(model.PlatformRowEtcd, model.ToneCrit, code, params)
	row.Subject = f.SubjectKey
	return row
}

func anyOK(checks []cluster.EndpointCheck) bool {
	for _, c := range checks {
		if c.OK {
			return true
		}
	}
	return false
}

func slowest(checks []cluster.EndpointCheck) float64 {
	worst := 0.0
	for _, c := range checks {
		if c.OK {
			worst = max(worst, c.LatencyMs)
		}
	}
	return worst
}
