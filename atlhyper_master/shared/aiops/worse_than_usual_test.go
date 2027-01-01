package aiops

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// 几个数写成话：数照实给，只有一边可比时只写那一边；存库再读回不变
func TestWorseThanUsual_Words(t *testing.T) {
	num := func(v float64) *float64 { return &v }
	since := time.Date(2026, 12, 20, 2, 5, 0, 0, time.UTC)
	for _, c := range []struct {
		usual WorseThanUsual
		want  string
	}{
		{WorseThanUsual{Unit: UsualMs, Now: num(480.4), SameTime: num(240), Days: 7, Earlier: num(8.25)}, "P95 480 毫秒，平时：前 7 天这个时候最高 240 毫秒，变差之前的几小时 8.2 毫秒"},
		{WorseThanUsual{Unit: UsualPercent, Now: num(3), SameTime: num(0.234), Days: 6}, "错误率 3%，平时：前 6 天这个时候最高 0.23%"},
		{WorseThanUsual{Unit: UsualPerMinute, Now: num(0), SameTime: num(75), Days: 7, Earlier: num(90)}, "每分钟请求数 0 个，平时：前 7 天这个时候至少 75 个，变差之前的几小时 90 个"},
		{WorseThanUsual{Unit: UsualPer5Min, Now: num(300), Earlier: num(1)}, "5 分钟的错误日志 300 条，平时：变差之前的几小时 1 条"},
		{WorseThanUsual{Unit: UsualMs}, "P95比平时差"},
	} {
		if got := c.usual.Words(); got != c.want {
			t.Errorf("写成「%s」，应是「%s」", got, c.want)
		}
	}
	u := &WorseThanUsual{Unit: UsualMs, Now: num(480), SameTime: num(240), Days: 7, Since: since}
	accepted := &WorseThanUsual{Unit: UsualMs, Now: num(900), Accepted: num(300)}
	quiet := &WorseThanUsual{Unit: UsualPerMinute, Now: num(0), SameTime: num(75), Earlier: num(90)}
	failing := &WorseThanUsual{Unit: UsualPercent, Now: num(12), SameTime: num(0.3), Earlier: num(0.2), Operation: &WorseOperation{Name: "GET /cart", SharePercent: 8, Now: 41, Usual: num(0.1)}}
	fresh := &WorseThanUsual{Unit: UsualMs, Now: num(900), Operation: &WorseOperation{Name: "GET /new", Now: 1400}}
	c := wording.Of(wording.Chinese)
	for _, x := range []struct{ got, want string }{
		{u.BriefIn(c), "P95 480 毫秒，平时最多 240 毫秒"},
		{accepted.BriefIn(c), "P95 900 毫秒，认作新的平时的是 300 毫秒"},
		{quiet.BriefIn(c), "一个请求都没有，平时每分钟至少 75 个"},
		{failing.BriefIn(c), "12% 的请求失败，平时最多 0.3%"},
		{failing.OperationIn(c), "主要是接口 GET /cart：现在 41%，平时 0.1%"},
		{fresh.OperationIn(c), "主要是接口 GET /new：现在 1.4 秒，以前没见过这个接口"},
		{(&WorseThanUsual{Unit: UsualMs, Now: num(900), Operation: &WorseOperation{Name: "GET /new", Now: 1400, Seldom: 3}}).OperationIn(c), "主要是接口 GET /new：现在 1.4 秒，平时很少用，之前只来过 3 次"},
		{fresh.BriefIn(c), "P95 900 毫秒"},
		{u.OperationIn(c), ""},
		{u.UsualIn(c), "前 7 天这个时候最高 240 毫秒"},
		{accepted.UsualIn(c), ""},
	} {
		if x.got != x.want {
			t.Errorf("写成「%s」，应是「%s」", x.got, x.want)
		}
	}
	back := ParseWorseThanUsual(u.JSON())
	if back == nil || *back.Now != 480 || back.Earlier != nil || !back.Since.Equal(since) {
		t.Errorf("读回：%+v", back)
	}
	if (*WorseThanUsual)(nil).JSON() != "" || ParseWorseThanUsual("") != nil || ParseWorseThanUsual("{") != nil {
		t.Error("没有的、坏的应是空")
	}
}

