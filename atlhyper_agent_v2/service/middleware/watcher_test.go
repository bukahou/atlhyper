package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

var testNow = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

type fakeNumbers struct {
	usual    map[middleware.PodRef]middleware.Usual
	calls    []middleware.Call
	callsErr error
	samples  map[middleware.PodRef][]middleware.Sample
	err      error
}

func (f fakeNumbers) RecentSamples(context.Context) (map[middleware.PodRef][]middleware.Sample, error) {
	return f.samples, f.err
}

func (f fakeNumbers) UsualEvicted(context.Context) (map[middleware.PodRef]middleware.Usual, error) {
	return f.usual, nil
}

func (f fakeNumbers) RecentCalls(context.Context) ([]middleware.Call, error) {
	return f.calls, f.callsErr
}

type fakeRedis map[string]middleware.RedisAnswer

func (f fakeRedis) AskRedis(_ context.Context, address string, _ *middleware.Account) middleware.RedisAnswer {
	if answer, ok := f[address]; ok {
		return answer
	}
	return middleware.RedisAnswer{State: middleware.StateUnreachable}
}

func pod(name, owner, image, ip string, portName string, port int32, labels map[string]string) cluster.Pod {
	p := cluster.Pod{
		Summary:    cluster.PodSummary{Name: name, Namespace: "shop", OwnerKind: "StatefulSet", OwnerName: owner},
		Status:     cluster.PodStatus{Phase: "Running", PodIP: ip},
		Containers: []cluster.PodContainerDetail{{Name: "main", SpecImage: image, State: "running"}},
		Labels:     labels,
	}
	if port > 0 {
		p.Containers[0].Ports = []cluster.ContainerPort{{Name: portName, ContainerPort: port}}
	}
	return p
}

func gauge(metric, label string, value float64) middleware.Sample {
	return middleware.Sample{Metric: metric, Label: label, Last: value, At: testNow.Add(-30 * time.Second), Over: 5 * time.Minute}
}

func counter(metric, label string, grown float64) middleware.Sample {
	s := gauge(metric, label, 1e6)
	s.Grown = grown
	return s
}

func look(numbers fakeNumbers, redis fakeRedis, collecting bool, pods ...cluster.Pod) *middleware.Report {
	w := NewWatcher(numbers, redis, nil, AccountsAt{}, collecting)
	w.now = func() time.Time { return testNow }
	return w.Look(context.Background(), pods)
}

// summary 每一套写成一行：名字=状态[实例:状态 …]
func summary(r *middleware.Report) string {
	var lines []string
	for _, s := range r.Systems {
		var instances []string
		for _, i := range s.Instances {
			instances = append(instances, i.Pod+":"+i.Role+":"+i.State)
		}
		lines = append(lines, fmt.Sprintf("%s=%s%v", s.ID, s.State, instances))
	}
	return strings.Join(lines, "\n")
}

func ref(name string) middleware.PodRef { return middleware.PodRef{Namespace: "shop", Name: name} }

func redisNumbers() []middleware.Sample {
	return []middleware.Sample{
		gauge(middleware.MetricRedisConnections, "", 12), gauge(middleware.MetricRedisMemory, "", 100), gauge(middleware.MetricRedisMaxMemory, "", 400),
		counter(middleware.MetricRedisHits, "", 90), counter(middleware.MetricRedisMisses, "", 10), counter(middleware.MetricRedisEvicted, "", 50), counter(middleware.MetricRedisCommands, "", 3000),
	}
}

