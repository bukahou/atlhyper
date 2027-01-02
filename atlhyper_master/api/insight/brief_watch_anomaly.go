package insight

import (
	"math"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// nodeConditions 节点自己报告的状态：信号名 → K8s 的写法
var nodeConditions = map[string]string{"memory_pressure": "MemoryPressure", "disk_pressure": "DiskPressure", "pid_pressure": "PIDPressure"}

// notedAnomaly 一个和平时不太一样的对象，与说得出来的那一项
type notedAnomaly struct {
	entity *aiops.EntityRisk
	note   model.Phrase
}

// anomalyNotes 和平时不太一样、说得出是哪一项的对象；more = 风险那边只给了前几个，没给出来的还有几个。
// 上面那句「其中几处不太一样」与下面的清单都用这一份，两边的数才对得上
func anomalyNotes(risk *aiops.ClusterRisk) (notes []notedAnomaly, more int) {
	for _, a := range risk.Anomalies {
		if note, ok := anomalyNote(a.Signals); ok {
			notes = append(notes, notedAnomaly{entity: a, note: note})
		}
	}
	return notes, max(0, risk.AnomalyCount-len(risk.Anomalies))
}

// anomalyNote 哪一项和平时不太一样：分数最高的、说得出来的那一项。警告日志多了不是出错，别的都说不出来时才写它。
// 都说不出是哪一项的 ok 为假，不列：看的人不知道该看什么
func anomalyNote(signals []aiops.RiskSignal) (note model.Phrase, ok bool) {
	var warnings *aiops.RiskSignal
	for i := range signals {
		if incident.SignalOf(signals[i].Metric) == aiops.SignalLogWarnings {
			warnings = &signals[i]
			continue
		}
		if note, ok = signalNote(&signals[i]); ok {
			return note, true
		}
	}
	if warnings != nil {
		return signalNote(warnings)
	}
	return model.Phrase{}, false
}

// signalNote 运行时与节点的几项写出是哪一项、现在多少、平时多少：「运行时异常」「资源使用异常」看不出该看什么
func signalNote(s *aiops.RiskSignal) (model.Phrase, bool) {
	count := func(v float64) int { return int(math.Round(v)) }
	switch s.Metric {
	case aiops.MetricRuntimeGoroutines:
		return model.NewPhrase(phrases.CodeWatchGoroutines, map[string]any{"now": count(s.Value), "usual": count(s.Normal)}), true
	case aiops.MetricRuntimeHeapBytes:
		return model.NewPhrase(phrases.CodeWatchHeap, map[string]any{"nowBytes": s.Value, "usualBytes": s.Normal}), true
	case aiops.MetricDBPoolSaturated:
		return model.NewPhrase(phrases.CodeWatchPool, map[string]any{"count": count(s.Value)}), true
	}
	if condition := nodeConditions[s.Metric]; condition != "" {
		return model.NewPhrase(phrases.CodeWatchNodeCondition, map[string]any{"condition": condition}), true
	}
	switch signal := incident.SignalOf(s.Metric); signal {
	case aiops.SignalResource:
		return nodeUsageNote(s)
	case aiops.SignalOther:
		return model.Phrase{}, false
	default:
		return model.NewPhrase(phrases.CodeWatchAnomaly, map[string]any{"signal": signal}), true
	}
}

// nodeUsageNote 节点的 CPU、内存、磁盘用量与等它们的时间（都是百分数）。比平时低的不写：是闲下来了。
// 平时的水平还没学出来、只因为过了固定的那条线算异常的，引擎把那条线写在 Normal 里：不说成「平时」
func nodeUsageNote(s *aiops.RiskSignal) (model.Phrase, bool) {
	now, usual := roundTenth(s.Value), roundTenth(s.Normal)
	params := map[string]any{"nodeMetric": s.Metric, "nowPct": now}
	if limit, fixed := aiops.AbsoluteThreshold(s.Metric); fixed && s.Normal == limit {
		return model.NewPhrase(phrases.CodeWatchNodeUsageHigh, params), true
	}
	params["usualPct"] = usual
	return model.NewPhrase(phrases.CodeWatchNodeUsage, params), now > usual
}

func roundTenth(v float64) float64 { return math.Round(v*10) / 10 }
