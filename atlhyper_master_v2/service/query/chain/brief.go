package chain

import (
	"encoding/json"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/codelocate/source"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
)

// usualCells 开始之前至少有这么多格才说「从多少」；不够时只说最高多少
const usualCells = 3

func emptyBrief() model.ChainBrief {
	return model.ChainBrief{Impact: []model.Phrase{}, Known: []model.Phrase{}}
}

// LineReader 一个指标上的告警线；没有为 nil
type LineReader func(metric string) *model.ChainLine

// WithBrief 各环都排完、曲线与变更都取完之后归纳第一屏要的：各环算不算有问题、最高的点；侧卡画哪一环与它的线；影响；到现在知道的
func WithBrief(c *model.IncidentChain, detail *aiops.IncidentDetail, line LineReader) {
	for i := range c.Lanes {
		c.Lanes[i].Peak = lanePeak(&c.Lanes[i], c.Timestamps)
		c.Lanes[i].Health = healthOf(&c.Lanes[i])
	}
	focus := focusLane(c.Lanes, detail)
	if focus != nil {
		if focus.Type != "external" { // 外部一行画的是打开要多久，看不出打不开：侧卡不画，失败了几次写在影响里
			c.Brief.FocusLane = focus.Key
		}
		if c.Brief.FocusLane != "" && focus.Metric != nil && line != nil {
			c.Brief.Line = line(focus.Metric.Key)
		}
		c.Brief.Impact = append(c.Brief.Impact, laneImpact(focus, focus)...)
		live := detail.State == aiops.StateWarning || detail.State == aiops.StateIncident
		if p := knownOf(focus, c.Timestamps, live && detail.Clearing == nil); p != nil {
			c.Brief.Known = append(c.Brief.Known, *p)
		}
	}
	if len(c.Brief.Impact) == 0 { // 出问题的那一环上没有可数的（Pod、节点）：看别的有问题的一环有没有请求失败
		for i := range c.Lanes {
			if l := &c.Lanes[i]; l.Health == model.ChainHealthProblem && l.Linked == nil && l != focus {
				if got := laneImpact(l, focus); len(got) > 0 {
					c.Brief.Impact = append(c.Brief.Impact, got...)
					break
				}
			}
		}
	}
	if s := c.Brief.Suspect; s != nil {
		code, params := insight.CodeIncidentKnownDeployPlain, map[string]any{"name": s.Name, "at": s.At}
		if s.To != "" {
			code, params["to"] = insight.CodeIncidentKnownDeploy, s.To
		}
		c.Brief.Known = append(c.Brief.Known, model.NewPhrase(code, params))
	}
}

// healthOf 有起点、是源头、被终止过、或是归并带出来的算有问题；取到了曲线没有这些的是没发现异常；曲线也没取到的说不准
func healthOf(l *model.ChainLane) string {
	switch {
	case l.OnsetIndex != nil, l.Linked != nil, l.Note == model.ChainNoteKilled, l.Role == model.ChainRoleRoot, l.Role == model.ChainRoleLocalRoot, l.Role == model.ChainRolePropagated:
		return model.ChainHealthProblem
	case l.Status == "ok" && l.Metric != nil:
		return model.ChainHealthQuiet
	}
	return model.ChainHealthUnknown
}

// lanePeak 起点前一格到现在最高的点（没有起点的看整条时间轴）。起点是发现的时刻，总比发生晚一点，尖峰可能落在前一格
func lanePeak(l *model.ChainLane, times []string) *model.ChainCurrent {
	if l.Metric == nil {
		return nil
	}
	from := 0
	if l.OnsetIndex != nil {
		from = max(0, *l.OnsetIndex-1)
	}
	var out *model.ChainCurrent
	for i := from; i < len(l.Values); i++ {
		if v := l.Values[i]; v != nil && (out == nil || *v > out.Value) {
			out = &model.ChainCurrent{Value: *v, Unit: l.Metric.Unit, At: times[i]}
		}
	}
	return out
}

// focusLane 出问题的那一环：从外面打不开的事件取外部一行；其余取源头；源头没有曲线时取第一个有曲线的有问题的一环，都没有时仍是源头
func focusLane(lanes []model.ChainLane, detail *aiops.IncidentDetail) *model.ChainLane {
	var root, drawn *model.ChainLane
	for i := range lanes {
		l := &lanes[i]
		if l.Health != model.ChainHealthProblem || l.Linked != nil {
			continue
		}
		if detail.Detector != nil && l.Type == "external" && l.Entity.Host == detail.Detector.Target {
			return l
		}
		if l.Role == model.ChainRoleRoot || l.Role == model.ChainRoleLocalRoot {
			root = l
		}
		if drawn == nil && l.Metric != nil && l.Type != "external" {
			drawn = l
		}
	}
	if root != nil && root.Metric == nil && drawn != nil {
		return drawn
	}
	if root == nil {
		return drawn
	}
	return root
}

// usualOf 起点之前各格的中位数；格数不够时 ok 为假
func usualOf(l *model.ChainLane) (float64, bool) {
	if l.OnsetIndex == nil {
		return 0, false
	}
	var before []float64
	for _, v := range l.Values[:min(*l.OnsetIndex, len(l.Values))] {
		if v != nil {
			before = append(before, *v)
		}
	}
	if len(before) < usualCells {
		return 0, false
	}
	slices.Sort(before)
	return before[len(before)/2], true
}

