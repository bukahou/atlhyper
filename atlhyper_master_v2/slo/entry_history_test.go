package slo

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/model_v3/history"
	slomodel "AtlHyper/model_v3/slo"
)

const testDay = 24 * time.Hour

var historyTo = time.Date(2026, 10, 1, 5, 0, 0, 0, time.UTC)

// visits 一个后端一小时收到的请求：都是 40 毫秒上下
func visits(backend string, requests, errors int64, hosts ...string) history.SiteHour {
	return history.SiteHour{Backend: backend, Hosts: hosts, Requests: requests, Errors: errors, ClientErrors: 1,
		Latency: &history.SiteLatency{Bounds: []float64{25, 50, 100}, Counts: []uint64{0, uint64(requests), 0, 0}}}
}

// hoursOf 从 from 到 to 每小时一份
func hoursOf(from, to time.Time, sites func(at time.Time) []history.SiteHour) (out []EntryCell) {
	for at := from; at.Before(to); at = at.Add(time.Hour) {
		out = append(out, EntryCell{At: at.Unix(), Hours: 1, Sites: sites(at)})
	}
	return out
}

func steady(sites ...history.SiteHour) func(time.Time) []history.SiteHour {
	return func(time.Time) []history.SiteHour { return sites }
}

// 一档窗口里的个数是各小时加起来的；每天一格，各格相加等于整档的
func TestEntryHistory_Window(t *testing.T) {
	h := NewEntryHistory(historyTo, hoursOf(historyTo.Add(-70*testDay), historyTo, steady(visits("shop/web", 100, 2, "www.example.com"))), nil)
	for window, days := range map[string]int64{"30d": 30, "90d": 70} {
		w := h.Window(window, Entry{Host: "www.example.com", Backends: []string{"shop/web"}})
		if len(w.Current) != 1 {
			t.Fatalf("%s：%+v", window, w.Current)
		}
		c := w.Current[0]
		if c.ServiceKey != "shop/web" || c.TotalRequests != days*2400 || c.TotalErrors != days*48 || c.SuccessRate != 98 || c.ErrorRate != 2 {
			t.Errorf("%s：%+v", window, c)
		}
		if c.P95Ms < 25 || c.P95Ms > 50 {
			t.Errorf("%s 的 P95 %v 不在那一格里", window, c.P95Ms)
		}
		if c.RPS < 0.0277 || c.RPS > 0.0279 {
			t.Errorf("%s 每秒 %v，应按有数的那几天平均（100 ÷ 3600）", window, c.RPS)
		}
		codes := map[string]int64{}
		for _, s := range c.StatusCodes {
			codes[s.Code] = s.Count
		}
		if codes["5xx"] != days*48 || codes["4xx"] != days*24 || codes[slomodel.StatusClassRest] != days*2328 {
			t.Errorf("%s 的状态码：%v", window, codes)
		}
		var requests, errors, client int64
		for _, p := range w.History {
			requests, errors, client = requests+p.TotalRequests, errors+p.TotalErrors, client+p.ClientErrors
			if !p.Timestamp.Equal(p.Timestamp.Truncate(testDay)) {
				t.Fatalf("%s 的格子不从 0 点起：%v", window, p.Timestamp)
			}
		}
		if requests != c.TotalRequests || errors != c.TotalErrors || client != days*24 {
			t.Errorf("%s 各格相加 %d / %d / %d，整档 %d / %d", window, requests, errors, client, c.TotalRequests, c.TotalErrors)
		}
		if cov := w.Coverage; cov == nil || cov.Held != time.Duration(days)*testDay || !cov.LastAt.Equal(historyTo) || !cov.FirstAt.Equal(historyTo.Add(-time.Duration(days)*testDay)) {
			t.Errorf("%s 有数的多久：%+v", window, cov)
		}
	}
}

