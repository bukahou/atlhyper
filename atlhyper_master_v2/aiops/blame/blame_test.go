package blame

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

var (
	began = time.Date(2000, 1, 3, 9, 0, 0, 0, time.UTC)
	broke = began.Add(50 * time.Minute)
)

// caller 一个服务每分钟 60 个请求，自己花 20 毫秒，每个请求调一次 db
type caller struct {
	name            string
	ownMs           func(bad bool) float64
	dbMs, dbFailing func(bad bool) float64
	db              string
	silent          bool
}

func constant(usual, worse float64) func(bool) float64 {
	return func(bad bool) float64 {
		if bad {
			return worse
		}
		return usual
	}
}

// play 放到 broke 之后 after 为止，每分钟一份快照（窗口十五分钟）
func play(after time.Duration, list ...caller) *Tracker {
	t := NewTracker()
	for now := began.Add(15 * time.Minute); !now.After(broke.Add(after)); now = now.Add(time.Minute) {
		otel := &cluster.OTelSnapshot{APMTopology: &apm.Topology{}}
		for _, c := range list {
			svc := apm.APMService{Namespace: "shop", Name: c.name, Environment: "prod"}
			calls := apm.CallMinutes{ClientCallKey: apm.ClientCallKey{Namespace: "shop", Service: c.name, Environment: "prod", DBSystem: "mysql", DBName: c.db}, From: now.Add(-15 * time.Minute).Unix()}
			for m := now.Add(-15 * time.Minute); m.Before(now); m = m.Add(time.Minute) {
				bad := !m.Before(broke)
				ms, failing := c.dbMs(bad), 0.0
				if c.dbFailing != nil {
					failing = c.dbFailing(bad)
				}
				calls.Count, calls.Errors, calls.SumUs = append(calls.Count, 60), append(calls.Errors, int64(60*failing)), append(calls.SumUs, int64(60*ms*1000))
				if !(c.silent && bad) {
					svc.Minutes = append(svc.Minutes, apm.MinuteStats{Start: m.Unix(), Count: 60, Errors: int64(60 * failing), SumNs: uint64(60 * (c.ownMs(bad) + ms) * 1e6)})
				}
			}
			otel.APMServices = append(otel.APMServices, svc)
			otel.APMTopology.CallMinutes = append(otel.APMTopology.CallMinutes, calls)
		}
		t.Observe("east", otel)
	}
	return t
}

func key(name string) []string { return []string{aiops.ServiceKey("shop", name, "prod")} }

func TestTracker_Of(t *testing.T) {
	steady := constant(20, 20)
	orders := caller{name: "orders", ownMs: steady, dbMs: constant(8, 200), db: "orders"}
	for _, c := range []struct {
		name  string
		list  []caller
		alone bool
		want  string // 「种类|名字」；空 = 不归因
		check func(b *aiops.DependencyBlame) bool
	}{
		{"时间都花在数据库上，只有这一个调用方", []caller{orders}, false, "database|mysql:orders", func(b *aiops.DependencyBlame) bool {
			return !b.Failing && b.OnlyCaller() && b.UsualMs == 8 && b.NowMs == 200 && b.SharePct == 100
		}},
		{"两个调用方都慢了", []caller{orders, {name: "billing", ownMs: steady, dbMs: constant(10, 150), db: "orders"}}, false, "database|mysql:orders", func(b *aiops.DependencyBlame) bool { return b.Callers == 2 && b.Worse == 2 }},
		{"另一个调用方照旧：是自己的查询慢", []caller{orders, {name: "billing", ownMs: steady, dbMs: constant(10, 10), db: "orders"}}, false, "", nil},
		{"慢的是自己的代码", []caller{{name: "orders", ownMs: constant(20, 400), dbMs: steady, db: "orders"}}, false, "", nil},
		{"数据库慢了一点，大半是自己的代码", []caller{{name: "orders", ownMs: constant(20, 400), dbMs: constant(20, 60), db: "orders"}}, false, "", nil},
		{"数据库在出错", []caller{{name: "orders", ownMs: steady, dbMs: steady, dbFailing: constant(0, 0.5), db: "orders"}}, false, "database|mysql:orders", func(b *aiops.DependencyBlame) bool { return b.Failing && b.NowErrorPct == 50 }},
		{"已经接不了请求，调它的全失败", []caller{{name: "orders", ownMs: steady, dbMs: steady, dbFailing: constant(0, 1), db: "orders", silent: true}}, true, "database|mysql:orders", func(b *aiops.DependencyBlame) bool { return b.Failing && b.SharePct == 0 }},
		{"已经接不了请求，调它的照旧成功", []caller{{name: "orders", ownMs: steady, dbMs: steady, db: "orders", silent: true}}, true, "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := play(8*time.Minute, c.list...).Of("east", key("orders"), broke, broke.Add(8*time.Minute), c.alone)
			if (got == nil) != (c.want == "") || got != nil && got.Kind+"|"+got.Name != c.want {
				t.Fatalf("得 %+v，该 %q", got, c.want)
			}
			if got != nil && !c.check(got) {
				t.Errorf("数不对：%+v", got)
			}
		})
	}
}

// 不知道平时多少的（刚起来）、旧版 Station 不带每分钟的数的：不归因
func TestTracker_NotKnown(t *testing.T) {
	orders := caller{name: "orders", ownMs: constant(20, 20), dbMs: constant(8, 200), db: "orders"}
	tr := play(8*time.Minute, orders)
	if got := tr.Of("east", key("orders"), began.Add(time.Minute), broke, false); got != nil {
		t.Errorf("出事之前没有数也归因：%+v", got)
	}
	old := NewTracker()
	old.Observe("east", &cluster.OTelSnapshot{APMTopology: &apm.Topology{}})
	if got := old.Of("east", key("orders"), broke, broke.Add(8*time.Minute), false); got != nil {
		t.Errorf("旧版：%+v", got)
	}
	if n := len(tr.clusters["east"].services[key("orders")[0]]); n > int(keepFor/time.Minute)+2 {
		t.Errorf("留了 %d 分钟", n)
	}
}
