package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 分法第 5 版：只把异常记在日志里的服务，以前异常类型为空的那一种按日志里的异常类型分成几种
var (
	keyPayEmpty    = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Environment: "prod", Operation: "POST /pay"}
	keyPayDeclined = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Environment: "prod", ErrorType: "CardDeclined", Operation: "POST /pay"}
	keyPayTimeout  = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Environment: "prod", ErrorType: "Timeout", Operation: "POST /pay"}
	keyPayEvent    = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Environment: "prod", ErrorType: "EventOnly", Operation: "POST /pay"}
)

// splitAgent 一个刷新段里：还没有异常的 2 次；类型只在日志里的 CardDeclined 5 次；Timeout 3 次（1 次来自日志、2 次来自 span 事件）；
// 只有 span 事件的 EventOnly 4 次。只认 span 事件（EventTypesOnly）时：类型为空 2+5+1 = 8 次、Timeout 2 次、EventOnly 4 次
func splitAgent(t0 time.Time) *fakeAgent {
	return &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		mk := func(k apm.ErrorGroupKey, n, fromLogs int64) apm.ErrorGroupStat {
			g := stat(k, n, t0.Add(-5*time.Minute))
			g.TypeFromLogs, g.Buckets = fromLogs, []int64{n, 0}
			return g
		}
		groups := []apm.ErrorGroupStat{mk(keyPayEmpty, 2, 0), mk(keyPayDeclined, 5, 5), mk(keyPayTimeout, 3, 1), mk(keyPayEvent, 4, 0)}
		if p.EventTypesOnly {
			groups = []apm.ErrorGroupStat{mk(keyPayEmpty, 8, 0), mk(keyPayTimeout, 2, 0), mk(keyPayEvent, 4, 0)}
		}
		if p.Group {
			kept := groups[:0]
			for _, g := range groups {
				if g.Service == p.Service && g.Operation == p.Operation && g.ErrorType == p.ErrorType {
					kept = append(kept, g)
				}
			}
			groups = kept
		}
		res := apm.ErrorGroupsResult{From: t0.Add(-time.Hour), To: t0, StepSeconds: 1800, Groups: groups, ServiceRequests: map[string]int64{"checkout": 100}}
		if p.EventTypesOnly {
			res.Scheme = apm.ErrorGroupEventTypeScheme
		}
		return res
	}}
}