// 上一段不够长时不给；够长才给
func TestEntryHistory_Previous(t *testing.T) {
	sites := steady(visits("shop/web", 10, 0, "www.example.com"))
	for days, want := range map[int]int{45: 0, 61: 1} {
		h := NewEntryHistory(historyTo, hoursOf(historyTo.Add(-time.Duration(days)*testDay), historyTo, sites), nil)
		prev := h.Window("30d", Entry{Host: "www.example.com", Backends: []string{"shop/web"}}).Previous
		if len(prev) != want || (want == 1 && prev[0].TotalRequests != 7200) {
			t.Errorf("存了 %d 天，30 天档的上一段 %+v", days, prev)
		}
	}
	hoursFrom, daysFrom := EntryHistoryRange(historyTo)
	hours := hoursOf(hoursFrom, historyTo, sites)
	days := func(n int) (out []EntryCell) {
		for i := range n {
			out = append(out, EntryCell{At: hoursFrom.Add(-time.Duration(i+1) * testDay).Unix(), Hours: 24, Sites: []history.SiteHour{visits("shop/web", 240, 24, "www.example.com")}})
		}
		return out
	}
	if n := int(hoursFrom.Sub(daysFrom) / testDay); n != 90 {
		t.Fatalf("按天的要往前读 %d 天，应为 90", n)
	}
	if prev := NewEntryHistory(historyTo, hours, days(90)).Window("90d", Entry{Host: "www.example.com", Backends: []string{"shop/web"}}).Previous; len(prev) != 1 || prev[0].TotalRequests != 21600 || prev[0].SuccessRate != 90 {
		t.Errorf("90 天档的上一段由按天的合：%+v", prev)
	}
	if prev := NewEntryHistory(historyTo, hours, days(40)).Window("90d", Entry{Host: "www.example.com", Backends: []string{"shop/web"}}).Previous; len(prev) != 0 {
		t.Errorf("上一段只有 40 天，不给：%+v", prev)
	}
}

// 中间断过的：有数的只算实际有的几天，没有数的日子不出格
func TestEntryHistory_Gap(t *testing.T) {
	gapFrom, gapTo := historyTo.Truncate(testDay).Add(-10*testDay), historyTo.Truncate(testDay).Add(-5*testDay)
	cells := slices.DeleteFunc(hoursOf(historyTo.Add(-30*testDay), historyTo, steady(visits("shop/web", 10, 0))), func(c EntryCell) bool {
		return c.At >= gapFrom.Unix() && c.At < gapTo.Unix()
	})
	h := NewEntryHistory(historyTo, cells, nil)
	w := h.Window("30d", Entry{Host: "shop/web", Backends: []string{"shop/web"}})
	if w.Coverage.Held != 25*testDay {
		t.Errorf("有数的 %v，应为 25 天", w.Coverage.Held)
	}
	for _, p := range w.History {
		if !p.Timestamp.Before(gapFrom) && p.Timestamp.Before(gapTo) {
			t.Errorf("没有数的 %v 也出了格", p.Timestamp)
		}
	}
	if h.HasDay(gapFrom) || !h.HasDay(gapTo) || h.HasDay(historyTo.Add(-40*testDay).Truncate(testDay)) {
		t.Error("哪天有数说错了")
	}
}

// 换过后端的域名：换之前的算当时的后端；原来的后端后来给了别的域名，那一段不算进来，反过来也一样
func TestEntryHistory_MovedHost(t *testing.T) {
	moved := historyTo.Add(-10 * testDay)
	h := NewEntryHistory(historyTo, hoursOf(historyTo.Add(-30*testDay), historyTo, func(at time.Time) []history.SiteHour {
		if at.Before(moved) {
			return []history.SiteHour{visits("shop/old", 100, 10, "www.example.com"), visits("shop/bare", 1, 0)}
		}
		return []history.SiteHour{visits("shop/new", 100, 0, "www.example.com"), visits("shop/old", 7, 7, "api.example.com"), visits("shop/bare", 1, 0)}
	}), nil)
	w := h.Window("30d", Entry{Host: "www.example.com", Backends: []string{"shop/new"}})
	got := map[string]slomodel.IngressSLO{}
	for _, c := range w.Current {
		got[c.ServiceKey] = c
	}
	if c := got["shop/new"]; c.TotalRequests != 30*2400 || c.TotalErrors != 20*240 || c.DisplayName != "www.example.com" {
		t.Errorf("换过后端的域名应是两个后端各算各的那一段：%+v", c)
	}
	if _, had := got["shop/old"]; had {
		t.Error("原来的后端不再单列，也不把它后来的请求算进来")
	}
	if c, had := got["shop/bare"]; !had || c.MatchesHost("www.example.com") {
		t.Errorf("没有域名转到、也不是这个域名的后端要留着（页面写几个归不到域名），不写成这个域名的：%+v", c)
	}
	if c := h.Window("30d", Entry{Host: "api.example.com", Backends: []string{"shop/old"}}).Current; len(c) != 2 || c[1].ServiceKey != "shop/old" || c[1].TotalRequests != 10*168 {
		t.Errorf("接手旧后端的域名只算自己的那一段：%+v", c)
	}
	var requests int64
	for _, p := range w.History {
		if p.ServiceKey == "shop/new" {
			requests += p.TotalRequests
		}
	}
	if requests != 30*2400 {
		t.Errorf("各格里归到现在的后端 %d 个，应为 %d", requests, 30*2400)
	}
}