// 慢的只是一个接口：哪几个数都说是它的，不能让人当成整个服务的；重启后还没读到现在的数时也说得出是哪个接口
func TestWorseThanUsual_OnlyOneOperation(t *testing.T) {
	num := func(v float64) *float64 { return &v }
	login := func(now *float64, share float64) *WorseThanUsual {
		return &WorseThanUsual{Unit: UsualMs, Now: now, SameTime: num(1700), Days: 7, Earlier: num(1640), OnlyOperation: true,
			Operation: &WorseOperation{Name: "POST /login", SharePercent: share, Now: 3600, Usual: num(1700)}}
	}
	u := login(num(3600), 4.2)
	accepted := login(num(9000), 4)
	accepted.Accepted = num(3600)
	for lang, want := range map[wording.Language][]string{
		wording.Chinese: {"接口 POST /login（占请求的 4%）的 P95 3.6 秒，平时最多 1.7 秒", "整个服务的 P95 看不出变慢",
			"接口 POST /login（占请求的 4%）的 P95 3600 毫秒，平时：前 7 天这个时候最高 1700 毫秒，变差之前的几小时 1640 毫秒", "接口 POST /login（占请求的 4%）的 P95 3600 毫秒",
			"接口 POST /login（占请求的 0.3%）的 P95比平时差", "接口 POST /login（占请求的 4%）的 P95 9 秒，认作新的平时的是 3.6 秒"},
		wording.Japanese: {"エンドポイント POST /login（リクエストの 4%）の P95 3.6 秒、普段は最大 1.7 秒", "サービス全体の P95 には表れていません",
			"エンドポイント POST /login（リクエストの 4%）の P95 3600 ms。普段：過去 7 日のこの時間帯は最大 1700 ms、悪化する前の数時間は 1640 ms", "エンドポイント POST /login（リクエストの 4%）の P95 3600 ms",
			"エンドポイント POST /login（リクエストの 0.3%）の P95 が普段より悪い状態です", "エンドポイント POST /login（リクエストの 4%）の P95 9 秒、新しい普段として登録された値は 3.6 秒"},
		wording.English: {"P95 3.6 s on endpoint POST /login (4% of requests), usually at most 1.7 s", "the P95 of the whole service does not show it",
			"P95 3600 ms on endpoint POST /login (4% of requests); usually at most 1700 ms at this time over the last 7 days, 1640 ms in the hours before it got worse", "P95 3600 ms on endpoint POST /login (4% of requests)",
			"P95 latency on endpoint POST /login (0.3% of requests) is worse than usual", ""},
	} {
		c := wording.Of(lang)
		for i, got := range []string{u.BriefIn(c), u.OperationIn(c), u.WordsIn(c), u.LevelIn(c), login(nil, 0.26).WordsIn(c), accepted.BriefIn(c)} {
			if want[i] != "" && got != want[i] {
				t.Errorf("%s 第 %d 句「%s」，应是「%s」", lang, i, got, want[i])
			}
		}
	}
	if u.Alone() != "POST /login" || (*WorseThanUsual)(nil).Alone() != "" || (&WorseThanUsual{Operation: u.Operation}).Alone() != "" {
		t.Error("哪一个接口单独慢")
	}
}

// 先是一个接口慢、后来整个服务也慢了：两回事，几个数不拿来比哪个更重，页面也不把接口的数当成整个服务的
func TestHappened_OneOperationThenWholeService(t *testing.T) {
	num := func(v float64) *float64 { return &v }
	happened := func(u WorseThanUsual) *Happened {
		return &Happened{Problem: &IncidentProblem{Signal: SignalAPMLatency, Usual: &u}}
	}
	one := happened(WorseThanUsual{Unit: UsualMs, Now: num(9000), SameTime: num(1700), OnlyOperation: true, Operation: &WorseOperation{Name: "POST /login", SharePercent: 4, Now: 9000, Usual: num(1700)}})
	whole := happened(WorseThanUsual{Unit: UsualMs, Now: num(800), SameTime: num(120)})
	if w := WhatOf(one); !w.OnlyOperation || w.Operation == nil || w.Kind != WhatSlow {
		t.Errorf("只有一个接口慢：%+v", w)
	}
	if WhatOf(whole).OnlyOperation {
		t.Error("整个服务慢")
	}
	r := HappenedRecord{}.Changed(one).Changed(whole)
	if r.Latest != whole || r.Worst != whole {
		t.Errorf("换成了整个服务：%+v", r)
	}
	// 没有新的变化、只是一轮轮看着：跟着换成整个服务的，也不把先前单独慢的那个接口沿用成「主要是它」
	next, changed := (HappenedRecord{Latest: one, Worst: one}).Seen(whole)
	if !changed || next.Latest.Problem.Usual.OnlyOperation || next.Latest.Problem.Usual.Operation != nil || next.Worst.Problem.Usual.OnlyOperation {
		t.Errorf("看着看着整个服务也慢了：%+v", next.Latest.Problem.Usual)
	}
	// 整个服务好了、那个接口还慢着：现在说接口，最重的还是整个服务慢的那时候
	next, changed = next.Seen(one)
	if !changed || !next.Latest.Problem.Usual.OnlyOperation || next.Worst.Problem.Usual.OnlyOperation {
		t.Errorf("只剩那个接口：现在 %+v，最重 %+v", next.Latest.Problem.Usual, next.Worst.Problem.Usual)
	}
}

// 认的时候看到的是一个接口：现在成了整个服务慢（或换了接口）的不能替他认
func TestSeenAll_OneOperation(t *testing.T) {
	item := func(name string) NewUsualItem {
		u := WorseThanUsual{Unit: UsualMs}
		if name != "" {
			u.OnlyOperation, u.Operation = true, &WorseOperation{Name: name}
		}
		return NewUsualItem{EntityKey: "shop/service/cart", Metric: MetricSustainedLatency, Usual: u}
	}
	seen := []NewUsualKey{{EntityKey: "shop/service/cart", Metric: MetricSustainedLatency, Operation: "POST /login"}}
	if !SeenAll([]NewUsualItem{item("POST /login")}, seen) {
		t.Error("就是看到的那一个")
	}
	if SeenAll([]NewUsualItem{item("")}, seen) || SeenAll([]NewUsualItem{item("POST /login"), item("GET /export")}, seen) {
		t.Error("没看到过的不能替他认")
	}
}
