package middlewaretroubles

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/middleware/middlewarehealth"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

// 检测那边要的接口由它满足
var _ alertcond.MiddlewareSource = (*Watcher)(nil)

const cacheID, tidbID = "redis/shop/cache", "tidb/shop/orders"

// bench 一个集群里的几套中间件，时刻由测试拨
type bench struct {
	w       *Watcher
	at      time.Time
	offline bool
	silent  bool // Station 没有报
	stopped bool // Station 不再看了，送来的一直是旧的
	off     bool // 自动采集关着
	checked time.Time
	systems []middleware.System
	rows    map[string]string
	broken  bool // 存不了、读不了
}

func newBench(systems ...middleware.System) *bench {
	b := &bench{at: time.Date(2026, 1, 8, 4, 0, 0, 0, time.UTC), systems: systems, rows: map[string]string{}}
	b.restart()
	return b
}

func (b *bench) restart() {
	b.w = NewWatcher(b, b, b)
	b.w.now = func() time.Time { return b.at }
}

func (b *bench) ListAgents() ([]agentmodel.AgentInfo, error) {
	status := agentmodel.StatusOnline
	if b.offline {
		status = agentmodel.StatusOffline
	}
	return []agentmodel.AgentInfo{{ClusterID: "c1", Status: status}}, nil
}

func (b *bench) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	if b.silent {
		return &cluster.ClusterSnapshot{}, nil
	}
	if !b.stopped {
		b.checked = b.at
	}
	return &cluster.ClusterSnapshot{Middleware: &middleware.Report{CheckedAt: b.checked, Collecting: !b.off, Systems: b.systems}}, nil
}

func (b *bench) GetByPrefix(_ context.Context, prefix string) (out []*database.Setting, err error) {
	if b.broken {
		return nil, errors.New("库锁着")
	}
	for k, v := range b.rows {
		if strings.HasPrefix(k, prefix) {
			out = append(out, &database.Setting{Key: k, Value: v})
		}
	}
	return out, nil
}

func (b *bench) Set(_ context.Context, s *database.Setting) error {
	if b.broken {
		return errors.New("库锁着")
	}
	b.rows[s.Key] = s.Value
	return nil
}

func (b *bench) Delete(_ context.Context, key string) error { delete(b.rows, key); return nil }

// after 过了这么久（30 秒一轮），最后一轮报了什么：编号、轻重、哪几样
func (b *bench) after(d time.Duration) string {
	text := ""
	for end := b.at.Add(d); b.at.Before(end); {
		b.at = b.at.Add(30 * time.Second)
		text = said(b.w.MiddlewareTroubles().All())
	}
	return text
}

func said(list []aiops.MachineTrouble) string {
	var out []string
	for _, t := range list {
		var codes []string
		for _, f := range t.Middleware.Findings {
			codes = append(codes, f.Code)
		}
		out = append(out, t.Target+" "+t.Severity+" "+strings.Join(codes, "+"))
	}
	return strings.Join(out, "，")
}

func (b *bench) over(id string) string {
	over, known := b.w.MiddlewareTroubles().Over(aiops.DetectorMiddlewareTrouble, "c1", id)
	if !known {
		return "说不出"
	}
	return "好了" + over
}

func num(v float64) *float64 { return &v }

// cache 一个设了 100 MB 上限、不会淘汰的 Redis，占着几成
func cache(pct float64) middleware.System {
	at := time.Date(2026, 1, 8, 3, 59, 0, 0, time.UTC)
	return middleware.System{ID: cacheID, Kind: middleware.KindRedis, Namespace: "shop", Name: "cache", State: middleware.StateOK, Instances: []middleware.Instance{{
		Pod: "cache-0", Role: middleware.RoleRedis, State: middleware.StateOK, LastSeenAt: &at, MemoryBytes: num(pct * 1e6), Connections: num(10),
		Redis: &middleware.RedisReading{EvictionPolicy: "noeviction", MaxMemoryBytes: num(100e6), MaxConnections: num(10000), RejectedConnections: num(0)}}}}
}