// 三个 Redis 加三个哨兵分在两个工作负载里：按哨兵自己说的看着谁合成一套，主在最前，落后多少由主说；从在主那里登记的可能是地址，也可能是名字
func TestLook_RedisWithSentinels(t *testing.T) {
	var pods []cluster.Pod
	answers := fakeRedis{}
	numbers := map[middleware.PodRef][]middleware.Sample{}
	for i := range 3 {
		name, ip := fmt.Sprintf("cache-%d", i), fmt.Sprintf("10.0.0.%d", i+1)
		pods = append(pods, pod(name, "cache", "redis:8.0-alpine", ip, "redis", 6379, nil))
		answers[ip+":6379"] = middleware.RedisAnswer{State: "ok", Version: "8.0.1", EvictionPolicy: "allkeys-lru", LinkUp: true, Follows: []string{"cache-1.cache-headless.shop.svc:6379"}}
		numbers[ref(name)] = redisNumbers()
		ip = fmt.Sprintf("10.0.1.%d", i+1)
		pods = append(pods, pod(fmt.Sprintf("watch-%d", i), "watch", "redis:8.0-alpine", ip, "sentinel", 26379, nil))
		answers[ip+":26379"] = middleware.RedisAnswer{State: "ok", Follows: []string{"10.0.0.2:6379"}}
	}
	answers["10.0.0.2:6379"] = middleware.RedisAnswer{State: "ok", Version: "8.0.1", EvictionPolicy: "allkeys-lru", MaxClients: 10000, Primary: true, Offset: 1000, Replicas: map[string]int64{"10.0.0.1:6379": 1000, "cache-2.cache-headless.shop.svc.cluster.local:6379": 940}}
	slices.Reverse(pods)

	r := look(fakeNumbers{samples: numbers}, answers, true, pods...)
	want := "redis/shop/cache=ok[cache-1:redis:ok cache-0:redis:ok cache-2:redis:ok watch-0:sentinel:ok watch-1:sentinel:ok watch-2:sentinel:ok]"
	if got := summary(r); got != want {
		t.Fatalf("得到 %s\n要   %s", got, want)
	}
	primary, behind := r.Systems[0].Instances[0].Redis, r.Systems[0].Instances[2].Redis
	if !*primary.Primary || *primary.HitPct != 90 || *primary.EvictedPerMinute != 10 || *primary.CommandsPerSecond != 10 || *primary.MaxMemoryBytes != 400 || *primary.MaxConnections != 10000 || primary.EvictionPolicy != "allkeys-lru" || primary.Replication != nil {
		t.Errorf("主的读数 %+v", primary)
	}
	if behind.MaxConnections != nil {
		t.Errorf("它没有说最多接几个连接，却写着 %v", *behind.MaxConnections)
	}
	if behind.Replication == nil || !behind.Replication.LinkUp || behind.Replication.LagBytes == nil || *behind.Replication.LagBytes != 60 {
		t.Errorf("从的复制 %+v", behind.Replication)
	}
	if other := r.Systems[0].Instances[1].Redis.Replication; other == nil || other.LagBytes == nil || *other.LagBytes != 0 {
		t.Errorf("另一个从的复制 %+v", other)
	}
}

func TestLook_WhyThereAreNoNumbers(t *testing.T) {
	one := pod("cache-0", "cache", "redis:7", "10.0.0.1", "", 6379, nil)
	ok := fakeRedis{"10.0.0.1:6379": {State: "ok", Primary: true}}
	stopped, noPort := one, pod("cache-0", "cache", "redis:7", "10.0.0.1", "", 0, nil)
	stopped.Containers = slices.Clone(one.Containers)
	stopped.Containers[0].State = "waiting"
	tidb := pod("db-0", "db", "pingcap/tidb:v8.5.3", "10.0.0.9", "status", 10080, nil)
	up := func(value float64) fakeNumbers {
		return fakeNumbers{samples: map[middleware.PodRef][]middleware.Sample{ref("db-0"): {gauge(middleware.MetricUp, "", value)}}}
	}
	old := redisNumbers()
	for i := range old {
		old[i].At = testNow.Add(-5 * time.Minute)
	}
	for name, tc := range map[string]struct {
		pod        cluster.Pod
		numbers    fakeNumbers
		redis      fakeRedis
		collecting bool
		want       string
	}{
		"有数":              {one, fakeNumbers{samples: map[middleware.PodRef][]middleware.Sample{ref("cache-0"): redisNumbers()}}, ok, true, "ok"},
		"连得上，没有收到数":       {one, fakeNumbers{}, ok, true, "no_data"},
		"数停在五分钟前":         {one, fakeNumbers{samples: map[middleware.PodRef][]middleware.Sample{ref("cache-0"): old}}, ok, true, "no_data"},
		"连不上":             {one, fakeNumbers{}, fakeRedis{}, true, "unreachable"},
		"要密码":             {one, fakeNumbers{}, fakeRedis{"10.0.0.1:6379": {State: "needs_password"}}, true, "needs_password"},
		"库查不了":            {one, fakeNumbers{err: errors.New("down")}, ok, true, "unknown"},
		"采集关着":            {one, fakeNumbers{}, fakeRedis{}, false, "not_collected"},
		"没有在跑":            {stopped, fakeNumbers{}, ok, true, "not_running"},
		"没有声明端口":          {noPort, fakeNumbers{}, ok, true, "no_port"},
		"TiDB 抓不到":        {tidb, up(0), nil, true, "unreachable"},
		"TiDB 抓到了，没有要的指标": {tidb, up(1), nil, true, "no_data"},
		"PostgreSQL":      {pod("pg-0", "pg", "postgres:17", "10.0.0.5", "", 5432, nil), fakeNumbers{}, nil, true, "needs_account"},
	} {
		r := look(tc.numbers, tc.redis, tc.collecting, tc.pod)
		if len(r.Systems) != 1 || r.Systems[0].State != tc.want {
			t.Errorf("%s：得到 %s，要 %s", name, summary(r), tc.want)
			continue
		}
		if i := r.Systems[0].Instances[0]; tc.want != "ok" && (i.Connections != nil || i.MemoryBytes != nil) {
			t.Errorf("%s：没有数却写着 %+v", name, i)
		}
	}
}

