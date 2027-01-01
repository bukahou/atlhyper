package middlewarehealth

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

func num(v float64) *float64 { return &v }

func primary(is bool) *bool { return &is }

// 主、从、哨兵合成的一套：谁是主、各几个、占上限几成、与主断了的标出来
func TestMiddlewareSystem_Redis(t *testing.T) {
	lag := int64(60)
	main := &middleware.RedisReading{Primary: primary(true), EvictionPolicy: "allkeys-lru", MaxMemoryBytes: num(400), MaxConnections: num(10000), CommandsPerSecond: num(10.0 / 3), HitPct: num(200.0 / 3), EvictedPerMinute: num(0)}
	got := Judge(&middleware.System{ID: "redis/shop/cache", Kind: "redis", Namespace: "shop", Name: "cache", State: "ok", Instances: []middleware.Instance{
		{Pod: "cache-1", Role: "redis", State: "ok", MemoryBytes: num(100), Connections: num(25), Redis: main},
		{Pod: "cache-0", Role: "redis", State: "ok", MemoryBytes: num(100), Redis: &middleware.RedisReading{Primary: primary(false), EvictionPolicy: "noeviction", MaxMemoryBytes: num(0), Replication: &middleware.Replication{LinkUp: true, LagBytes: &lag}}},
		{Pod: "cache-2", Role: "redis", State: "ok", Redis: &middleware.RedisReading{Primary: primary(false), Replication: &middleware.Replication{}}},
		{Pod: "watch-0", Role: "sentinel", State: "ok"},
	}})
	if want := []model.MiddlewareRole{{Role: "redis", Total: 3, OK: 2}, {Role: "sentinel", Total: 1, OK: 1}}; !slices.Equal(got.Roles, want) || !slices.Equal(got.Primaries, []string{"cache-1"}) {
		t.Errorf("角色 %+v，主 %v", got.Roles, got.Primaries)
	}
	if want := (model.ViewStatus{Tone: model.ToneCrit, Code: "link_down"}); got.Status != want || got.Instances[2].Status != want || got.Instances[1].Status.Tone != model.ToneOK {
		t.Errorf("状态 %+v %+v", got.Status, got.Instances)
	}
	// 没有收到数、但问得到它与主断了：说断了，不说没有数
	if cut := Judge(&middleware.System{Instances: []middleware.Instance{{State: "no_data", Redis: &middleware.RedisReading{Replication: &middleware.Replication{}}}}}); cut.Status.Code != "link_down" {
		t.Errorf("得到 %+v", cut.Status)
	}
	if full := Judge(&middleware.System{Instances: []middleware.Instance{{State: "ok", Redis: &middleware.RedisReading{EvictionPolicy: "noeviction", MaxMemoryBytes: num(400)}}}}); full.Instances[0].Redis.Evicts {
		t.Error("noeviction 的满了不会淘汰")
	}
	first, second := got.Instances[0], got.Instances[1]
	if *first.Memory.Pct != 25 || *first.Connections.Pct != 0.25 || !first.Redis.Evicts || *first.Redis.CommandsPerSecond != 3.33 || *first.Redis.HitPct != 66.67 || *first.Redis.EvictedPerMinute != 0 || first.Replication != nil {
		t.Errorf("主的读数 %s", text(t, first))
	}
	if second.Memory.Limit != nil || second.Memory.Pct != nil || second.Redis.Evicts || second.Connections != nil || *second.Replication.LagBytes != 60 {
		t.Errorf("没有设上限的 %s", text(t, second))
	}
}

