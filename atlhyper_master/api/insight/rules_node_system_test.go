package insight

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model/metrics"
)

func systemView(change func(v *model.NodeMetricsView)) *model.NodeMetricsView {
	v := view("node-1", model.ToneOK, model.NodeStatusOK, 44)
	v.Levels.OOMKill, v.Levels.TimeSync, v.Levels.Conntrack = model.HardwareGood, model.HardwareGood, model.HardwareGood
	full := 3.1
	v.ConntrackUsagePct = &full
	if change != nil {
		change(&v)
	}
	return &v
}

func nodeCodes(in *model.Insight) []string {
	out := []string{in.Headline.Code}
	for _, p := range in.Detail {
		out = append(out, p.Code)
	}
	return out
}

// 进程因内存不够被终止过、对时、连接跟踪表：三样都正常，或没读到时，结论与没有这三样时一字不差
func TestNodeInsight_SystemFineSaysNothing(t *testing.T) {
	plain := view("node-1", model.ToneOK, model.NodeStatusOK, 44)
	want := asJSON(t, nodeInsight(&plain, nil, nil, testNow))
	if got := asJSON(t, nodeInsight(systemView(nil), nil, nil, testNow)); got != want {
		t.Errorf("三样都正常：\n%s\n应为\n%s", got, want)
	}
	unread := systemView(func(v *model.NodeMetricsView) {
		v.Levels.OOMKill, v.Levels.TimeSync, v.Levels.Conntrack = model.HardwareUnknown, model.HardwareUnknown, model.HardwareUnknown
		v.ConntrackUsagePct = nil
	})
	if got := asJSON(t, nodeInsight(unread, nil, nil, testNow)); got != want {
		t.Errorf("没读到：\n%s\n应为\n%s", got, want)
	}
}

// 有一样不对就说那一样。连接跟踪表快满、没在对时说的是现在，顶掉「一切正常」；进程被终止过是开机以来的累计，只在后面说一句
func TestNodeInsight_SystemTroubles(t *testing.T) {
	full := systemView(func(v *model.NodeMetricsView) {
		pct := 92.44
		v.ConntrackUsagePct, v.Levels.Conntrack = &pct, model.HardwareCrit
	})
	got := nodeInsight(full, nil, nil, testNow)
	if h := asJSON(t, got.Headline); h != `{"code":"node.conntrack","params":{"pct":92.4}}` || got.Tone != model.ToneCrit {
		t.Errorf("连接跟踪表快满：%s %s", got.Tone, h)
	}

	unsynced := systemView(func(v *model.NodeMetricsView) { v.Levels.TimeSync = model.HardwareCrit })
	got = nodeInsight(unsynced, nil, nil, testNow)
	if h := asJSON(t, got.Headline); h != `{"code":"node.clock_unsynced","params":{}}` || got.Tone != model.ToneWarn {
		t.Errorf("没在对时：%s %s", got.Tone, h)
	}

	killed := systemView(func(v *model.NodeMetricsView) {
		v.Levels.OOMKill, v.Memory.OOMKillTotal = model.HardwareCrit, 3
	})
	got = nodeInsight(killed, nil, nil, testNow)
	if got.Headline.Code != phrases.CodeNodeOK || got.Tone != model.ToneOK {
		t.Errorf("以前被终止过的不改结论：%s %s", got.Tone, got.Headline.Code)
	}
	if last := asJSON(t, got.Detail[1]); last != `{"code":"node.oom_killed","params":{"count":3}}` {
		t.Errorf("以前被终止过的：%s", last)
	}
}

// 几样一起：内存吃紧照旧先说，其余各说一句，颜色取最重的
func TestNodeInsight_SystemTroublesTogether(t *testing.T) {
	v := systemView(func(v *model.NodeMetricsView) {
		pct := 95.0
		v.Status = model.ViewStatus{Tone: model.ToneWarn, Code: model.NodeStatusMemoryTight}
		v.ConntrackUsagePct, v.Levels.Conntrack = &pct, model.HardwareCrit
		v.Levels.TimeSync = model.HardwareCrit
		v.Levels.OOMKill, v.Memory.OOMKillTotal = model.HardwareCrit, 1
		v.Unavailable = []string{metrics.SectionHardware}
	})
	got := nodeInsight(v, nil, nil, testNow)
	want := []string{phrases.CodeNodeMemoryTight, phrases.CodeNodeConntrack, phrases.CodeNodeClockUnsynced, phrases.CodeNodeOOMKilled}
	if !slices.Equal(nodeCodes(got), want) || got.Tone != model.ToneCrit {
		t.Errorf("%s %v，应为 %v", got.Tone, nodeCodes(got), want)
	}
}