// 几个后端分路径的域名换掉一个：之前的归到后来才出现的那个，一直在的不受影响
func TestEntryHistory_MovedOneOfTwo(t *testing.T) {
	moved := historyTo.Add(-10 * testDay)
	h := NewEntryHistory(historyTo, hoursOf(historyTo.Add(-30*testDay), historyTo, func(at time.Time) []history.SiteHour {
		one := "shop/pay"
		if !at.Before(moved) {
			one = "shop/pay-v2"
		}
		return []history.SiteHour{visits("shop/api", 50, 0, "www.example.com"), visits(one, 10, 1, "www.example.com")}
	}), nil)
	got := map[string]int64{}
	for _, c := range h.Window("30d", Entry{Host: "www.example.com", Backends: []string{"shop/api", "shop/pay-v2"}}).Current {
		got[c.ServiceKey] = c.TotalRequests
	}
	if len(got) != 2 || got["shop/api"] != 30*1200 || got["shop/pay-v2"] != 30*240 {
		t.Errorf("%v", got)
	}
}

// 那时候没有域名转到它（没有记下域名）的按现在的路由认；域名换到这个后端之前别的域名的请求不算
func TestEntryHistory_HostRules(t *testing.T) {
	h := NewEntryHistory(historyTo, hoursOf(historyTo.Add(-30*testDay), historyTo, steady(visits("shop/web", 10, 0), visits("shop/other", 5, 0, "other.example.com"))), nil)
	if c := h.Window("30d", Entry{Host: "www.example.com", Backends: []string{"shop/web"}}).Current; len(c) != 1 || c[0].TotalRequests != 7200 {
		t.Errorf("没有记下域名的按现在的路由认：%+v", c)
	}
	if c := h.Window("30d", Entry{Host: "www.example.com", Backends: []string{"shop/other"}}).Current; slices.ContainsFunc(c, func(i slomodel.IngressSLO) bool { return i.ServiceKey == "shop/other" }) {
		t.Errorf("它这段时间只转别的域名，不算进来：%+v", c)
	}
}

// 预算曲线要的格子：长的一天一格，往前够得到看的那一段再加一个目标窗口；7 天以内的最近几天 6 小时一格
func TestEntryHistory_Curve(t *testing.T) {
	hoursFrom, daysFrom := EntryHistoryRange(historyTo)
	days := []EntryCell{{At: daysFrom.Unix(), Hours: 24, Sites: []history.SiteHour{visits("shop/web", 240, 0, "www.example.com")}}}
	h := NewEntryHistory(historyTo, hoursOf(hoursFrom, historyTo, steady(visits("shop/web", 10, 1, "www.example.com"))), days)
	long := h.Curve(Entry{Host: "www.example.com", Backends: []string{"shop/web"}}, "90d")
	if len(long) != 92 || !long[0].Timestamp.Equal(daysFrom) || long[1].TotalRequests != 240 || long[91].TotalRequests != 50 {
		t.Fatalf("一天一格：%d 格，头 %+v 尾 %+v", len(long), long[0], long[len(long)-1])
	}
	if p := long[91]; p.Availability != 90 || p.RPS < 0.0027 || p.RPS > 0.0028 {
		t.Errorf("今天只过了 5 个小时，每秒按 5 个小时平均：%+v", p)
	}
	short := h.Curve(Entry{Host: "www.example.com", Backends: []string{"shop/web"}}, "7d")
	var total int64
	for i, p := range short {
		total += p.TotalRequests
		if i > 0 && !p.Timestamp.After(short[i-1].Timestamp) {
			t.Fatalf("没有按时间排，或一段算了两遍：%v", p.Timestamp)
		}
	}
	last, before := short[len(short)-1].Timestamp, short[len(short)-2].Timestamp
	if last.Sub(before) != 6*time.Hour || total != 240+int64(historyTo.Sub(hoursFrom)/time.Hour)*10 {
		t.Errorf("最近几天 6 小时一格、一段只算一遍：%v %v，一共 %d", before, last, total)
	}
	if from := historyTo.Add(-7 * testDay); !slices.ContainsFunc(short, func(p slomodel.SLOHistoryPoint) bool {
		return p.Timestamp.Before(from) && from.Sub(p.Timestamp) < 6*time.Hour
	}) {
		t.Error("7 天的开头也要按 6 小时一格")
	}
}

// 同一个域名的几个后端各占一行时（没有路由映射）：别的行里的后端不当成换掉的，不算两遍
func TestEntryHistory_Elsewhere(t *testing.T) {
	h := NewEntryHistory(historyTo, hoursOf(historyTo.Add(-30*testDay), historyTo, steady(visits("shop/a", 10, 0, "www.example.com"), visits("shop/b", 5, 0, "www.example.com"))), nil)
	c := h.Window("30d", Entry{Host: "www.example.com", Backends: []string{"shop/a"}, Elsewhere: []string{"shop/b"}}).Current
	if len(c) != 1 || c[0].TotalRequests != 7200 {
		t.Errorf("%+v", c)
	}
}