func TestMiddlewareSystem_TiDB(t *testing.T) {
	got := Judge(&middleware.System{Kind: "tidb", Instances: []middleware.Instance{
		{Pod: "db-0", Role: "tidb", State: "ok", Connections: num(14), Queries: &middleware.QueryReading{PerSecond: num(20), FailedPerSecond: num(1), AvgMs: num(1.234), Errors: []middleware.ErrorCount{{Class: "planner", Count: 3}}}},
		{Pod: "db-1", Role: "tidb", State: "ok", Queries: &middleware.QueryReading{PerSecond: num(0), FailedPerSecond: num(0)}},
		{Pod: "kv-0", Role: "tikv", State: "ok", Disk: &middleware.DiskReading{CapacityBytes: 300, AvailableBytes: 225, UsedBytes: 20}},
	}, Storage: &middleware.TiDBStorage{CapacityBytes: 1000, UsedBytes: 40, StoresUp: 3, RegionsDownPeer: 1}})
	busy, idle := got.Instances[0], got.Instances[1]
	if *busy.Queries.FailedPct != 5 || *busy.Queries.AvgMs != 1.23 || len(busy.Queries.Errors) != 1 || busy.Connections.Used != 14 || busy.Connections.Limit != nil {
		t.Errorf("语句 %s", text(t, busy))
	}
	if idle.Queries.FailedPct != nil || idle.Queries.Errors == nil {
		t.Errorf("一条语句都没有时，失败的占比算不出来：%s", text(t, idle))
	}
	if d := got.Instances[2].Disk; *d.Pct != 25 || d.OwnBytes != 20 {
		t.Errorf("盘 %s", text(t, d))
	}
	if s := got.Storage; *s.Space.Pct != 4 || s.StoresUp != 3 || s.RegionsDownPeer != 1 || got.Status.Code != model.MiddlewareStatusReplicasMissing || len(got.Primaries) != 0 {
		t.Errorf("整个集群 %s", text(t, got))
	}
}

// 没有数的说得出为什么，读数一样都不写成 0
func TestMiddlewareSystem_WithoutNumbers(t *testing.T) {
	for code, tone := range map[string]model.Tone{
		"not_running": model.ToneCrit, "unreachable": model.ToneUnknown, "no_data": model.ToneUnknown, "refused": model.ToneUnknown, "needs_password": model.ToneUnknown,
		"needs_account": model.ToneUnknown, "no_port": model.ToneUnknown, "not_collected": model.ToneUnknown, "unknown": model.ToneUnknown,
	} {
		got := Judge(&middleware.System{Kind: "redis", Instances: []middleware.Instance{{Pod: "a", Role: "redis", State: code}}})
		one := got.Instances[0]
		if want := (model.ViewStatus{Tone: tone, Code: code}); got.Status != want || one.Status != want || got.Roles[0].OK != 0 {
			t.Errorf("%s：得到 %+v %+v", code, got.Status, got.Roles)
		}
		if one.Memory != nil || one.Connections != nil || one.Redis != nil || one.Queries != nil || one.Disk != nil || got.Storage != nil {
			t.Errorf("%s：没有数却写着 %s", code, text(t, one))
		}
	}
	// 更新的 Station 多报的一种：说不清，不当成正常
	later := Judge(&middleware.System{Instances: []middleware.Instance{{State: "something_later"}, {State: "ok"}}})
	if want := (model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}); later.Status != want {
		t.Errorf("不认识的状态：%+v", later.Status)
	}
	if none := Judge(&middleware.System{}); none.Status.Code != "unknown" {
		t.Errorf("一个实例都没有：%+v", none.Status)
	}
}

// Station 的每一种状态这里都有说法
func TestMiddlewareStatusCodes_CoverStation(t *testing.T) {
	codes := model.MiddlewareStatusCodes()
	for _, state := range middleware.States() {
		if !slices.Contains(codes, state) {
			t.Errorf("没有 %s", state)
		}
	}
}

// 接口里没有放 Station 连的地址、账号、密码的地方。应用自己写的地址另有两处，没有权限的由 HideAddresses 去掉
func TestMiddlewareList_HasNoPlaceForSecrets(t *testing.T) {
	seen := 0
	var walk func(reflect.Type, string)
	walk = func(typ reflect.Type, path string) {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice:
			walk(typ.Elem(), path)
		case reflect.Struct:
			for f := range typ.Fields() {
				name := f.Tag.Get("json")
				seen++
				if slices.Contains([]string{"users", "usersKnown", "environment", "addresses", "address", "addressHidden"}, name) {
					if f.Type.Kind() == reflect.Slice {
						walk(f.Type, path+"."+name)
					}
					continue
				}
				for _, word := range []string{"address", "host", "podip", "url", "dsn", "user", "account", "password", "secret", "token", "env", "args"} {
					if strings.Contains(strings.ToLower(name), word) {
						t.Errorf("%s.%s 像是放 %s 的", path, name, word)
					}
				}
				walk(f.Type, path+"."+name)
			}
		}
	}
	walk(reflect.TypeFor[model.MiddlewareList](), "list")
	if seen < 40 {
		t.Fatalf("只走到 %d 个字段", seen)
	}
}

func text(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
