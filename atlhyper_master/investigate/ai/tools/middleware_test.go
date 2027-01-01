package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/middleware/middlewareusers"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/middleware"
)

type fakeMiddleware struct {
	list *model.MiddlewareList
	err  error
}

func (f fakeMiddleware) ListMiddleware(context.Context, string) (*model.MiddlewareList, error) {
	if f.err != nil {
		return nil, f.err
	}
	raw, _ := json.Marshal(f.list) // 每次给新的一份：工具会就地去掉地址
	var out model.MiddlewareList
	return &out, json.Unmarshal(raw, &out)
}

const shopDatabaseAddress = "db.example.com:4000"

func ptrOf[T any](v T) *T { return &v }

// shopMiddleware 一组主从加哨兵的 Redis（一个从拒绝过连接、另一个连不上）、一套 TiDB、一处只从链路里看到的
func shopMiddleware() *model.MiddlewareList {
	ok, warn := model.MiddlewareStatusOf(middleware.StateOK), model.ViewStatus{Tone: model.ToneWarn, Code: model.MiddlewareStatusConnectionsRejected}
	unreachable := model.MiddlewareStatusOf(middleware.StateUnreachable)
	user := func(name string, perSecond float64) model.MiddlewareUser {
		return model.MiddlewareUser{Namespace: "shop", Service: name, PerSecond: perSecond, ErrorPct: 10, AvgMs: 1.5, P95Ms: 4, Databases: []string{"0"}, Addresses: []string{"cache-1.cache:6379"}}
	}
	return &model.MiddlewareList{State: model.MiddlewareListed, CheckedAt: ptrOf("2026-12-31T09:00:00Z"), Troubled: 1, Systems: []model.MiddlewareSystem{
		{ID: "redis/shop/cache", Kind: "redis", Namespace: "shop", Name: "cache", Version: "7.2.4", Status: unreachable, UsersKnown: true, Primaries: []string{"cache-0"},
			Findings: []model.MiddlewareFinding{{Code: unreachable.Code, Tone: model.ToneWarn, Pod: "cache-2"}, {Code: warn.Code, Tone: model.ToneWarn, Pod: "cache-1", Value: ptrOf(3.0)},
				{Code: model.MiddlewareStatusMemoryFull, Tone: model.ToneWarn, Pod: "cache-0", Value: ptrOf(1.8 * (1 << 30)), Limit: ptrOf(2.0 * (1 << 30)), Pct: ptrOf(90.0)}},
			Users: []model.MiddlewareUser{user("checkout", 12), user("gateway", 3), user("report", 1), user("stock", 0.1)},
			Roles: []model.MiddlewareRole{{Role: "redis", Total: 3, OK: 2}, {Role: "sentinel", Total: 1, OK: 1}},
			Instances: []model.MiddlewareInstance{
				{Pod: "cache-0", Role: "redis", Status: ok, Memory: &model.MiddlewareUsage{Used: 1.8 * (1 << 30)}, Redis: &model.MiddlewareRedis{Primary: ptrOf(true), EvictionPolicy: "noeviction"}},
				{Pod: "cache-1", Role: "redis", Status: ok, Replication: &model.MiddlewareReplication{LinkUp: true, LagBytes: ptrOf(int64(0))}},
				{Pod: "cache-2", Role: "redis", Status: unreachable},
				{Pod: "cache-0", Role: "sentinel", Status: ok}}},
		{ID: "tidb/shop/orders", Kind: "tidb", Namespace: "shop", Name: "orders", Status: ok, Instances: []model.MiddlewareInstance{{Pod: "orders-pd-0", Role: "pd", Status: ok}}, Storage: &model.MiddlewareStorage{StoresUp: 3}},
		{ID: "redis/ledger/cache", Kind: "redis", Namespace: "ledger", Name: "cache", Status: ok, UsersKnown: true, Users: []model.MiddlewareUser{}, Instances: []model.MiddlewareInstance{{Pod: "cache-0", Role: "redis", Status: ok}}},
		{ID: "traces/mysql/3f2a", Kind: "mysql", Status: model.MiddlewareStatusOf(model.MiddlewareStatusOnlyInTraces), UsersKnown: true, Users: []model.MiddlewareUser{user("billing", 2)},
			TracesOnly: &model.MiddlewareTracesOnly{Why: middlewareusers.WhyOutside, Address: shopDatabaseAddress, Candidates: []model.MiddlewareRef{}}},
	}}
}

// curveStation 只会答中间件的曲线
type curveStation struct {
	curves []middleware.Curve
	err    error
	asked  []command.QueryMetricsParams
}

