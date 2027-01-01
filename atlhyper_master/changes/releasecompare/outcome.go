package releasecompare

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
)

const (
	// unreadAfter 发布这么久还没算出来的，写没查到（平时满 Side 之后一两分钟就有）
	unreadAfter = Side + 5*time.Minute
	// maxNamed 变差的点名几个，其余写个数
	maxNamed = 3
)

// OutcomesOf 一条发布背后各个服务怎么样，按服务名排；别的种类、没有等着算的（以前的发布）、背后没有看得到请求的服务时为空。
// 只读存着的那一份：总览、变更、服务清单、服务详情、AI 工具都从这里来
func OutcomesOf(it model.ChangeItem, now time.Time) []model.ReleaseOutcome {
	at, err := time.Parse(time.RFC3339, it.At)
	if it.Kind != changes.KindRollout || it.Check == nil || err != nil {
		return nil
	}
	c, minutes := it.Check, func(to time.Time) int { return max(0, int(to.Sub(at)/time.Minute)) }
	if !c.Judged {
		one := model.ReleaseOutcome{At: it.At, State: model.ReleaseWatching, Minutes: minutes(now), Worse: []model.ReleaseWorseMetric{}}
		switch next, err := time.Parse(time.RFC3339, c.ReplacedAt); {
		case err == nil:
			one.State, one.Minutes = model.ReleaseReplaced, minutes(next)
		case now.Sub(at) > unreadAfter:
			one.State, one.Minutes = model.ReleaseUnread, 0
		}
		out := []model.ReleaseOutcome{}
		for _, name := range slices.Sorted(maps.Keys(recordedServices(it.Detail))) { // 发布那一刻记下的几个服务（只有名字）
			one.Name = name
			out = append(out, one)
		}
		return out
	}
	out := make([]model.ReleaseOutcome, 0, len(c.Services))
	for _, s := range c.Services {
		o := model.ReleaseOutcome{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment, At: it.At}
		if o.State, o.Worse = stateOf(c, s); o.State == model.ReleaseBlip {
			o.Switching = s.Compare.Switching
		}
		switch o.State {
		case model.ReleaseWatching:
			o.Minutes = minutes(now)
		case model.ReleaseFineSoFar:
			o.Minutes = int(VerdictMinDuration / time.Minute)
		}
		out = append(out, o)
	}
	return out
}

// stateOf 算过的一个服务：判成什么，变差了的现在怎么样
func stateOf(c *model.ReleaseCheck, s model.CheckedService) (string, []model.ReleaseWorseMetric) {
	none := []model.ReleaseWorseMetric{}
	if s.Compare == nil || s.Compare.Verdict == nil {
		return model.ReleaseUnread, none
	}
	switch s.Compare.Verdict.Status {
	case model.ReleaseVerdictWorse:
		state := cmp.Or(s.Now, model.ReleaseStillWorse)
		if s.Superseded && state != model.ReleaseRecovered {
			state = model.ReleaseReplacedWorse
		}
		return state, worseMetrics(s.Compare)
	case model.ReleaseVerdictAlready, model.ReleaseVerdictBetter:
		if s.Compare.Verdict.Status == model.ReleaseVerdictBetter || s.Now == model.ReleaseRecovered {
			return model.ReleaseAlreadyRecovered, worseMetrics(s.Compare)
		}
		return model.ReleaseAlreadyWorse, worseMetrics(s.Compare)
	case model.ReleaseVerdictBlip:
		return model.ReleaseBlip, worseMetrics(s.Compare)
	case model.ReleaseVerdictNormal:
		if !c.Final {
			return model.ReleaseFineSoFar, none
		}
		return model.ReleaseFine, none
	case model.ReleaseVerdictFewSamples:
		switch {
		case !c.Final:
			return model.ReleaseWatching, none
		case s.Compare.After != nil && s.Compare.After.Requests == 0:
			return model.ReleaseNoRequests, none
		case s.Compare.Settled != nil:
			return model.ReleaseFewAfterSwitch, none
		}
		return model.ReleaseFewSamples, none
	}
	return model.ReleaseNoBaseline, none
}

// worseMetrics 要写数的几项（变差的，或发布前就在变差的，或只在换版时变差过的），请求没了的在前，再是错误。变慢按 P99 判，写 P95 从多少到多少（P95 没涨、
// 发布前就慢着的、换版时慢了一下的写 P99）；发布前没有几个请求时没有「从多少」，写 P99 与平时最多多少。只在换版时变差过的另写换完之后是多少
func worseMetrics(c *model.ReleaseCompare) []model.ReleaseWorseMetric {
	out := []model.ReleaseWorseMetric{}
	after := c.After
	if after == nil {
		return out
	}
	for _, m := range c.Verdict.Metrics {
		if !counts(c.Verdict, m) {
			continue
		}
		if m.Metric == metricRequests {
			was := m.High
			out = append(out, model.ReleaseWorseMetric{Kind: model.ReleaseWorseGone, Metric: "perMinute", Before: &was, After: m.After, Minutes: windowMinutes(c.Before)})
			continue
		}
		before, minutes := startOf(c, m), 0
		had := before != nil
		if had {
			minutes = windowMinutes(before)
		}
		usual := m.High
		one := model.ReleaseWorseMetric{Kind: model.ReleaseWorseSlower, Metric: m.Metric, After: m.After, Usual: &usual, Minutes: minutes}
		if m.Blip && c.Verdict.Status == model.ReleaseVerdictBlip {
			settled := c.Settled.P99Ms
			if m.Metric == "errorPct" {
				settled = c.Settled.ErrorPct
			}
			one.Settled = &settled
		}
		switch {
		case m.Metric == "errorPct":
			one.Kind = model.ReleaseWorseErrors
			if had {
				one.Before = &before.ErrorPct
			}
		case had && m.Worse && after.P95Ms > before.P95Ms:
			one.Metric, one.Before, one.After, one.Usual = "p95Ms", &before.P95Ms, after.P95Ms, nil
		case had:
			one.Before = &before.P99Ms
		}
		out = append(out, one)
	}
	return out
}