// Operator 的 Pod 各归各的，按集群标签合成一套；跑完的备份、一次性任务不算；整个集群的容量只有当主的 PD 有
func TestLook_TiDBCluster(t *testing.T) {
	labels := map[string]string{"pingcap.com/cluster": "main"}
	backup := pod("backup-1", "backup-1", "pingcap/tidb-backup-manager:v2.0.1", "10.0.0.7", "", 0, map[string]string{"pingcap.com/managed-by": "tidb-operator"})
	dump := pod("dump-1", "dump", "mysql:8.4", "10.0.0.8", "mysql", 3306, nil)
	dump.Summary.OwnerKind = "Job"
	seen := gauge(middleware.MetricMemory, "", 5)
	numbers := map[middleware.PodRef][]middleware.Sample{
		ref("main-tidb-a"): {seen, gauge(middleware.MetricTiDBConnections, "", 14), counter(middleware.MetricTiDBQueries, "OK", 270), counter(middleware.MetricTiDBQueries, "Error", 30),
			counter(middleware.DurationCount, "", 300), counter(middleware.DurationSum, "", 3), counter(middleware.MetricTiDBErrors, "kv", 1), counter(middleware.MetricTiDBErrors, "planner", 29), counter(middleware.MetricTiDBErrors, "schema", 0)},
		ref("pd-a"): {seen, gauge(middleware.MetricPDRegions, middleware.PDRegionsMissingPeer, 0)},
		ref("pd-b"): {seen, gauge(middleware.MetricPDCluster, middleware.PDCapacity, 1000), gauge(middleware.MetricPDCluster, middleware.PDUsed, 40), gauge(middleware.MetricPDCluster, middleware.PDStoresUp, 3), gauge(middleware.MetricPDRegions, middleware.PDRegionsMissingPeer, 2)},
		ref("kv-a"): {seen, gauge(middleware.MetricTiKVStore, "capacity", 300), gauge(middleware.MetricTiKVStore, "available", 200), gauge(middleware.MetricTiKVStore, "used", 20)},
	}
	r := look(fakeNumbers{samples: numbers}, nil, true, backup, dump,
		pod("kv-a", "kv-a", "pingcap/tikv:v8.5.3", "10.0.0.4", "status", 20180, labels),
		pod("pd-a", "pd-a", "pingcap/pd:v8.5.3", "10.0.0.2", "client", 2379, labels),
		pod("pd-b", "pd-b", "pingcap/pd:v8.5.3", "10.0.0.3", "client", 2379, labels),
		pod("main-tidb-a", "main-tidb-a", "pingcap/tidb:v8.5.3", "10.0.0.1", "status", 10080, labels))
	if got, want := summary(r), "tidb/shop/main=ok[main-tidb-a:tidb:ok pd-a:pd:ok pd-b:pd:ok kv-a:tikv:ok]"; got != want {
		t.Fatalf("得到 %s\n要   %s", got, want)
	}
	s := r.Systems[0]
	if s.Storage == nil || s.Storage.CapacityBytes != 1000 || s.Storage.StoresUp != 3 || s.Storage.RegionsMissingPeer != 2 || s.Version != "v8.5.3" {
		t.Errorf("整个集群：%+v", s.Storage)
	}
	q := s.Instances[0].Queries
	if q == nil || *q.PerSecond != 1 || *q.FailedPerSecond != 0.1 || *q.AvgMs != 10 || fmt.Sprint(q.Errors) != "[{planner 29} {kv 1}]" {
		t.Errorf("语句：%+v", q)
	}
	if d := s.Instances[3].Disk; d == nil || d.AvailableBytes != 200 {
		t.Errorf("盘：%+v", d)
	}
}