func (s *curveStation) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	var p command.QueryMetricsParams
	if err := command.ParseParams(req.Params, &p); err != nil || req.Action != command.ActionQueryMetrics || req.Source != command.SourceAI || p.Validate() != nil {
		return nil, fmt.Errorf("问错了：%s %+v %v", req.Action, p, err)
	}
	if s.asked = append(s.asked, p); s.err != nil {
		return nil, s.err
	}
	raw, err := json.Marshal(s.curves)
	return &command.Result{Success: true, Output: string(raw)}, err
}

// ago 从 minutes 分钟前起一分钟一个点
func ago(minutes int, values ...float64) (out []metrics.Point) {
	start := time.Now().UTC().Truncate(time.Minute).Add(-time.Duration(minutes) * time.Minute)
	for i, v := range values {
		out = append(out, metrics.Point{Timestamp: start.Add(time.Duration(i) * time.Minute), Value: v})
	}
	return out
}

func askMiddleware(d Deps, allow toolkit.PermissionCheck, params string) (string, map[string]any, error) {
	reg := toolkit.NewRegistry()
	d.ToolTimeout = time.Second
	reg.Register(coreTools(d)...)
	out, err := execTool(context.Background(), reg, "c1", allow, "query_middleware", params)
	parsed := map[string]any{}
	if err == nil {
		err = json.Unmarshal([]byte(out), &parsed)
	}
	return out, parsed, err
}

// 清单：每一套是什么、哪几样不对、谁在用（最多三个，另有几个写明）；不去问曲线
func TestQueryMiddleware_List(t *testing.T) {
	station := &curveStation{}
	out, got, err := askMiddleware(Deps{Middleware: fakeMiddleware{list: shopMiddleware()}, Commands: station}, allowAll, `{}`)
	if err != nil || len(station.asked) != 0 {
		t.Fatalf("%v，问了 %+v", err, station.asked)
	}
	systems, _ := got["systems"].([]any)
	if len(systems) != 4 || got["state"] != "ok" || got["total"] != 4.0 || got["troubled"] != 1.0 {
		t.Fatalf("%s", out)
	}
	cache, tidb, unused := systems[0].(map[string]any), systems[1].(map[string]any), systems[2].(map[string]any)
	if users, _ := cache["usedBy"].([]any); cache["health"] != "warn" || len(users) != 3 || cache["moreUsers"] != 1.0 {
		t.Errorf("Redis：%v", cache)
	}
	for _, want := range []string{"连接满了，拒绝过新的：cache-1 最近十分钟拒绝了 3 个连接", "内存快满了：cache-0 用了 1.8 GiB，是上限 2 GiB 的 90%", "cache-2 连不上"} {
		if !strings.Contains(out, want) {
			t.Errorf("少了「%s」：%s", want, out)
		}
	}
	if strings.Contains(out, "原来连得上") {
		t.Errorf("没有连上过的不说原来连得上：%s", out)
	}
	if v, given := tidb["usedBy"]; !given || v != nil { // 没有报这一项 ≠ 没有人用
		t.Errorf("TiDB 的 usedBy：%v", tidb)
	}
	if users, ok := unused["usedBy"].([]any); !ok || len(users) != 0 {
		t.Errorf("没有人用的：%v", unused)
	}
	if strings.Contains(out, "instances") || strings.Contains(out, "databases") {
		t.Errorf("清单里带了一套的详情：%s", out)
	}
}

