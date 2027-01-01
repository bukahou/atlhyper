package hourstats

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
)

func serviceHistory(t testing.TB, s *Service, name string, scope apm.ServiceScope, from, to time.Time) *model.ServiceHistory {
	t.Helper()
	got, err := s.ServiceHistory(context.Background(), "c1", name, scope, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// spansOf 造的数据里这个服务收到的请求
func (w *world) spansOf(name string, scope apm.ServiceScope, from, to time.Time) (out []fakeSpan) {
	for _, f := range w.spans {
		if !f.client && f.service == name && scope.Matches(f.ns, f.env) && !f.at.Before(from) && f.at.Before(to) {
			out = append(out, f)
		}
	}
	return out
}

// 每一天与把那天的请求逐个算的一样，也与同一天走现查那条路（由各小时合）给的一样；整段的分位数由分布相加得出
func TestServiceHistory_SameAsLive(t *testing.T) {
	w := newWorld(testNow.Add(-16*day), testNow, 24)
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	w.take()
	prod := "prod"
	for name, scope := range map[string]apm.ServiceScope{"一个环境": {Namespace: "shop", Env: &prod}, "全部环境合在一起": {Namespace: "shop"}, "同名的都算": {}} {
		got := serviceHistory(t, s, "checkout", scope, testNow.Add(-15*day-time.Hour), testNow)
		if len(w.take()) > 0 {
			t.Error("⛔ 存着的不向 Station 问")
		}
		if got == nil || got.Source != model.HistoryStored || got.StepSeconds != 86400 || len(got.Points) != 16 || got.DataFrom == nil || !got.DataFrom.Equal(testNow.Add(-16*day).Truncate(time.Hour)) {
			t.Fatalf("%s：%+v", name, got)
		}
		var all []fakeSpan
		for i, p := range got.Points {
			at := date(12, 5+i)
			covered := 24.0
			end := at.Add(day)
			if p.Hours > 0 { // 今天的只到最近一个备好的小时
				covered, end = float64(p.Hours), at.Add(time.Duration(p.Hours)*time.Hour)
			}
			if (p.Hours > 0) != (i == 15) {
				t.Errorf("%s %s 只有 %d 小时", name, p.Timestamp, p.Hours)
			}
			spans := w.spansOf("checkout", scope, at, end)
			all = append(all, spans...)
			checkServiceStats(t, name+" "+at.Format(time.DateOnly), p.ServiceRequestStats, spans)
			if !p.Timestamp.Equal(at) || math.Abs(p.RPS-float64(len(spans))/(covered*3600)) > 1e-4 {
				t.Errorf("%s 第 %d 点 %s 每秒 %v 个", name, i, p.Timestamp, p.RPS)
			}
			if one := scope.Env != nil; one != (p.PerHour != nil) || one != (p.SlowestHour != nil) {
				t.Errorf("%s：几个环境合在一起的说不出最忙、最慢的一小时：%+v", name, p)
			}
		}
		checkServiceStats(t, name+" 整段", got.Total, all)

		// 同一天走现查那条路
		live := ask[apm.ServiceTimeSeries](t, s, command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: "checkout", Namespace: scope.Namespace, Env: scope.Env, StepSeconds: 86400,
			TimeWindow: command.TimeWindow{StartTime: date(12, 10).Format(time.RFC3339), EndTime: date(12, 11).Format(time.RFC3339)}})
		stored := got.Points[5]
		if len(live.Points) != 1 {
			t.Fatalf("%s 现查给了 %d 点", name, len(live.Points))
		}
		if p := live.Points[0]; p.RPS != stored.RPS || p.ErrorCount != stored.ErrorCount || p.SuccessRate != *stored.SuccessRate || p.AvgMs != *stored.AvgMs || p.P50Ms != *stored.P50Ms || p.P95Ms != *stored.P95Ms || p.P99Ms != *stored.P99Ms {
			t.Errorf("%s 同一天：现查 %+v，存着的 %+v", name, p, stored.ServiceRequestStats)
		}
		w.take()
	}
}

func checkServiceStats(t *testing.T, what string, got model.ServiceRequestStats, spans []fakeSpan) {
	t.Helper()
	var failed int64
	for _, f := range spans {
		if f.failed {
			failed++
		}
	}
	if got.Requests != int64(len(spans)) || got.ErrorCount != failed {
		t.Errorf("%s：%d 个请求 %d 个失败，应为 %d、%d", what, got.Requests, got.ErrorCount, len(spans), failed)
	}
	if got.P50Ms == nil || got.P95Ms == nil || got.P99Ms == nil || got.SuccessRate == nil || got.AvgMs == nil {
		t.Fatalf("%s：有请求却没有延迟 %+v", what, got)
	}
	checkQuantile(t, what+" P95", *got.P95Ms, spans, 0.95)
	checkQuantile(t, what+" P50", *got.P50Ms, spans, 0.5)
}

// serviceOn 直接存一天里的几个服务
func serviceOn(t testing.TB, s *Service, at time.Time, hours int, services ...history.ServiceDay) {
	t.Helper()
	saveDay(t, s, apm.HourPartServices, at, hours, history.DayStats{Services: services})
}

func oneDay(at time.Time, name, env string, requests int) history.ServiceDay {
	spans := make([]fakeSpan, requests)
	for i := range spans {
		spans[i] = fakeSpan{durNs: 5e6, failed: i == 0}
	}
	return history.ServiceDay{HourService: apm.HourService{Hour: at.Unix(), Name: name, Namespace: "shop", Environment: env, RequestStats: statsOf(spans)},
		FewestRequests: 1, MostRequests: 7, SlowestHour: at.Add(3 * time.Hour).Unix(), SlowestP95Ms: 5.5, SlowestRequests: 6}
}

// 集群有数、它没有的那天是 0 个请求、不给延迟；第一次出现之前不出点；集群也没有数的那天不出点
func TestServiceHistory_QuietDays(t *testing.T) {
	s := newService(t, openDB(t), &world{}, testNow)
	at := func(d int) time.Time { return testNow.Truncate(day).Add(-time.Duration(d) * day) }
	serviceOn(t, s, at(200), 24, oneDay(at(200), "other", "", 3))
	serviceOn(t, s, at(199), 24, oneDay(at(199), "checkout", "prod", 10), oneDay(at(199), "checkout", "dev", 4))
	serviceOn(t, s, at(198), 24, oneDay(at(198), "other", "", 3))
	// 197 天前集群没有数
	serviceOn(t, s, at(196), 6, oneDay(at(196), "checkout", "prod", 20))
	serviceOn(t, s, at(195), 24)

	got := serviceHistory(t, s, "checkout", apm.ServiceScope{}, at(201), at(190))
	var days []string
	for _, p := range got.Points {
		days = append(days, p.Timestamp.Format("01-02"))
	}
	if len(got.Points) != 4 || !got.Points[0].Timestamp.Equal(at(199)) || !got.Points[1].Timestamp.Equal(at(198)) || !got.Points[2].Timestamp.Equal(at(196)) || !got.Points[3].Timestamp.Equal(at(195)) {
		t.Fatalf("各点 %v", days)
	}
	if got.Points[0].Requests != 14 || got.Points[0].ErrorCount != 2 || got.Points[0].PerHour != nil {
		t.Errorf("几个环境合在一起 %+v", got.Points[0])
	}
	quiet := got.Points[1]
	if quiet.Requests != 0 || quiet.RPS != 0 || quiet.ErrorCount != 0 || quiet.P95Ms != nil || quiet.SuccessRate != nil || quiet.AvgMs != nil || quiet.Hours != 0 {
		t.Errorf("没有请求的那天 %+v", quiet)
	}
	short := got.Points[2]
	if short.Hours != 6 || short.PerHour == nil || short.PerHour.Fewest != 1 || short.PerHour.Most != 7 || short.SlowestHour == nil || !short.SlowestHour.At.Equal(at(196).Add(3*time.Hour)) || short.SlowestHour.P95Ms != 5.5 || short.SlowestHour.Requests != 6 {
		t.Errorf("只有几小时的那天 %+v", short)
	}
	if got.Total.Requests != 34 || got.Total.ErrorCount != 3 || got.Namespace != "shop" || got.DataFrom == nil || !got.DataFrom.Equal(at(200)) {
		t.Errorf("整段 %+v，命名空间 %q，从 %v 开始有数", got.Total, got.Namespace, got.DataFrom)
	}

	// 只看 dev：它在这一段开头之前就有，所以这一段里全是 0；整段没有延迟
	dev := "dev"
	got = serviceHistory(t, s, "checkout", apm.ServiceScope{Env: &dev}, at(198), at(195))
	if len(got.Points) != 2 || got.Points[0].Requests != 0 || !got.Points[0].Timestamp.Equal(at(198)) || got.Total.Requests != 0 || got.Total.P95Ms != nil {
		t.Errorf("以前就有的服务安静的那几天 %+v", got)
	}
	// 这一段之后才出现的：认得，但一个点都没有
	if got = serviceHistory(t, s, "checkout", apm.ServiceScope{}, at(201), at(200).Add(12*time.Hour)); got == nil || len(got.Points) != 0 || got.Points == nil {
		t.Errorf("还没出现 %+v", got)
	}
	// 从来没有存过的
	if got = serviceHistory(t, s, "nobody", apm.ServiceScope{}, at(201), at(190)); got != nil {
		t.Errorf("没有这个服务 %+v", got)
	}
}

// 按小时的：没有请求的那一小时是 0，集群也没有数的不出点；一小时里分不出哪一小时最慢，不给
func TestServiceHistory_ByHour(t *testing.T) {
	w := newWorld(testNow.Add(-12*day), testNow, 8)
	quietFrom := testNow.Truncate(time.Hour).Add(-10 * day)
	kept := w.spans[:0]
	for _, f := range w.spans { // checkout 停了三小时，之后整个集群一小时没有数
		since := f.at.Sub(quietFrom)
		if quiet := since >= 0 && since < 3*time.Hour && f.service == "checkout"; !quiet && (since < 3*time.Hour || since >= 4*time.Hour) {
			kept = append(kept, f)
		}
	}
	// 只在那天 5 点来过一次的
	morning := quietFrom.Truncate(day)
	w.spans = append(kept, fakeSpan{at: morning.Add(5*time.Hour + 10*time.Minute), service: "once", ns: "shop", op: "run", durNs: 7e6})
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	got := serviceHistory(t, s, "checkout", apm.ServiceScope{}, quietFrom, quietFrom.Add(5*time.Hour))
	if got.StepSeconds != 3600 || len(got.Points) != 4 || !got.Points[3].Timestamp.Equal(quietFrom.Add(4*time.Hour)) {
		t.Fatalf("一格 %d 秒，%d 个点", got.StepSeconds, len(got.Points))
	}
	for i, p := range got.Points {
		spans := w.spansOf("checkout", apm.ServiceScope{}, p.Timestamp, p.Timestamp.Add(time.Hour))
		if p.Requests != int64(len(spans)) || (p.Requests == 0) != (i < 3) || (p.P95Ms == nil) != (i < 3) || p.PerHour != nil || p.SlowestHour != nil || p.Hours != 0 {
			t.Errorf("第 %d 小时 %+v", i, p)
		}
	}
	once := func(from, to int) (requests []int64) {
		for _, p := range serviceHistory(t, s, "once", apm.ServiceScope{}, morning.Add(time.Duration(from)*time.Hour), morning.Add(time.Duration(to)*time.Hour)).Points {
			requests = append(requests, p.Requests)
		}
		return requests
	}
	if got := once(3, 8); !slices.Equal(got, []int64{1, 0, 0}) {
		t.Errorf("从它出现之前看起，5 点之前不出点：%v", got)
	}
	if got := once(7, 9); !slices.Equal(got, []int64{0, 0}) {
		t.Errorf("当天早些时候来过的，安静的几小时是 0：%v", got)
	}
}

// ClickHouse 过期之后服务的数还留着、接口没有了：从更早看起时写明接口从哪一刻起才有；一起开始的、只差一两个小时的不写
func TestOperationsFrom(t *testing.T) {
	w := newWorld(testNow.Add(-12*day), testNow, 8)
	db := openDB(t)
	s := newService(t, db, w, testNow)
	fillAll(t, s)
	if at := s.OperationsFrom("c1", testNow.Add(-20*day)); at != nil {
		t.Errorf("装上不久，服务与接口从同一刻起：%s", at)
	}
	w.expire(testNow.Add(-7 * day))
	later := newService(t, db, w, testNow.Add(2*time.Hour))
	fillAll(t, later)
	at := later.OperationsFrom("c1", testNow.Add(-10*day))
	if at == nil || at.Before(testNow.Add(-7*day-time.Hour)) || at.After(testNow.Add(-7*day)) {
		t.Fatalf("接口从 %v 起才有数", at)
	}
	if again := later.OperationsFrom("c1", testNow.Add(-7*day-2*time.Hour)); again != nil {
		t.Errorf("只差两个小时：%s", again)
	}
	if again := later.OperationsFrom("c1", testNow.Add(-day)); again != nil {
		t.Errorf("看最近一天：%s", again)
	}
	if again := later.OperationsFrom("nobody", testNow.Add(-10*day)); again != nil {
		t.Errorf("没有这个集群：%s", again)
	}
}