// laneImpact 一环上的影响：失败了几个请求、占多少；时延最高多少；从外面打开失败了几次。不是侧卡那一环时带上名字
func laneImpact(l, focus *model.ChainLane) []model.Phrase {
	var out []model.Phrase
	if r := l.Requests; r != nil && r.Failed > 0 && r.Total > 0 {
		code, params := insight.CodeIncidentImpactRequests, map[string]any{"count": r.Failed, "pct": round1(float64(r.Failed) * 100 / float64(r.Total))}
		if l != focus {
			code, params["name"] = insight.CodeIncidentImpactRequestsAt, l.Entity.Name
		}
		out = append(out, model.NewPhrase(code, params))
	}
	if l.Type == "external" && l.ProbeFailures > 0 {
		out = append(out, model.NewPhrase(insight.CodeIncidentImpactProbe, map[string]any{"host": l.Entity.Host, "count": l.ProbeFailures}))
	}
	if l.Metric != nil && l.Metric.Key == model.ChainMetricServiceP95 && l.OnsetIndex != nil && l.Peak != nil {
		if from, ok := usualOf(l); ok && l.Peak.Value > from {
			out = append(out, model.NewPhrase(insight.CodeIncidentImpactLatency, map[string]any{"toMs": l.Peak.Value, "fromMs": from}))
		}
	}
	return out
}

// knownOf 出问题的指标从多少升到多少、几点开始：进行中、现在仍比平时高的写现在的值，其余写最高的；
// 没有比平时高过、没有起点、没有曲线、不是比例或时延的不写
func knownOf(l *model.ChainLane, times []string, live bool) *model.Phrase {
	if l.Metric == nil || l.OnsetIndex == nil || l.Peak == nil {
		return nil
	}
	to := l.Peak.Value
	from, usual := usualOf(l)
	if live && usual && l.Current != nil && l.Current.Value > from {
		to = l.Current.Value
	}
	if usual && to <= from {
		return nil
	}
	at := times[*l.OnsetIndex]
	var p model.Phrase
	switch l.Metric.Key {
	case model.ChainMetricServiceErrorRate, model.ChainMetricIngressErrorRate:
		p = model.NewPhrase(insight.CodeIncidentKnownErrorRateAt, map[string]any{"toPct": round1(to), "at": at})
		if usual {
			p = model.NewPhrase(insight.CodeIncidentKnownErrorRate, map[string]any{"fromPct": round1(from), "toPct": round1(to), "at": at})
		}
	case model.ChainMetricServiceP95:
		p = model.NewPhrase(insight.CodeIncidentKnownLatencyAt, map[string]any{"toMs": to, "at": at})
		if usual {
			p = model.NewPhrase(insight.CodeIncidentKnownLatency, map[string]any{"fromMs": from, "toMs": to, "at": at})
		}
	default:
		return nil
	}
	return &p
}

// abnormalEndOf 出问题到哪一刻为止：进行中的到时间轴终点（to，不含），已回落、正在确认的到回落那一刻，其余到异常结束
func abnormalEndOf(detail *aiops.IncidentDetail, to time.Time) time.Time {
	if detail.Clearing != nil {
		return detail.Clearing.Since
	}
	if detail.State == aiops.StateWarning || detail.State == aiops.StateIncident {
		return to
	}
	if end := detail.StartedAt.Add(time.Duration(detail.DurationS) * time.Second); end.Before(to) {
		return end
	}
	return to
}

// abnormalFrom 这一环从哪一格起算出问题：它的起点那一格；没有起点时从事件开始算
func abnormalFrom(l *model.ChainLane, times []time.Time, detail *aiops.IncidentDetail) time.Time {
	if l.OnsetIndex != nil && *l.OnsetIndex < len(times) {
		return times[*l.OnsetIndex]
	}
	return detail.StartedAt
}

func countRequests(l *model.ChainLane, total, failed int64) {
	if l.Requests == nil {
		l.Requests = &model.LaneRequests{}
	}
	l.Requests.Total += total
	l.Requests.Failed += failed
}

// suspectOf 点名的那次发布：早多久、换镜像的前后标签（几个容器一起换时取第一个）
func suspectOf(d *deployCandidate, onset time.Time) *model.ChainSuspect {
	from, to := RolloutTags(d.item.Detail)
	return &model.ChainSuspect{Key: d.item.Entity.Key, Namespace: d.item.Entity.Namespace, Name: d.item.Entity.Name, At: d.item.At,
		BeforeSeconds: int64(onset.Sub(d.at) / time.Second), From: from, To: to}
}

// RolloutTags 一次发布换镜像的前后标签（几个容器一起换时取第一个）；不是换镜像、镜像没有标签为空串
func RolloutTags(detail json.RawMessage) (from, to string) {
	var d struct {
		Images []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"images"`
	}
	if json.Unmarshal(detail, &d) != nil || len(d.Images) == 0 {
		return "", ""
	}
	return source.ImageTag(d.Images[0].From), source.ImageTag(d.Images[0].To)
}