// 一套：各实例的读数、全部在用的服务、最近一小时压成几个数；同一个 Pod 里的哨兵不重复
func TestQueryMiddleware_One(t *testing.T) {
	station := &curveStation{curves: []middleware.Curve{
		{Pod: "cache-0", Key: middleware.CurveMemory, Points: ago(10, 5, 9, 7, 6, 6, 6, 6, 6, 6, 6)},
		{Pod: "cache-0", Key: middleware.CurveHitPct, Points: ago(3, 99, 40, 98)},
		{Pod: "cache-1", Key: middleware.CurveMemory, Points: ago(40, 1, 2)},
		{Key: middleware.CurveStorage, Points: ago(2, 100, 101)},
	}}
	deps := Deps{Middleware: fakeMiddleware{list: shopMiddleware()}, Commands: station}
	out, got, err := askMiddleware(deps, allowAll, `{"name":"redis/shop/cache"}`)
	if err != nil || len(station.asked) != 1 {
		t.Fatalf("%v，问了 %+v", err, station.asked)
	}
	if p := station.asked[0]; p.SubAction != command.MetricsMiddlewareHistory || p.Namespace != "shop" || strings.Join(p.Pods, " ") != "cache-0 cache-1 cache-2" || p.Since != "1h0m0s" {
		t.Errorf("问的是 %+v", p)
	}
	instances, _ := got["instances"].([]any)
	if users, _ := got["usedBy"].([]any); len(instances) != 4 || len(users) != 4 || !strings.Contains(out, `"databases":["0"]`) {
		t.Fatalf("%s", out)
	}
	hour := func(i int) map[string]any {
		m, _ := instances[i].(map[string]any)["lastHour"].(map[string]any)
		return m
	}
	peak := ago(10, 5, 9)[1].Timestamp.Format(time.RFC3339)
	if m, _ := hour(0)["memory"].(map[string]any); m["now"] != 6.0 || m["highest"] != 9.0 || m["highestAt"] != peak {
		t.Errorf("内存 %v，最高的那一刻要 %s", m, peak)
	}
	if m, _ := hour(0)["hitPct"].(map[string]any); m["now"] != 98.0 || m["lowest"] != 40.0 || m["lowestAt"] == nil || m["highest"] != nil {
		t.Errorf("命中率要看最低：%v", m)
	}
	if m, _ := hour(1)["memory"].(map[string]any); m["now"] != nil || m["highest"] != 2.0 {
		t.Errorf("四十分钟前就断了的不说现在：%v", m)
	}
	if hour(2) != nil || hour(3) != nil {
		t.Errorf("没有曲线的、哨兵：%v %v", hour(2), hour(3))
	}
	if m, _ := got["lastHour"].(map[string]any); m["storage"] == nil {
		t.Errorf("整套的：%s", out)
	}
	if !strings.Contains(out, `"evictionPolicy":"noeviction"`) || strings.Contains(out, `"points"`) {
		t.Errorf("%s", out)
	}
	// 名字、命名空间/名字也认；同名的不止一套时说得出是哪几套；没有的把有的列出来
	if _, got, err = askMiddleware(deps, allowAll, `{"name":"orders"}`); err != nil || got["id"] != "tidb/shop/orders" {
		t.Errorf("按名字：%v %v", got["id"], err)
	}
	if _, got, err = askMiddleware(deps, allowAll, `{"name":"ledger/cache"}`); err != nil || got["id"] != "redis/ledger/cache" {
		t.Errorf("按命名空间/名字：%v %v", got["id"], err)
	}
	if _, _, err = askMiddleware(deps, allowAll, `{"name":"cache"}`); !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), "redis/shop/cache、redis/ledger/cache") {
		t.Errorf("同名的：%v", err)
	}
	if _, _, err = askMiddleware(deps, allowAll, `{"name":"nothing"}`); !errors.Is(err, toolkit.ErrNotFound) || !strings.Contains(err.Error(), "tidb/shop/orders") {
		t.Errorf("没有的：%v", err)
	}
	// 只从链路里看到的没有自己的数，不去问；说得出为什么
	asked := len(station.asked)
	if out, _, err = askMiddleware(deps, allowAll, `{"name":"traces/mysql/3f2a"}`); err != nil || len(station.asked) != asked || !strings.Contains(out, "在集群外面") {
		t.Errorf("%v %s", err, out)
	}
	// 曲线没有问到：别的照给，写明没有问到，⛔ 不像是没有变化
	deps.Commands = &curveStation{err: errors.New("Station 不在线")}
	if out, got, err = askMiddleware(deps, allowAll, `{"name":"redis/shop/cache"}`); err != nil || got["lastHourNote"] == nil || !strings.Contains(out, "没有问到") {
		t.Errorf("%v %s", err, out)
	}
}

// 应用写的地址是链路里的内容：没有 traces.read、或通道只到形状档时一处都不给，并写明是没有给
func TestQueryMiddleware_AddressesNeedTraces(t *testing.T) {
	deps := Deps{Middleware: fakeMiddleware{list: shopMiddleware()}, Commands: &curveStation{}}
	noTraces := func(p string) bool { return p != toolkit.PermTracesRead }
	for _, params := range []string{`{}`, `{"name":"traces/mysql/3f2a"}`, `{"name":"redis/shop/cache"}`} {
		out, got, err := askMiddleware(deps, noTraces, params)
		if err != nil || strings.Contains(out, shopDatabaseAddress) || strings.Contains(out, "cache-1.cache:6379") || got["addressesHidden"] != true {
			t.Errorf("%s 没有权限的：%v %s", params, err, out)
		}
	}
	for params, want := range map[string]string{`{}`: shopDatabaseAddress, `{"name":"redis/shop/cache"}`: "cache-1.cache:6379"} { // 阳性对照
		if out, got, err := askMiddleware(deps, allowAll, params); err != nil || !strings.Contains(out, want) || got["addressesHidden"] != nil {
			t.Errorf("%s 有权限的：%v %s", params, err, out)
		}
	}
	inv := testInvocation()
	inv.Allow, inv.Ceiling = allowAll, toolkit.S0Shape
	out, err := queryMiddleware(toolkit.WithInvocation(context.Background(), inv), deps, "c1", "")
	if err != nil || strings.Contains(out, shopDatabaseAddress) {
		t.Errorf("通道只到形状档：%v %s", err, out)
	}
}