func tidb(missing, down int) middleware.System {
	at := time.Date(2026, 1, 8, 3, 59, 0, 0, time.UTC)
	return middleware.System{ID: tidbID, Kind: middleware.KindTiDB, Namespace: "shop", Name: "orders", State: middleware.StateOK,
		Instances: []middleware.Instance{{Pod: "orders-pd-0", Role: middleware.RolePD, State: middleware.StateOK, LastSeenAt: &at}},
		Storage:   &middleware.TiDBStorage{CapacityBytes: 1e12, UsedBytes: 1e11, StoresUp: 1, RegionsMissingPeer: missing, StoresDown: down}}
}

func expect(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s：得到 %q，要 %q", what, got, want)
	}
}

// 连着五分钟才说；一闪而过的不说；黄的变红再满五分钟升一档；没有了接着看，不当场忘掉
func TestWatch_HoldsThenTells(t *testing.T) {
	b := newBench(cache(50))
	expect(t, "好好的", b.after(time.Minute), "")
	b.systems = []middleware.System{cache(85)}
	expect(t, "四分钟", b.after(4*time.Minute), "")
	b.systems = []middleware.System{cache(60)}
	expect(t, "闪了一下", b.after(time.Minute), "")
	b.systems = []middleware.System{cache(85)}
	expect(t, "重新算", b.after(4*time.Minute), "")
	expect(t, "满五分钟", b.after(2*time.Minute), cacheID+" medium memory_full")
	b.systems = []middleware.System{cache(97)}
	expect(t, "刚过红线", b.after(3*time.Minute), cacheID+" medium memory_full")
	expect(t, "红的满五分钟", b.after(3*time.Minute), cacheID+" high memory_full")
	b.systems = []middleware.System{cache(60)}
	expect(t, "降下来", b.after(30*time.Second), "")
	expect(t, "降下来", b.over(cacheID), "好了")
	b.systems = []middleware.System{cache(85)}
	expect(t, "没有满十分钟又上去，接着说", b.after(30*time.Second), cacheID+" medium memory_full")
	b.systems = []middleware.System{cache(60)}
	b.after(11 * time.Minute)
	b.systems = []middleware.System{cache(85)}
	expect(t, "好够了再上去，重新等", b.after(time.Minute), "")
}

// 头一次看见就是黄的不说，主控重启之后也一样；变红了说；好过一阵再黄的说
func TestWatch_AlwaysSo(t *testing.T) {
	b := newBench(tidb(40, 0))
	expect(t, "只有一个存储节点，一直少副本", b.after(time.Hour), "")
	b.restart()
	expect(t, "主控重启", b.after(time.Hour), "")
	b.systems = []middleware.System{tidb(45, 1)}
	expect(t, "变坏了", b.after(6*time.Minute), tidbID+" high stores_down")
	b.systems = []middleware.System{tidb(45, 0)}
	expect(t, "回到平时", b.after(time.Minute), "")
	expect(t, "回到平时", b.over(tidbID), "好了")
	b.systems = []middleware.System{tidb(0, 0)}
	b.after(11 * time.Minute)
	b.systems = []middleware.System{tidb(9, 0)}
	expect(t, "补齐过之后又少了", b.after(6*time.Minute), tidbID+" medium replicas_missing")
	expect(t, "头一次看见就是红的", newBench(cache(98)).after(6*time.Minute), cacheID+" high memory_full")
}

// 头一次看的时候数还没有到齐：之后到的那几样也算一直就这样
func TestWatch_LearnsWhenTheNumbersArrive(t *testing.T) {
	early := tidb(0, 0)
	early.Storage = nil
	b := newBench(early)
	b.after(2 * time.Minute)
	b.systems = []middleware.System{tidb(40, 0)}
	expect(t, "容量的数晚到", b.after(time.Hour), "")
	b = newBench(early)
	b.after(time.Hour)
	b.systems = []middleware.System{tidb(40, 0)}
	expect(t, "看了很久都没有，后来才少的", b.after(6*time.Minute), tidbID+" medium replicas_missing")
}

