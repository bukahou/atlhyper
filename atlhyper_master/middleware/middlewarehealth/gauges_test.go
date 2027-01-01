package middlewarehealth

import (
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

func usageOf(used, limit float64) *model.MiddlewareUsage {
	if limit == 0 {
		return &model.MiddlewareUsage{Used: used}
	}
	pct := used / limit * 100
	return &model.MiddlewareUsage{Used: used, Limit: &limit, Pct: &pct}
}

func redisOf(pod string, primary, evicts bool, memory, connections *model.MiddlewareUsage, hit float64) model.MiddlewareInstance {
	policy := "noeviction"
	if evicts {
		policy = "allkeys-lru"
	}
	return model.MiddlewareInstance{Pod: pod, Role: middleware.RoleRedis, Memory: memory, Connections: connections,
		Redis: &model.MiddlewareRedis{Primary: &primary, Evicts: evicts, EvictionPolicy: policy, HitPct: &hit}}
}

func TestGauges_FullestInstanceOfRedis(t *testing.T) {
	s := model.MiddlewareSystem{Kind: middleware.KindRedis, Instances: []model.MiddlewareInstance{
		redisOf("cache-0", true, false, usageOf(50, 100), usageOf(90, 100), 92),
		redisOf("cache-1", false, false, usageOf(85, 100), usageOf(10, 100), 3), // 从的只有复制过来的写，它的命中率不算
	}, Findings: []model.MiddlewareFinding{
		{Code: model.MiddlewareStatusConnectionsFull, Tone: model.ToneWarn, Pod: "cache-0"},
		{Code: model.MiddlewareStatusMemoryFull, Tone: model.ToneCrit, Pod: "cache-1"},
	}}
	got := Gauges(&s)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	memory, connections, hit := got[0], got[1], got[2]
	if memory.Pod != "cache-1" || memory.Tone != model.ToneCrit || memory.Note != model.MiddlewareGaugeRefuses || *memory.Fill != 85 {
		t.Errorf("内存取占得最满的那一个：%+v", memory)
	}
	if connections.Pod != "cache-0" || connections.Tone != model.ToneWarn || connections.Value != 90 {
		t.Errorf("连接 %+v", connections)
	}
	if hit.Pod != "cache-0" || hit.Value != 92 || hit.Limit != nil {
		t.Errorf("命中率 %+v", hit)
	}
	if main := MainGauge(got); main.Key != middleware.CurveMemory {
		t.Errorf("清单上写红的那个：%+v", main)
	}
}

// 占满了、会淘汰的不算事；没有设上限的只有一个数，不画几成
func TestGauges_EvictsAndNoLimit(t *testing.T) {
	full := model.MiddlewareSystem{Kind: middleware.KindRedis, Instances: []model.MiddlewareInstance{redisOf("a", true, true, usageOf(99, 100), nil, 50)}}
	if got := Gauges(&full)[0]; got.Tone != model.ToneOK || got.Note != model.MiddlewareGaugeEvictsFull {
		t.Errorf("%+v", got)
	}
	roomy := model.MiddlewareSystem{Kind: middleware.KindRedis, Instances: []model.MiddlewareInstance{redisOf("a", true, true, usageOf(79, 100), nil, 50)}}
	if got := Gauges(&roomy)[0]; got.Note != model.MiddlewareGaugeEvicts {
		t.Errorf("%+v", got)
	}
	open := model.MiddlewareSystem{Kind: middleware.KindRedis, Instances: []model.MiddlewareInstance{redisOf("a", true, false, usageOf(99, 0), nil, 50)}}
	if got := Gauges(&open)[0]; got.Fill != nil || got.Limit != nil || got.Note != model.MiddlewareGaugePlain {
		t.Errorf("%+v", got)
	}
}

func TestGauges_TiDBSpaceFirst(t *testing.T) {
	s := model.MiddlewareSystem{Kind: middleware.KindTiDB, Storage: &model.MiddlewareStorage{Space: *usageOf(30, 100)}, Instances: []model.MiddlewareInstance{
		{Pod: "tidb-0", Role: middleware.RoleTiDB, Memory: usageOf(5, 0), Connections: usageOf(4, 0)}, {Pod: "tidb-1", Role: middleware.RoleTiDB, Connections: usageOf(9, 0)},
	}, Findings: []model.MiddlewareFinding{{Code: model.MiddlewareStatusLowSpace, Tone: model.ToneWarn}}}
	got := Gauges(&s)
	if len(got) != 2 || got[0].Key != middleware.CurveStorage || got[0].Tone != model.ToneWarn || got[1].Pod != "tidb-1" {
		t.Fatalf("%+v", got)
	}
	if none := Gauges(&model.MiddlewareSystem{Kind: middleware.KindMySQL}); none == nil || len(none) != 0 || MainGauge(none) != nil {
		t.Errorf("没有数的一个都不列：%+v", none)
	}
}

// 写的是哪个实例的数，颜色就照哪个实例：别的实例拒绝过连接，不把这个标成有事
func TestGauges_ToneOfThatInstance(t *testing.T) {
	s := model.MiddlewareSystem{Kind: middleware.KindRedis, Instances: []model.MiddlewareInstance{
		redisOf("cache-0", true, false, nil, usageOf(50, 100), 92), redisOf("cache-1", false, false, nil, usageOf(10, 100), 92),
	}, Findings: []model.MiddlewareFinding{{Code: model.MiddlewareStatusConnectionsRejected, Tone: model.ToneWarn, Pod: "cache-1"}}}
	if got := Gauges(&s)[0]; got.Pod != "cache-0" || got.Tone != model.ToneOK {
		t.Errorf("%+v", got)
	}
}

// PostgreSQL、MySQL 的先后：连接、大小、缓冲池、命中率；大小没有上限，缓冲池用满不标颜色
func TestGauges_Databases(t *testing.T) {
	primary, replica, number := true, false, func(v float64) *float64 { return &v }
	said := func(kind string, instances ...model.MiddlewareInstance) string {
		out := ""
		for _, g := range Gauges(&model.MiddlewareSystem{Kind: kind, Instances: instances}) {
			fill := "没有上限"
			if g.Fill != nil {
				fill = fmt.Sprint(*g.Fill)
			}
			out += fmt.Sprintf("%s %s %v %s %s %s；", g.Key, g.Pod, g.Value, fill, g.Note, g.Tone)
		}
		return out
	}
	if got, want := said(middleware.KindPostgreSQL,
		model.MiddlewareInstance{Pod: "db-0", Connections: usageOf(20, 100), Database: &model.MiddlewareDatabase{Primary: &primary, SizeBytes: number(500), HitPct: number(99)}},
		model.MiddlewareInstance{Pod: "db-1", Connections: usageOf(3, 100), Database: &model.MiddlewareDatabase{Primary: &replica, SizeBytes: number(490), HitPct: number(10)}},
	), "connections db-0 20 20  ok；size db-0 500 没有上限  ok；hitPct db-0 99 99  ok；"; got != want {
		t.Errorf("PostgreSQL：%s", got)
	}
	if got, want := said(middleware.KindMySQL, model.MiddlewareInstance{Pod: "db-0", Connections: usageOf(20, 100), Database: &model.MiddlewareDatabase{Buffer: usageOf(100, 100)}}),
		"connections db-0 20 20  ok；buffer db-0 100 100 cache ok；"; got != want {
		t.Errorf("MySQL：%s", got)
	}
}