// 没有报过、关着、一个都没有，三种说得清；填了名字也一样，不说成「没有这一套」
func TestQueryMiddleware_ThreeKindsOfNone(t *testing.T) {
	said := map[string]bool{}
	for state, want := range map[model.MiddlewareListState]string{model.MiddlewareNotReported: "不知道", model.MiddlewareOff: "关着", model.MiddlewareNone: "一个都没有认出来"} {
		for _, params := range []string{`{}`, `{"name":"cache"}`} {
			_, got, err := askMiddleware(Deps{Middleware: fakeMiddleware{list: &model.MiddlewareList{State: state, Systems: []model.MiddlewareSystem{}}}}, allowAll, params)
			note, _ := got["note"].(string)
			if err != nil || got["state"] != string(state) || !strings.Contains(note, want) {
				t.Errorf("%s %s：%v %v", state, params, err, got)
			}
			said[note] = true
		}
	}
	if len(said) != 3 {
		t.Errorf("三种要说得不一样：%v", said)
	}
	if _, _, err := askMiddleware(Deps{Middleware: fakeMiddleware{err: model.ErrSnapshotNotReady}}, allowAll, `{}`); !errors.Is(err, ErrNoClusterData) {
		t.Errorf("还没有收到过这个集群：%v", err)
	}
	if _, _, err := askMiddleware(Deps{}, allowAll, `{}`); !errors.Is(err, ErrNotWired) {
		t.Errorf("没有接上：%v", err)
	}
}

// 每一种状态、每一种「只从链路里看到」的原因都有说法，规格里多一种时这里会红
func TestMiddlewareStatusesHaveWords(t *testing.T) {
	for _, code := range model.MiddlewareStatusCodes() {
		if code != middleware.StateOK && middlewareMeans(code) == "" {
			t.Errorf("状态 %s 没有说法", code)
		}
		if p := middlewareProblemOf(&model.MiddlewareFinding{Code: code, Pod: "cache-0", Value: ptrOf(1.0)}); code != middleware.StateOK && (p.Text == "" || strings.HasSuffix(p.Text, "：")) {
			t.Errorf("状态 %s 说不出多少：%q", code, p.Text)
		}
	}
	for _, why := range []string{middlewareusers.WhyOutside, middlewareusers.WhyNotRecognized, middlewareusers.WhyAmbiguous, middlewareusers.WhyOwnMachine, middlewareusers.WhyNoAddress} {
		if middlewareWhyText[why] == "" {
			t.Errorf("原因 %s 没有说法", why)
		}
	}
}

// 再多也有上限，砍掉多少写明
func TestQueryMiddleware_Bounded(t *testing.T) {
	one := shopMiddleware().Systems[0]
	for i := range 200 {
		one.Users = append(one.Users, model.MiddlewareUser{Namespace: "shop", Service: fmt.Sprintf("worker-%d", i), Databases: strings.Split(strings.Repeat("db,", 90), ","), Addresses: strings.Split(strings.Repeat("a:1,", 90), ",")})
		one.Findings = append(one.Findings, one.Findings[1])
		one.Instances = append(one.Instances, model.MiddlewareInstance{Pod: fmt.Sprintf("cache-%d", i+3), Role: "redis"})
	}
	list := &model.MiddlewareList{State: model.MiddlewareListed}
	for i := range 200 {
		one.ID = fmt.Sprintf("redis/shop/cache-%d", i)
		list.Systems = append(list.Systems, one)
	}
	deps := Deps{Middleware: fakeMiddleware{list: list}, Commands: &curveStation{}}
	out, got, err := askMiddleware(deps, allowAll, `{}`)
	if err != nil || got["total"] != 200.0 || got["moreSystems"] != 170.0 || len(out) > 40_000 {
		t.Errorf("清单：%v total=%v more=%v %d 字节", err, got["total"], got["moreSystems"], len(out))
	}
	out, got, err = askMiddleware(deps, allowAll, `{"name":"redis/shop/cache-0"}`)
	if err != nil || got["moreInstances"] != 184.0 || got["moreUsers"] != 184.0 || got["moreProblems"] == nil || len(out) > 20_000 {
		t.Errorf("一套：%v %v %v %d 字节", err, got["moreInstances"], got["moreUsers"], len(out))
	}
}