// 在说的时候主控重启：接着说，不用重新等，从什么时候起也还记得
func TestWatch_RemembersAcrossRestart(t *testing.T) {
	b := newBench(cache(50))
	b.after(time.Minute)
	began := b.at.Add(30 * time.Second)
	b.systems = []middleware.System{cache(85)}
	b.after(6 * time.Minute)
	b.restart()
	b.at = b.at.Add(30 * time.Second)
	list := b.w.MiddlewareTroubles().All()
	if said(list) != cacheID+" medium memory_full" || !list[0].Since.Equal(began) {
		t.Errorf("重启之后 %q，从 %v 起，要 %v", said(list), list, began)
	}
	b.restart()
	b.broken = true
	expect(t, "库读不了", b.after(30*time.Second), "")
	expect(t, "库读不了", b.over(cacheID), "说不出")
}

// 原来连得上的才说连不上；一开始就连不上的、要密码的、Pod 没有在跑的不说
func TestWatch_Unreachable(t *testing.T) {
	state := func(s string, seen bool) middleware.System {
		one := cache(50)
		one.Instances[0].State, one.Instances[0].Redis, one.Instances[0].MemoryBytes, one.Instances[0].Connections = s, nil, nil, nil
		if !seen {
			one.Instances[0].LastSeenAt = nil
		}
		return one
	}
	for name, one := range map[string]middleware.System{"一开始就连不上": state(middleware.StateUnreachable, false), "要密码": state(middleware.StateNeedsPassword, false),
		"要账号": state(middleware.StateNeedsAccount, false), "没有在跑": state(middleware.StateNotRunning, true)} {
		expect(t, name, newBench(one).after(time.Hour), "")
	}
	b := newBench(cache(50))
	b.after(time.Minute)
	b.systems = []middleware.System{state(middleware.StateUnreachable, true)}
	expect(t, "四分钟", b.after(4*time.Minute), "")
	expect(t, "满五分钟", b.after(2*time.Minute), cacheID+" medium unreachable")
	b.systems = []middleware.System{state(middleware.StateUnreachable, false)}
	expect(t, "Station 重启之后不记得它连得上过，已经说了的接着说", b.after(time.Minute), cacheID+" medium unreachable")
	b.systems = []middleware.System{state(middleware.StateNotRunning, true)}
	expect(t, "Pod 又没有了", b.after(time.Minute), "")
	expect(t, "Pod 又没有了，不当成好了", b.over(cacheID), "说不出")
	b.systems = []middleware.System{state(middleware.StateNeedsPassword, true)}
	b.after(time.Minute)
	expect(t, "连得上了，只是要密码", b.over(cacheID), "好了")
}

// 换了密码、放在 Secret 里的没有跟着换：原来收得到的才说，从来没有通过的只在页面上写；重启之后收到数了才算好
func TestWatch_AccountStopped(t *testing.T) {
	const id = "postgresql/shop/orders"
	at := time.Date(2026, 1, 8, 3, 59, 0, 0, time.UTC)
	state := func(s string, seen bool) []middleware.System {
		one := middleware.System{ID: id, Kind: middleware.KindPostgreSQL, Namespace: "shop", Name: "orders", Instances: []middleware.Instance{{Pod: "orders-0", Role: middleware.RolePostgreSQL, State: s}}}
		if seen {
			one.Instances[0].LastSeenAt = &at
		}
		return []middleware.System{one}
	}
	expect(t, "从来没有通过", newBench(state(middleware.StateAccountRejected, false)...).after(time.Hour), "")
	b := newBench(state(middleware.StateOK, true)...)
	b.after(time.Minute)
	b.systems = state(middleware.StateAccountRejected, true)
	expect(t, "满五分钟", b.after(6*time.Minute), id+" medium account_stopped")
	b.systems = state(middleware.StateAccountRejected, false)
	expect(t, "Station 重启之后不记得它收得到过", b.after(time.Minute), id+" medium account_stopped")
	b.systems = state(middleware.StateNeedsRestart, true)
	expect(t, "改对了、还没有重启", b.after(20*time.Minute)+b.over(id), "说不出")
	b.systems = state(middleware.StateOK, true)
	expect(t, "有数了", b.after(time.Minute)+b.over(id), "好了")
	b.systems = state(middleware.StateAccountRejected, true)
	b.after(6 * time.Minute)
	b.systems = state(middleware.StateNeedsAccount, true)
	expect(t, "不给账号了", b.after(time.Minute)+b.over(id), "好了")
}

