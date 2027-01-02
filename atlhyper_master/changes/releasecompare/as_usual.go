package releasecompare

import (
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// as_usual.go 发布之后高过了平时的上沿，可是平时就会这样，不是这一版带来的：
//   - 每天这个时候都这样（跑批处理）：前几天这个时候比平常多坏的分钟数不比现在少，现在也没有比那时又慢一截
//   - 慢的、失败多的接口用得多了，每个接口都和自己平时一样；去掉它们之后只剩碰巧坏的一两个的，也算
//
// 两样都用持续变差的检测那一套（detect/aiops/sustained），读的是主控自己存着的按小时的统计与快照里现成的接口统计，不查 ClickHouse

const (
	// usualSlack 多坏的分钟数比前几天这个时候多出不到两成的，算一样
	usualSlack = 1.2
	// mixFresh 快照里的接口统计是最近 apm.SnapshotWindow 的：看的那一段过完很久才补看的，说的已经不是那一段
	mixFresh = 10 * time.Minute
	// slowestShare P99 过线 = 比那条线慢的请求占到这么多
	slowestShare = 0.01
)

// usualFor 判这一次发布背后的一个服务用；usual 为 nil（没接上按小时的统计）时不看
func usualFor(usual *sustained.UsualHours, snap *cluster.ClusterSnapshot, id serviceresolve.TracedIdentity, released, now time.Time) func(verdictMetric, *model.ReleaseWindow, float64) usualReason {
	if usual == nil || snap.OTel == nil {
		return nil
	}
	env, requests := id.Env, int64(0)
	for _, s := range snap.OTel.APMServices { // 认不准环境的取请求最多的那一行（同 fillWindow）
		if s.Name == id.Name && s.Namespace == id.Namespace && (id.Env == "" || s.Environment == id.Env) && s.SpanCount > requests {
			env, requests = s.Environment, s.SpanCount
		}
	}
	key := aiops.ServiceKey(id.Namespace, id.Name, env)
	operations := operationsNow(snap, id, env)
	return func(m verdictMetric, w *model.ReleaseWindow, high float64) (why usualReason) {
		from, err1 := time.Parse(time.RFC3339, w.From)
		to, err2 := time.Parse(time.RFC3339, w.To)
		if err1 != nil || err2 != nil {
			return why
		}
		failing, bad, line := m.baseline == "apm_error_rate", w.ErrorPct/100, high/100
		over := sustained.MixLine{Failing: failing, Share: line, Requests: float64(w.Requests), Least: aiops.MinFailures}
		if !failing {
			bad, line = sustained.SlowerShare(w.P50Ms, w.P95Ms, w.P99Ms, high), high
			over.Ms, over.Share, over.Least = high, slowestShare, minSlowRequests
		}
		if same, ok := usual.SameTimeOf(key, from, to, released, now, failing, line); ok {
			// 比平常多坏的分钟数差不多，并且没有比那时明显又慢一截（与「发布前就慢着的，又慢了一截」同一条线：整点的数里掺着不跑批处理的那一段，会低一些）
			why.daily = (bad-same.Usually)*to.Sub(from).Minutes() <= usualSlack*same.MoreMinutes && (failing || !clearlySlower(&model.ReleaseWindow{P95Ms: same.P95, P99Ms: same.P99}, w))
		}
		if !why.daily && now.Sub(to) <= mixFresh {
			why.mix = usual.OnlyMix(key, requests, operations, released, now, over)
		}
		return why
	}
}

// operationsNow 快照里这个服务的各接口；沿用着很久以前的一份时不要，说的可能是发布之前的占比
func operationsNow(snap *cluster.ClusterSnapshot, id serviceresolve.TracedIdentity, env string) []*apm.OperationStats {
	if snap.OTel.Outdated(cluster.OTelSignalAPMOperations, snap.FetchedAt) {
		return nil
	}
	var out []*apm.OperationStats
	for i := range snap.OTel.APMOperations {
		if o := &snap.OTel.APMOperations[i]; o.ServiceName == id.Name && o.Namespace == id.Namespace && o.Environment == env {
			out = append(out, o)
		}
	}
	return out
}