// 刚换过主：旧的主还留着几分钟前的数，取最近的那一个，与谁排在前面无关
func TestLook_StorageFromTheLatestLeader(t *testing.T) {
	leader := func(capacity float64, ago time.Duration) []middleware.Sample {
		s := gauge(middleware.MetricPDCluster, middleware.PDCapacity, capacity)
		s.At = testNow.Add(-ago)
		return []middleware.Sample{s}
	}
	pd := func(name, ip string) cluster.Pod {
		return pod(name, name, "pingcap/pd:v8.5.3", ip, "client", 2379, map[string]string{"pingcap.com/cluster": "main"})
	}
	for name, tc := range map[string]struct {
		a, b time.Duration
		want float64
	}{
		"新的主排在后面": {2 * time.Minute, 20 * time.Second, 2000},
		"新的主排在前面": {20 * time.Second, 2 * time.Minute, 1000},
	} {
		r := look(fakeNumbers{samples: map[middleware.PodRef][]middleware.Sample{ref("pd-a"): leader(1000, tc.a), ref("pd-b"): leader(2000, tc.b)}}, nil, true, pd("pd-a", "10.0.0.2"), pd("pd-b", "10.0.0.3"))
		if len(r.Systems) != 1 || r.Systems[0].Storage == nil || r.Systems[0].Storage.CapacityBytes != tc.want {
			t.Errorf("%s：得到 %+v，要 %v", name, r.Systems, tc.want)
		}
	}
}

// 一个都没有与自动采集关着分得开：两种都没有一套，后一种不能当成「在看，没有」
func TestLook_SaysWhetherItIsCollecting(t *testing.T) {
	for _, collecting := range []bool{true, false} {
		if r := look(fakeNumbers{}, nil, collecting); r.Collecting != collecting || len(r.Systems) != 0 {
			t.Errorf("采集 %v：得到 %+v", collecting, r)
		}
	}
}

// 关着时一个都不连，库也不查
func TestLook_ConnectsToNothingWhenOff(t *testing.T) {
	r := NewWatcher(touched{t}, touched{t}, nil, AccountsAt{}, false).Look(context.Background(), []cluster.Pod{pod("cache-0", "cache", "redis:7", "10.0.0.1", "", 6379, nil)})
	if got := summary(r); got != "redis/shop/cache=not_collected[cache-0:redis:not_collected]" {
		t.Errorf("得到 %s", got)
	}
}

type touched struct{ t *testing.T }

func (f touched) RecentSamples(context.Context) (map[middleware.PodRef][]middleware.Sample, error) {
	f.t.Error("关着却去查了库")
	return nil, nil
}

func (f touched) UsualEvicted(context.Context) (map[middleware.PodRef]middleware.Usual, error) {
	return nil, nil
}

func (f touched) RecentCalls(context.Context) ([]middleware.Call, error) { return nil, nil }

func (f touched) AskRedis(_ context.Context, address string, _ *middleware.Account) middleware.RedisAnswer {
	f.t.Error("关着却去连了 " + address)
	return middleware.RedisAnswer{}
}

