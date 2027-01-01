// group_item.go 列表与详情共用的一条错误：首次与最近出现的时刻、类别、状态、影响面。

package errorgroups

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// seenRange 第一次 / 最近一次出现：这段时间 Agent 看到的与库里存的（rowOf 那一行），取较早 / 较晚者
func seenRange(g *apm.ErrorGroupStat, fp string, stored *storedView) (first, last time.Time) {
	first, last = g.FirstAt, g.LastAt
	if st, _ := stored.rowOf(g, fp); st != nil {
		if !st.FirstSeen.IsZero() && st.FirstSeen.Before(first) {
			first = st.FirstSeen
		}
		if st.LastSeen.After(last) {
			last = st.LastSeen
		}
	}
	return first, last
}

// codeWindowFor 代码改动查哪段：从 start 起 ErrorCodeWindow，不超过现在；离现在不到 1 分钟时取 1 分钟
// （查代码改动的一方再往前多找发布）。没有开始时间时取到现在为止的 ErrorCodeWindow
func codeWindowFor(start, now time.Time) model.ErrorCodeWindowRange {
	if start.IsZero() {
		start = now.Add(-model.ErrorCodeWindow)
	}
	to := start.Add(model.ErrorCodeWindow)
	latest := now
	if minEnd := start.Add(time.Minute); minEnd.After(latest) {
		latest = minEnd
	}
	if latest.Before(to) {
		to = latest
	}
	return model.ErrorCodeWindowRange{From: stamp(start), To: stamp(to)}
}

// itemInput 一种错误这段时间的数：分组键、指纹（旧指纹那一种是旧指纹）、过去同一时段的次数、所在服务的入口请求数
type itemInput struct {
	stat     *apm.ErrorGroupStat
	fp       string
	baseline int64
	requests int64
	from, to time.Time // 看的那一段
}

// item 一种错误这段时间的样子（状态、影响、第一次 / 最近一次取库里的与这段时间的较早 / 较晚者）。
// 盯着它的条件开的事件按指纹找，找不到再按旧指纹（条件是分法改之前建的）
func (s *Service) item(x itemInput, stored *storedView, rules model.ErrorGroupRules, canReadContent bool) model.ErrorGroupItem {
	g, fp := x.stat, x.fp
	first, last := seenRange(g, fp, stored)
	known, incident := false, ""
	in := stateInput{windowFrom: x.from, freshFrom: freshSince(x.from, x.to), count: g.Count, baselineCount: x.baseline, baselineDays: baselineDaysFor(rules)}
	st, ep := stored.rowOf(g, fp)
	if st != nil {
		known = st.KnownBy != ""
	}
	if ep != nil {
		in.episodes, in.latestEpisodeStart = ep.Episodes, ep.LatestStartedAt
		if ep.LatestOpen {
			incident = ep.LatestIncidentID
		}
	}
	if incident == "" {
		incident = stored.watching[fp]
	}
	for _, p := range predecessorsOf(g) {
		if incident != "" {
			break
		}
		incident = stored.watching[p.fp]
	}
	in.firstSeen, in.known = first, known
	it := model.ErrorGroupItem{
		Fingerprint: fp, Service: g.Service, Namespace: g.Namespace, Environment: g.Environment, Type: g.ErrorType, Operation: g.Operation,
		Call: g.Peer != "", Class: ClassOf(g.ErrorGroupKey), StatusCode: g.StatusCode, Method: g.Method,
		Count: g.Count, Series: g.Buckets, FirstSeen: stamp(first), LastSeen: stamp(last),
		State: stateOf(in), Known: known, IncidentID: incident,
		Affected: model.ErrorAffected{Count: g.Traces, Pct: pct(g.Traces, x.requests)},
	}
	if it.Series == nil {
		it.Series = []int64{}
	}
	it.Related = []model.ErrorRelation{}
	// 被调的路径、对端（被调方的主机等）与样例信息是内容级：没有 traces.read 时置空并标明隐去
	it.Operation, it.Peer, it.OperationHidden, it.PeerHidden = model.ErrorCallView(it.Call, canReadContent, g.Operation, g.Peer)
	if canReadContent && len(g.Samples) > 0 {
		it.SampleMessage = g.Samples[0].Message
	}
	return it
}

// pct 百分比，保留一位；分母为 0 时为 0；超过 100 按 100（同一个请求可能出现在几种错误里）
func pct(part, whole int64) float64 {
	if whole <= 0 {
		return 0
	}
	v := float64(part) / float64(whole) * 100
	if v > 100 {
		v = 100
	}
	return float64(int64(v*10+0.5)) / 10
}

// ClassOf 一种错误的类别（页面与筛选用的叫法）：调用方的问题 / 服务端的
func ClassOf(k apm.ErrorGroupKey) string {
	if k.Class == apm.ErrorClassClient {
		return model.ErrorClassClient
	}
	return model.ErrorClassServer
}
