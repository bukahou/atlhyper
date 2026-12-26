package atlhyper_master_v2

import (
	"flag"
	"slices"
	"time"

	"AtlHyper/model_v3/apm"
	logmodel "AtlHyper/model_v3/log"
)

// oldAgents 都按旧版 Agent 放（服务统计与错误日志不带每分钟的数）：该和以前判得一样
var oldAgents = flag.Bool("old-agent", false, "情形与随机种子都按旧版 Agent 放")

// minutes Agent 报的每一分钟自己的数；newest 是最后放进来的那一格到哪一刻为止
func (w *trafficWindow) minutes(newest time.Time) []apm.MinuteStats {
	var out []apm.MinuteStats
	for back := serviceSlots - 1; back >= 0; back-- {
		s := &w.slots[(w.next-1-back+2*serviceSlots)%serviceSlots]
		if s.calls == 0 {
			continue
		}
		from := newest.Add(-time.Duration(back+1) * sceneSlot)
		keys, counts := s.latencyKeys(from)
		start := from.Truncate(time.Minute).Unix()
		if n := len(out); n > 0 && out[n-1].Start == start { // 同一分钟的前后两格
			last := &out[n-1]
			had := map[uint64]uint64{}
			for i, k := range keys {
				had[k] += counts[i]
			}
			before := w.slots[(w.next-2-back+3*serviceSlots)%serviceSlots]
			beforeKeys, beforeCounts := before.latencyKeys(from)
			for i, k := range beforeKeys {
				had[k] += beforeCounts[i]
			}
			keys, counts = keys[:0], counts[:0]
			for k := range had {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				counts = append(counts, had[k])
			}
			out[n-1] = sceneMinute(start, last.Errors+s.errors, float64(last.SumNs)/1e6+s.sumMs, keys, counts)
			continue
		}
		out = append(out, sceneMinute(start, s.errors, s.sumMs, keys, counts))
	}
	return out
}

func sceneMinute(start, errs int64, sumMs float64, keys, counts []uint64) apm.MinuteStats {
	list, err := apm.MinutesFromSums([]uint64{uint64(start / 60)}, []uint64{uint64(errs)}, []uint64{uint64(sumMs * 1e6)}, keys, counts)
	if err != nil {
		panic(err)
	}
	return list[0]
}

// latencyKeys 这一格里的请求按耗时分格，写成 Agent 那条查询的键与个数；个数加起来就是请求数
func (s *trafficSlot) latencyKeys(at time.Time) (keys, counts []uint64) {
	var seen float64
	given := uint64(0)
	for i, n := range s.latency {
		if n <= 0 {
			continue
		}
		seen += float64(n)
		upTo := min(uint64(seen+0.5), uint64(s.calls))
		if upTo == given {
			continue
		}
		key := apm.MinuteLatencyKey(at.Unix(), uint64(binLatency(i)*1e6))
		if k := len(keys); k > 0 && keys[k-1] == key {
			counts[k-1] += upTo - given
		} else {
			keys, counts = append(keys, key), append(counts, upTo-given)
		}
		given = upTo
	}
	return keys, counts
}

// logMinutes Agent 报的每一分钟自己的错误日志条数（最近 5 分钟）
func (w *sceneWorld) logMinutes(a *sceneApp) (out []logmodel.MinuteCount) {
	if w.oldAgent {
		return nil
	}
	for back := recentSlots - 1; back >= 0; back-- {
		s := &a.window.slots[(a.window.next-1-back+2*serviceSlots)%serviceSlots]
		start := w.filled.Add(-time.Duration(back+1) * sceneSlot).Truncate(time.Minute).Unix()
		switch n := len(out); {
		case s.logErrors == 0:
		case n > 0 && out[n-1].Start == start:
			out[n-1].Count += s.logErrors
		default:
			out = append(out, logmodel.MinuteCount{Start: start, Count: s.logErrors})
		}
	}
	return out
}
