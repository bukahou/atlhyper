package platformhealth

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// dropsNow 各台此刻丢的包，平时看过 windows 段
func (l *lab) dropsNow(windows int, reasons map[string][]metrics.DropReason) {
	l.drops = &metrics.PacketDrops{CheckedAt: l.now, WindowSeconds: 600}
	for _, n := range l.nodes {
		l.drops.Nodes = append(l.drops.Nodes, metrics.NodeDrops{Node: n, Known: true, UsualWindows: windows, Reasons: reasons[n]})
	}
}

func (l *lab) expectDrops(tone model.Tone, want ...string) *model.PlatformDrops {
	l.t.Helper()
	l.expect(l.step(1)) // 丢包只作证据：什么都不开
	view := l.tracker.View("c")
	if view.Tone != model.ToneOK {
		l.t.Errorf("总的状态不看丢包：%s", view.Tone)
	}
	if view.Drops == nil {
		l.t.Fatal("没有丢包这一项")
	}
	var got []string
	for _, line := range view.Drops.Lines {
		got = append(got, PhraseText(line, time.UTC))
	}
	if view.Drops.Tone != tone || !slices.Equal(got, want) {
		l.t.Errorf("%s %q，应为 %s %q", view.Drops.Tone, got, tone, want)
	}
	return view.Drops
}

var (
	refused = metrics.DropReason{Reason: metrics.DropPolicyDenied, Protocols: []string{"TCP"}, Count: 57}
	noise   = metrics.DropReason{Reason: metrics.DropUnsupported, Protocols: []string{"ICMPv6"}, Count: 40, Usual: 42}
)

// 比平时多才点名：哪台、为什么、多少个；平时就有的只留给 AI 看，排在后面
func TestDrops_MoreThanUsual(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.dropsNow(1000, map[string][]metrics.DropReason{"node-1": {noise}, "node-2": {noise, refused}})
	got := l.expectDrops(model.ToneWarn, "node-2 开始丢包：被网络策略拒绝，最近 10 分钟 57 个，平时几乎没有")
	if len(got.Items) != 3 || got.Items[0].Node != "node-2" || got.Items[0].Reason != metrics.DropPolicyDenied || !got.Items[0].More || got.Items[1].More || got.Items[2].More {
		t.Errorf("%+v", got.Items)
	}
	l.dropsNow(1000, map[string][]metrics.DropReason{"node-1": {{Reason: "MISSED_TAIL_CALL", Raw: []string{"MISSED_TAIL_CALL"}, Count: 900, Usual: 100}}, "node-2": {refused}})
	got = l.expectDrops(model.ToneWarn, "node-2 开始丢包：被网络策略拒绝，最近 10 分钟 57 个，平时几乎没有", "node-1 丢包比平时多：别的原因，最近 10 分钟 900 个，平时多在 100 个以内")
	if got.Lines[1].Params["raw"] != "MISSED_TAIL_CALL" {
		t.Errorf("原来的代码放在悬停里：%+v", got.Lines[1].Params)
	}
	// 旧版 Agent 直接给来源自己的写法
	l.dropsNow(1000, map[string][]metrics.DropReason{"node-1": {{Reason: "DROP_EP_NOT_READY", Count: 900}}, "node-2": {}})
	got = l.expectDrops(model.ToneWarn, "node-1 开始丢包：别的原因，最近 10 分钟 900 个，平时几乎没有")
	if got.Lines[0].Params["raw"] != "DROP_EP_NOT_READY" {
		t.Errorf("%+v", got.Lines[0].Params)
	}
}

// 平时就有的、没多出几倍的、一共没几个的：和平时差不多
func TestDrops_Usual(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	for name, reason := range map[string]metrics.DropReason{"平时就有": noise, "多了一倍": {Reason: "X", Count: 84, Usual: 42}, "没几个": {Reason: "X", Count: 19}} {
		l.dropsNow(1000, map[string][]metrics.DropReason{"node-2": {reason}})
		t.Log(name)
		l.expectDrops(model.ToneOK, "各台丢的包和平时差不多")
	}
}

// 说不准的照实说：刚开始采、有一台没抓到、数据断了。都不点名
func TestDrops_NotKnown(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.dropsNow(12, map[string][]metrics.DropReason{"node-2": {refused}})
	got := l.expectDrops(model.ToneUnknown, "刚开始采集，还不知道平时丢多少")
	if len(got.Items) != 1 || got.Items[0].Usual != nil {
		t.Errorf("平时多少还不知道时不给数：%+v", got.Items)
	}
	l.dropsNow(1000, nil)
	l.drops.Nodes[1].Known = false
	l.expectDrops(model.ToneUnknown, "node-2 没有丢包的数据；别的和平时差不多")
	l.drops.Nodes = l.drops.Nodes[:1]
	l.expectDrops(model.ToneUnknown, "node-2 没有丢包的数据；别的和平时差不多")
	l.dropsNow(1000, map[string][]metrics.DropReason{"node-2": {refused}})
	l.drops.CheckedAt = l.now.Add(-10 * time.Minute)
	l.expectDrops(model.ToneUnknown, "没有新的丢包数据")
	l.dropsNow(1000, nil)
	l.drops.Nodes[0].Known, l.drops.Nodes[1].Known = false, false
	l.expectDrops(model.ToneUnknown, "没有新的丢包数据")

	l.now = l.now.Add(10 * time.Minute) // Agent 停了
	if d := l.tracker.View("c").Drops; d == nil || d.Tone != model.ToneUnknown || len(d.Items) != 0 {
		t.Errorf("%+v", d)
	}
}

// 没有采集（旧版 Agent、网络插件不是 Cilium、采集器没抓）：整项没有，四行照旧
func TestDrops_NotCollected(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	for _, l.drops = range []*metrics.PacketDrops{nil, {CheckedAt: l.now, Nodes: []metrics.NodeDrops{}}} {
		l.expect(l.step(1))
		if view := l.tracker.View("c"); view.Drops != nil || view.Tone != model.ToneOK || len(view.Rows) != 4 {
			t.Errorf("%+v", view)
		}
	}
	bare := l.snapshot()
	bare.OTel = nil
	l.tracker.Observe("c", bare, nil, l.now)
	if d := l.tracker.View("c").Drops; d != nil {
		t.Errorf("%+v", d)
	}
}