// windowMinutes 比的那一段有几分钟
func windowMinutes(w *model.ReleaseWindow) int {
	from, err1 := time.Parse(time.RFC3339, w.From)
	to, err2 := time.Parse(time.RFC3339, w.To)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(to.Sub(from) / time.Minute)
}

// recordedServices 发布那一刻记下了平时范围的几个服务
func recordedServices(detail json.RawMessage) map[string]json.RawMessage {
	var d struct {
		Usual map[string]json.RawMessage `json:"usualAtRelease"`
	}
	_ = json.Unmarshal(detail, &d)
	known := maps.Clone(d.Usual)
	maps.DeleteFunc(known, func(_ string, ranges json.RawMessage) bool { return string(ranges) == "[]" })
	if len(known) > 0 { // 一项平时的范围都没有的，多半是改名前的旧名字
		return known
	}
	return d.Usual
}

// saidFirst 几种情形一起有时谁先说
var saidFirst = []string{model.ReleaseStillWorse, model.ReleaseUnclear, model.ReleaseReplacedWorse, model.ReleaseRecovered, model.ReleaseUnread,
	model.ReleaseWatching, model.ReleaseBlip, model.ReleaseFineSoFar, model.ReleaseFine, model.ReleaseAlreadyWorse, model.ReleaseAlreadyRecovered,
	model.ReleaseReplaced, model.ReleaseNoRequests, model.ReleaseFewAfterSwitch, model.ReleaseFewSamples, model.ReleaseNoBaseline}

// worseBefore 变差过的几种
func worseBefore(state string) bool {
	return slices.Index(saidFirst, state) < slices.Index(saidFirst, model.ReleaseUnread)
}

// AfterOf 一条或同一次发布的几条合起来，写成几句：变差过的点名（请求没了的、错误多了的在前），有变差过的就不说其余的没有变差；没有可说的为 nil。
// 换版时出过错的点名、写失败了几个，别的变差了也照写（多半是旧的停下来时没收拾好，每次发布都会来一遍）；换版时慢了一下的只写几个
func AfterOf(items []model.ChangeItem, now time.Time) *model.ReleaseAfter {
	type key struct{ state, kind string }
	swapErrors, swapSlower := key{model.ReleaseBlip, model.ReleaseWorseErrors}, key{model.ReleaseBlip, model.ReleaseWorseSlower}
	at := map[key]*model.ReleaseAfterPart{}
	out := &model.ReleaseAfter{Tone: model.ToneUnknown}
	worse := false
	for _, it := range items {
		for _, o := range OutcomesOf(it, now) {
			out.Services++
			kinds := []string{""}
			worse = worse || worseBefore(o.State)
			if len(o.Worse) > 0 {
				kinds = kinds[:0]
				for _, m := range o.Worse {
					kinds = append(kinds, m.Kind)
				}
			}
			if o.State == model.ReleaseBlip { // 又错又慢的只说出过错
				kinds = kinds[:1]
			}
			if o.State == model.ReleaseStillWorse && recent(o, now) {
				out.Tone = model.ToneWarn
			}
			for _, kind := range kinds {
				k := key{o.State, kind}
				if at[k] == nil {
					at[k] = &model.ReleaseAfterPart{State: o.State, Kind: kind, Names: []string{}}
				}
				p := at[k]
				p.Count++
				p.Minutes = max(p.Minutes, o.Minutes)
				if k == swapErrors && o.Switching != nil {
					p.Failed += o.Switching.Failed
				}
				if kind != "" && k != swapSlower {
					p.Names = append(p.Names, o.Name)
				}
			}
		}
	}
	if out.Services == 0 {
		return nil
	}
	for _, state := range saidFirst {
		for _, kind := range []string{"", model.ReleaseWorseGone, model.ReleaseWorseErrors, model.ReleaseWorseSlower} {
			k := key{state, kind}
			if worse && !worseBefore(state) && k != swapErrors {
				continue
			}
			if p := at[k]; p != nil {
				slices.Sort(p.Names)
				p.More = max(0, len(p.Names)-maxNamed)
				p.Names = p.Names[:min(maxNamed, len(p.Names))]
				out.Parts = append(out.Parts, *p)
			}
		}
	}
	if !worse && (at[key{model.ReleaseFine, ""}] != nil || at[swapErrors] != nil || at[swapSlower] != nil) {
		out.Tone = model.ToneOK
	}
	return out
}

// recent 还在跟的那段时间里（更早的不再看好了没有，也就不再标黄）
func recent(o model.ReleaseOutcome, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, o.At)
	return err == nil && now.Sub(at) <= FollowFor
}