// seedEmptyTypeRow 拆之前那一种（异常类型为空）在库里的一行：v4 = 第 4 版记的（指纹带命名空间与环境），否则第 3 版的旧指纹那一行
func seedEmptyTypeRow(t *testing.T, r database.ErrorGroupRepository, v4 bool, first time.Time, knownBy string) string {
	t.Helper()
	if !v4 {
		return seedLegacyRow(t, r, keyPayEmpty, first, knownBy)
	}
	ctx := context.Background()
	fp := Fingerprint(keyPayEmpty)
	if err := r.UpsertGroup(ctx, &database.ErrorGroup{ClusterID: "c1", Fingerprint: fp, Service: "checkout", Namespace: "shop", Environment: "prod",
		Operation: "POST /pay", FirstSeen: first, LastSeen: first.Add(time.Hour), Scheme: 4, LegacyFingerprint: LegacyFingerprint(keyPayEmpty)}); err != nil {
		t.Fatal(err)
	}
	if knownBy != "" {
		if _, err := r.SetKnown(ctx, "c1", fp, knownBy, first.Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return fp
}

// 写入：分出来的一种第一次记进库时，从拆之前那一行（第 4 版的；只有第 3 版的旧指纹那一行时从它）继承第一次出现与已知，记下拆之前是哪一种；
// 阳性对照：只有 span 事件的那一种不从它继承
func TestSplit_InheritOnWrite(t *testing.T) {
	for _, v4 := range []bool{true, false} {
		t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
		s, r := newTestService(t, splitAgent(t0), t0)
		ctx := context.Background()
		seedEmptyTypeRow(t, r, v4, t0.Add(-72*time.Hour), "alice")
		s.refreshAll()

		for _, k := range []apm.ErrorGroupKey{keyPayDeclined, keyPayTimeout} {
			g, found, err := r.GetGroup(ctx, "c1", Fingerprint(k))
			if err != nil || !found {
				t.Fatalf("v4=%v %s 没记下：%v", v4, k.ErrorType, err)
			}
			if !g.FirstSeen.Equal(t0.Add(-72*time.Hour)) || g.KnownBy != "alice" || g.SplitFrom != Fingerprint(keyPayEmpty) || g.Scheme != apm.ErrorGroupScheme {
				t.Errorf("v4=%v %s 从拆之前那一种继承：%+v", v4, k.ErrorType, g)
			}
		}
		ev, _, _ := r.GetGroup(ctx, "c1", Fingerprint(keyPayEvent))
		if ev.KnownBy != "" || ev.SplitFrom != "" || ev.FirstSeen.Equal(t0.Add(-72*time.Hour)) {
			t.Errorf("v4=%v 只有 span 事件的那一种不是分出来的：%+v", v4, ev)
		}
		if empty, _, _ := r.GetGroup(ctx, "c1", Fingerprint(keyPayEmpty)); empty == nil || empty.SplitFrom != "" {
			t.Errorf("v4=%v 还剩下的异常类型为空的那一种照样记：%+v", v4, empty)
		}
	}
}

// 读出：分出来的几种上线后还没再出现（还没记进库）时，第一次出现、已知、盯着拆之前那一种的条件开的事件读拆之前那一行
func TestSplit_InheritOnRead(t *testing.T) {
	for _, v4 := range []bool{true, false} {
		t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
		s, r := newTestService(t, splitAgent(t0), t0)
		ctx := context.Background()
		before := seedEmptyTypeRow(t, r, v4, t0.Add(-72*time.Hour), "alice")
		s.SetWatchers(fakeWatchers{before: "inc-3"})
		list, err := s.List(ctx, ListQuery{ClusterID: "c1", From: t0.Add(-time.Hour), To: t0})
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, it := range list.Items {
			switch it.Type {
			case "CardDeclined", "Timeout":
				seen++
				if it.State != model.ErrorStateKnown || !it.Known || it.FirstSeen != "2026-11-28T03:00:00Z" || it.IncidentID != "inc-3" {
					t.Errorf("v4=%v %s 读拆之前那一行：%+v", v4, it.Type, it)
				}
			case "EventOnly":
				if it.Known || it.State == model.ErrorStateKnown || it.IncidentID == "inc-3" {
					t.Errorf("v4=%v 只有 span 事件的那一种不读它：%+v", v4, it)
				}
			}
		}
		if seen != 2 {
			t.Errorf("v4=%v 分出来两种：%+v", v4, list.Items)
		}
	}
}

// 盯着拆之前那一种的告警条件：读数 = 还剩下的 + 分出去的几种里类型来自日志的次数，与拆之前一样；回放按只认 span 事件的分法查
func TestSplit_ConditionReadsAsBefore(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := splitAgent(t0)
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	before := seedEmptyTypeRow(t, r, true, t0.Add(-72*time.Hour), "")
	for i := 0; i <= 5; i++ {
		s.now = func() time.Time { return t0.Add(time.Duration(i) * time.Minute) }
		s.refreshAll()
	}
	for _, c := range []struct {
		name string
		fp   string
		want int64
	}{
		{"拆之前那一种", before, 5 * (2 + 5 + 1)},
		{"拆之前那一种的旧指纹", LegacyFingerprint(keyPayEmpty), 5 * (2 + 5 + 1)},
		{"分出来的 CardDeclined", Fingerprint(keyPayDeclined), 5 * 5},
		{"Timeout（含来自事件的）", Fingerprint(keyPayTimeout), 5 * 3},
		{"只有 span 事件的（阳性对照）", Fingerprint(keyPayEvent), 5 * 4},
	} {
		got, ok, err := s.RecentErrorCount(ctx, "c1", c.fp, 5*time.Minute)
		if err != nil || !ok || got.Count != c.want || got.Regrouped {
			t.Errorf("%s：%+v ok=%v err=%v，want %d", c.name, got, ok, err, c.want)
		}
	}

	agent.calls = nil
	series, err := s.ErrorCountSeries(ctx, "c1", before, t0.Add(-time.Hour), t0, 30*time.Minute)
	if err != nil || len(series.Buckets) != 2 || series.Buckets[0] != 8 {
		t.Fatalf("回放拆之前那一种按只认 span 事件的分法：%+v err=%v", series, err)
	}
	if p := agent.calls[len(agent.calls)-1]; !p.EventTypesOnly || p.ErrorType != "" {
		t.Errorf("只认 span 事件：%+v", p)
	}
	if _, err := s.ErrorCountSeries(ctx, "c1", Fingerprint(keyPayDeclined), t0.Add(-time.Hour), t0, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	if p := agent.calls[len(agent.calls)-1]; p.EventTypesOnly {
		t.Errorf("分出来的那一种按现在的分法：%+v", p)
	}
}

// 打开拆之前那一种（旧链接、条件）：不报错，数只算还留在它里面的，列出按异常类型分出去的几种；
// 拆之前那一行过了保留期也认得出（按分出去的几种）
func TestSplit_DetailListsSplitKinds(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	s, r := newTestService(t, splitAgent(t0), t0)
	ctx := context.Background()
	before := seedEmptyTypeRow(t, r, true, t0.Add(-72*time.Hour), "")
	s.refreshAll()

	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: before, From: t0.Add(-time.Hour), To: t0})
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]bool{}
	for _, ref := range d.SplitInto {
		types[ref.ErrorType] = true
	}
	if d.SplitBy != model.ErrorSplitByExceptionType || len(d.SplitInto) != 2 || !types["CardDeclined"] || !types["Timeout"] || d.Group.Count != 2 {
		t.Errorf("列出按异常类型分出去的几种：%s %+v count=%d", d.SplitBy, d.SplitInto, d.Group.Count)
	}
	// 分出来的那一种自己不再列
	if d, _ := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyPayDeclined), From: t0.Add(-time.Hour), To: t0}); len(d.SplitInto) != 0 || d.SplitBy != "" {
		t.Errorf("分出来的那一种：%+v", d.SplitInto)
	}

	// 拆之前那一行过了保留期：按分出去的几种认出它
	s2, r2 := newTestService(t, splitAgent(t0), t0)
	for _, k := range []apm.ErrorGroupKey{keyPayDeclined} {
		g := stat(k, 5, t0.Add(-5*time.Minute))
		g.TypeFromLogs = 5
		if err := r2.UpsertGroup(ctx, groupRow("c1", apm.ErrorGroupScheme, &g)); err != nil {
			t.Fatal(err)
		}
	}
	if b, found, err := s2.GroupBrief(ctx, "c1", before); err != nil || !found || b.Type != "" || b.Operation != "POST /pay" || b.Environment != "prod" {
		t.Errorf("条件盯的那一种的名目：%+v found=%v err=%v", b, found, err)
	}
	if got, ok, err := s2.RecentErrorCount(ctx, "c1", before, 5*time.Minute); err != nil || ok || got.Service != "" {
		// 刚启动、还没攒满窗口：照常不给读数（与以前一样）
		t.Errorf("刚启动：%+v ok=%v err=%v", got, ok, err)
	}
}