// Pod 上写着的密码、连接地址一样都不跟着报上去
func TestLook_ReportsNoSecretsOrAddresses(t *testing.T) {
	one := pod("cache-0", "cache", "redis:7", "10.0.0.1", "redis", 6379, map[string]string{"note": "placeholder-label"})
	one.Containers[0].Args = []string{"--requirepass", "placeholder-password"}
	one.Containers[0].Command = []string{"redis-server", "--masterauth", "placeholder-password"}
	one.Containers[0].Envs = []cluster.EnvVar{{Name: "REDIS_PASSWORD", Value: "placeholder-password"}}
	answers := fakeRedis{"10.0.0.1:6379": {State: "ok", Version: "7.4.0", Follows: []string{"alice:placeholder-password@10.0.0.9:6379"}, Replicas: map[string]int64{"10.0.0.8:6379": 1}}}
	raw, err := json.Marshal(look(fakeNumbers{samples: map[middleware.PodRef][]middleware.Sample{ref("cache-0"): redisNumbers()}}, answers, true, one))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"version":"7.4.0"`) {
		t.Fatalf("没有认出来：%s", raw)
	}
	for _, leaked := range []string{"placeholder", "alice", "10.0.0."} {
		if strings.Contains(string(raw), leaked) {
			t.Errorf("报上去的里面有 %q：%s", leaked, raw)
		}
	}
}

// slowNumbers 每查一次报一声，放行之前一直不答
type slowNumbers struct{ asked, release chan struct{} }

func (s slowNumbers) RecentSamples(context.Context) (map[middleware.PodRef][]middleware.Sample, error) {
	s.asked <- struct{}{}
	<-s.release
	return nil, nil
}

// 另起一路看，不拖住快照；一分钟里只看一次，上一次还没看完时不再开一路
func (s slowNumbers) UsualEvicted(context.Context) (map[middleware.PodRef]middleware.Usual, error) {
	return nil, nil
}

func (s slowNumbers) RecentCalls(context.Context) ([]middleware.Call, error) { return nil, nil }

func TestObserve_OnceAMinuteWithoutWaiting(t *testing.T) {
	numbers := slowNumbers{asked: make(chan struct{}, 9), release: make(chan struct{})}
	w := NewWatcher(numbers, fakeRedis{"10.0.0.1:6379": {State: "ok"}}, nil, AccountsAt{}, true)
	w.now = func() time.Time { return testNow } // 看的那一路用的；到没到时候由下面的 lookedAt 定
	pods := []cluster.Pod{pod("cache-0", "cache", "redis:7", "10.0.0.1", "", 6379, nil)}
	w.Observe(pods) // 库一直不答，也马上回来
	<-numbers.asked
	if w.Latest() != nil {
		t.Error("还没看完就有结果")
	}
	lookedAt := func(at time.Time) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.lookedAt = at
	}
	lookedAt(testNow.Add(-lookEvery))
	w.Observe(pods) // 到时候了，但上一次还没看完
	numbers.release <- struct{}{}
	for deadline := time.Now().Add(5 * time.Second); w.Latest() == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("看完了却没有结果")
		}
	}
	lookedAt(testNow)
	w.Observe(pods) // 看完了，还没到一分钟
	w.mu.Lock()
	again := w.busy
	w.mu.Unlock()
	if again || len(numbers.asked) != 0 {
		t.Fatal("一分钟里看了不止一次")
	}
	lookedAt(testNow.Add(-lookEvery))
	w.Observe(pods)
	<-numbers.asked
	numbers.release <- struct{}{}
}

// 各服务连了哪几处来自链路，采集关着时照样有；没有查成时说得出是没有查成，不是没有人用
func TestLook_WhoCalls(t *testing.T) {
	calls := []middleware.Call{{Namespace: "shop", Service: "checkout", System: "redis", Host: "cache", Port: "6379", Count: 9}}
	for _, collecting := range []bool{true, false} {
		got := look(fakeNumbers{calls: calls}, nil, collecting)
		if len(got.Calls) != 1 || got.Calls[0].Service != "checkout" || got.CallsAt == nil {
			t.Errorf("采集 %v：%+v，查的时刻 %v", collecting, got.Calls, got.CallsAt)
		}
	}
	if got := look(fakeNumbers{callsErr: context.DeadlineExceeded}, nil, true); got.CallsAt != nil {
		t.Errorf("没有查成却写了查的时刻 %v", got.CallsAt)
	}
	if got := NewWatcher(nil, fakeRedis{}, nil, AccountsAt{}, false).Look(context.Background(), nil); got.CallsAt != nil {
		t.Errorf("没有接存监控数据的库却写了查的时刻 %v", got.CallsAt)
	}
}

// 淘汰得不少时带上平时是多少；断了比查询回看的更久时，仍说得出最后一次收到数是什么时候
func TestLook_UsualAndLastSeen(t *testing.T) {
	samples := append([]middleware.Sample{counter(middleware.MetricRedisEvicted, "", 5000)}, redisNumbers()...)
	one := pod("cache-0", "cache", "redis:8", "10.0.0.1", "", 6379, nil)
	numbers := fakeNumbers{samples: map[middleware.PodRef][]middleware.Sample{ref("cache-0"): samples}, usual: map[middleware.PodRef]middleware.Usual{ref("cache-0"): {PerMinute: 7, Hours: 48}}}
	w := NewWatcher(numbers, fakeRedis{"10.0.0.1:6379": {State: middleware.StateOK}}, nil, AccountsAt{}, true)
	w.now = func() time.Time { return testNow }
	first := w.Look(context.Background(), []cluster.Pod{one}).Systems[0].Instances[0]
	if u := first.Redis.EvictedUsual; u == nil || u.PerMinute != 7 || first.LastSeenAt == nil {
		t.Fatalf("平时 %+v，最后一次 %v", u, first.LastSeenAt)
	}
	w.numbers, w.redis = fakeNumbers{}, fakeRedis{}
	later := w.Look(context.Background(), []cluster.Pod{one}).Systems[0].Instances[0]
	if later.State != middleware.StateUnreachable || later.LastSeenAt == nil || !later.LastSeenAt.Equal(*first.LastSeenAt) {
		t.Errorf("断了之后 %s，最后一次 %v", later.State, later.LastSeenAt)
	}
}