// 从的落后很久只标在页面上
func TestWatch_BehindIsOnPageOnly(t *testing.T) {
	seconds := func(v int64) *int64 { return &v }
	one := cache(50)
	one.Instances[0].Redis = nil
	b := newBench(one)
	b.after(time.Minute)
	one.Instances[0].Database = &middleware.DatabaseReading{Replication: &middleware.Replication{LinkUp: true, LagSeconds: seconds(900), BehindFor: seconds(3000)}}
	if status := middlewarehealth.Judge(&one).Status.Code; status != "behind" {
		t.Fatalf("页面上是 %s", status)
	}
	expect(t, "落后很久", b.after(time.Hour), "")
}

// 看不到的时候不当成好了，也不当成坏了；关了自动采集、集群里没有了的写明
func TestWatch_CannotTell(t *testing.T) {
	b := newBench(cache(50))
	b.after(time.Minute)
	b.systems = []middleware.System{cache(85)}
	b.after(6 * time.Minute)
	b.offline = true
	expect(t, "集群离线", b.after(20*time.Minute)+b.over(cacheID), "说不出")
	b.offline, b.silent = false, true
	expect(t, "Station 没有报", b.after(20*time.Minute)+b.over(cacheID), "说不出")
	b.silent, b.stopped = false, true
	expect(t, "送来的一直是旧的", b.after(20*time.Minute)+b.over(cacheID), "说不出")
	b.stopped = false
	one := cache(50)
	one.Instances[0].State, one.Instances[0].MemoryBytes, one.Instances[0].Redis = middleware.StateNoData, nil, nil
	b.systems = []middleware.System{one}
	expect(t, "没有收到数", b.after(20*time.Minute)+b.over(cacheID), "说不出")
	b.off = true
	expect(t, "自动采集关了", b.over(cacheID), "好了"+aiops.ItemOverQuiet)
	b.off, b.systems = false, nil
	expect(t, "刚不见", b.after(2*time.Minute)+b.over(cacheID), "说不出")
	expect(t, "不在集群里了", b.after(5*time.Minute)+b.over(cacheID), "好了"+aiops.ItemOverGone)
	if len(b.rows) != 0 {
		t.Errorf("没有了的不留着：%v", b.rows)
	}
}

// 一套里几样不对、几个实例都不对：还是一件；几样各写一次，几个实例的写最要紧的那个
func TestWatch_OneThingPerSystem(t *testing.T) {
	b := newBench(cache(50))
	b.after(time.Minute)
	one := cache(85)
	second := cache(99).Instances[0]
	second.Pod, second.Connections = "cache-1", num(9000)
	one.Instances = append(one.Instances, second)
	b.systems = []middleware.System{one}
	expect(t, "两样", b.after(6*time.Minute), cacheID+" high memory_full+connections_full")
	f := b.w.MiddlewareTroubles().All()[0].Middleware.Findings[0]
	if f.Pod != "cache-1" || f.Instances != 2 || *f.Pct != 99 {
		t.Errorf("内存那一样 %+v", f)
	}
	replaced := cache(99)
	replaced.Instances[0].Pod = "cache-7c9f"
	b.systems = []middleware.System{replaced}
	expect(t, "换了实例", b.after(30*time.Second), cacheID+" high memory_full")
}
