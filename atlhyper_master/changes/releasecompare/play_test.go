package releasecompare_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/service/query"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const playCluster = "c1"

// playApp 一个工作负载与它背后的服务：每分钟多少请求、多慢、错多少，按放到第几分钟变
type playApp struct {
	ns, name string
	image    string
	perMin   func(m int) float64
	ms       func(m int) float64
	errPct   func(m int) float64
	// usual 发布那一刻记下的平时范围（nil = 照平时的：错误率 1%、P99 200 毫秒）；untraced 没有链路
	usual    func(m int) []model.ServiceMetricRange
	untraced bool
	// calls 不为 nil 时不按上面几项：第 m 分钟的每个请求各用了几毫秒
	calls func(m int) []float64
	// ops 不为 nil 时由它们合起来：各接口第 m 分钟几个请求、各用几毫秒；另外给得出各接口的统计
	ops []playOp
	// swapped 最近一版第几分钟换完（K8s 写在 Deployment 的状态里）；0 = 没报状态（旧版 Agent），看不出什么时候换完
	swapped int
	// held 只换了一个副本就停着（先放一成），第几分钟才全放开；0 = 不停
	held int
}

// playOp 一个接口
type playOp struct {
	name       string
	perMin, ms func(m int) float64
	// even 快慢差得不多：一成的请求慢一半，没有更慢的
	even bool
	// calls 不为 nil 时不按上面几项：第 m 分钟的每个请求各用了几毫秒
	calls func(m int) []float64
}

// requests 第 m 分钟的请求里的 part 成
func (op playOp) requests(m int, part float64) []share {
	if op.calls != nil {
		var all []share
		for _, ms := range op.calls(m) {
			all = append(all, share{ms, part})
		}
		return all
	}
	n := part * op.perMin(m)
	if op.even {
		return []share{{op.ms(m), n * .9}, {op.ms(m) * 1.5, n * .1}}
	}
	return spread(op.ms(m), n)
}

// mixed 服务的请求数由各接口加起来
func (a *playApp) mixed() *playApp {
	a.perMin = func(m int) (n float64) {
		for _, op := range a.ops {
			n += count(op.requests(m, 1))
		}
		return n
	}
	return a
}

func steady(v float64) func(int) float64 { return func(int) float64 { return v } }

// between 第 from 到 to 分钟（不含）是 in，其余是 out
func between(from, to int, in, out float64) func(int) float64 {
	return func(m int) float64 {
		if m >= from && m < to {
			return in
		}
		return out
	}
}

func app(name string) *playApp {
	return &playApp{ns: "shop", name: name, image: name + ":v0", perMin: steady(20), ms: steady(40), errPct: steady(0)}
}

func (a *playApp) slow(from, to int) *playApp { a.ms = between(from, to, 150, 40); return a }
func (a *playApp) fails(from, to int) *playApp {
	a.errPct = between(from, to, 8, 0)
	return a
}

// play 把一段时间一分钟一分钟放过去：收快照 → 记变更 → 看发布之后怎么样
type play struct {
	t     testing.TB
	t0    time.Time
	min   int
	apps  []*playApp
	db    *database.DB
	store *memory.MemoryStore
	rec   *changes.ChangeRecorder
	watch *releasecompare.Watcher
	q     *query.QueryService

	mu       sync.Mutex
	asked    []command.TimeWindow
	inFlight int
	atOnce   int
	down     func(m int) bool // 这一分钟查不到
	stopped  func(m int) bool // 这一分钟主控没在跑
	ahead    time.Duration    // 主控的钟比集群快多少
	history  int              // 主控存着几天的按小时的统计
	stuck    int              // 从第几分钟起 Station 的服务统计取不到、一直是那时的（0 = 没有）
}

func newPlay(t testing.TB, apps ...*playApp) *play {
	t.Helper()
	p := &play{t: t, history: 8, t0: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC), apps: apps, db: sqlitetest.Open(t), store: memory.NewMemoryStore(1000*time.Hour, 1000*time.Hour)}
	repo.Init(p.db, sqlite.NewDialect())
	if err := p.store.UpdateHeartbeat(playCluster, "test"); err != nil {
		t.Fatal(err)
	}
	p.q = query.NewQueryService(query.QueryServiceDeps{Store: p.store, AIOpsEngine: calmEngine{p: p}, ChangeEventRepo: p.db.ChangeEvents, SLORepo: p.db.SLO, AdminRepos: query.AdminRepos{Command: p.db.Command}, Now: p.now})
	p.restart()
	return p
}

// restart 主控重启：内存里的都没了，库还在
func (p *play) restart() {
	p.rec = changes.NewChangeRecorder(p.store, p.db.ChangeEvents).WithReleaseBaselines(releasecompare.NewReleaseBaselines(p, p))
	p.watch = releasecompare.NewReleaseWatcher(releasecompare.WatchDeps{Releases: p.db.ChangeEvents, Clusters: p.store, APM: p, Hours: p, Now: func() time.Time { return p.now().Add(p.ahead) }})
}

func (p *play) at(m int) time.Time { return p.t0.Add(time.Duration(m) * time.Minute) }

// now 每分钟的第 10 秒收到快照
func (p *play) now() time.Time { return p.at(p.min).Add(10 * time.Second) }

// ship 这几个换成同一个版本
func (p *play) ship(version string, names ...string) {
	for _, a := range p.apps {
		if slices.Contains(names, a.name) {
			a.image = a.name + ":" + version
		}
	}
}

// until 放到第 m 分钟（含）
func (p *play) until(m int) *play {
	for ; p.min < m; p.min++ {
		p.step(p.min + 1)
	}
	return p
}

func (p *play) step(m int) {
	was := p.min
	p.min = m
	defer func() { p.min = was }()
	if err := p.store.SetSnapshot(playCluster, p.snapshot()); err != nil {
		p.t.Fatal(err)
	}
	if p.stopped != nil && p.stopped(m) {
		return
	}
	p.rec.OnSnapshot(playCluster)
	p.watch.CheckReleases(context.Background())
}

func (p *play) snapshot() *cluster.ClusterSnapshot {
	stats := p.now()
	if p.stuck > 0 && p.min > p.stuck {
		stats = p.at(p.stuck)
	}
	snap := &cluster.ClusterSnapshot{ClusterID: playCluster, FetchedAt: p.now(), OTel: &cluster.OTelSnapshot{APMServicesAt: stats, Freshness: &cluster.SignalFreshness{MetricsAt: p.now()}}}
	for _, a := range p.apps {
		d := cluster.Deployment{
			Summary:  cluster.DeploymentSummary{Name: a.name, Namespace: a.ns, Replicas: 1},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: a.image}}},
		}
		if a.swapped > 0 || a.held > 0 {
			p.swap(&d, a)
		}
		snap.Deployments = append(snap.Deployments, d)
	}
	for _, a := range p.apps {
		if !a.untraced {
			snap.OTel.ServiceWorkloads = append(snap.OTel.ServiceWorkloads, apm.ServiceWorkload{Namespace: a.ns, Service: a.name, Workload: a.name, LastSeen: p.now()})
		}
	}
	snap.OTel.APMServices = p.stats(stats.Add(-apm.SnapshotWindow), stats)
	snap.OTel.APMOperations = p.operations(stats.Add(-apm.SnapshotWindow), stats)
	snap.OTel.APMTopology = &apm.Topology{}
	for _, s := range snap.OTel.APMServices {
		snap.OTel.APMTopology.Nodes = append(snap.OTel.APMTopology.Nodes, apm.TopologyNode{Id: apm.ServiceNodeID(s.Namespace, s.Name, ""), Name: s.Name, Namespace: s.Namespace, Type: "service", SuccessRate: 1})
	}
	return snap
}

// swap 四个副本一个个换：换的时候写正在换，换完了写什么时候换完的
func (p *play) swap(d *cluster.Deployment, a *playApp) {
	want := int32(4)
	d.Spec.Replicas = &want
	d.Summary.Replicas, d.Summary.Updated, d.Summary.Available = want, want, want
	progress := cluster.DeploymentCondition{Type: "Progressing", Status: "True", Reason: "NewReplicaSetAvailable", LastUpdateTime: p.t0}
	switch {
	case a.image == a.name+":v0":
	case p.now().Before(p.at(a.held)):
		d.Summary.Paused, d.Summary.Updated, progress.Reason, progress.LastUpdateTime = true, 1, "DeploymentPaused", p.now()
	case p.now().Before(p.at(a.swapped)):
		d.Summary.Updated, progress.Reason, progress.LastUpdateTime = 2, "ReplicaSetUpdated", p.now()
	default:
		progress.LastUpdateTime = p.at(a.swapped)
	}
	d.Status = cluster.DeploymentStatus{Replicas: want, UpdatedReplicas: d.Summary.Updated, AvailableReplicas: want, Conditions: []cluster.DeploymentCondition{progress}}
}

// share n 个请求各用 ms 毫秒
type share struct{ ms, n float64 }

// spread n 个请求里 90% 是 ms、8% 是 1.5 倍、2% 是 3 倍
func spread(ms, n float64) []share {
	return []share{{ms, n * .9}, {ms * 1.5, n * .08}, {ms * 3, n * .02}}
}

// each 这段时间里的每一分钟，与它有几成落在里面
func (p *play) each(from, to time.Time, visit func(m int, part float64)) {
	for m := int(math.Floor(from.Sub(p.t0).Minutes())); p.at(m).Before(to); m++ {
		visit(m, float64(earliest(to, p.at(m+1)).Sub(latest(from, p.at(m))))/float64(time.Minute))
	}
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// requests 一个工作负载这段时间里的请求：各用几毫秒、失败几个
func (p *play) requests(a *playApp, from, to time.Time) (all []share, failed float64) {
	p.each(from, to, func(m int, part float64) {
		switch {
		case a.calls != nil:
			for _, ms := range a.calls(m) {
				all = append(all, share{ms, part})
			}
		case a.ops != nil:
			for _, op := range a.ops {
				all = append(all, op.requests(m, part)...)
			}
		default:
			n := part * a.perMin(m)
			all, failed = append(all, spread(a.ms(m), n)...), failed+n*a.errPct(m)/100
		}
	})
	return all, failed
}

func count(all []share) (n float64) {
	for _, s := range all {
		n += s.n
	}
	return n
}

func quantile(all []share, q float64) float64 {
	sorted := slices.SortedFunc(slices.Values(all), func(x, y share) int { return cmp.Compare(x.ms, y.ms) })
	total, seen := count(sorted), 0.0
	for _, s := range sorted {
		if seen += s.n; seen >= q*total {
			return s.ms
		}
	}
	return sorted[len(sorted)-1].ms
}

// stats 这段时间里各服务的统计
func (p *play) stats(from, to time.Time) []apm.APMService {
	out := []apm.APMService{}
	for _, a := range p.apps {
		if a.untraced {
			continue
		}
		all, failed := p.requests(a, from, to)
		total := count(all)
		if int64(total) == 0 {
			continue
		}
		out = append(out, apm.APMService{Namespace: a.ns, Name: a.name, SpanCount: int64(total), ErrorCount: int64(failed), SuccessRate: 1 - failed/total,
			RPS: total / to.Sub(from).Seconds(), P50Ms: quantile(all, .5), P95Ms: quantile(all, .95), P99Ms: quantile(all, .99)})
	}
	return out
}

// eachOperation 各接口这段时间里的请求；没给接口的服务只有一个
func (p *play) eachOperation(a *playApp, from, to time.Time, visit func(name string, all []share, failed float64)) {
	if a.ops == nil {
		all, failed := p.requests(a, from, to)
		visit("GET /", all, failed)
		return
	}
	for _, op := range a.ops {
		var all []share
		p.each(from, to, func(m int, part float64) { all = append(all, op.requests(m, part)...) })
		visit(op.name, all, 0)
	}
}

// operations 快照里的各接口
func (p *play) operations(from, to time.Time) (out []apm.OperationStats) {
	for _, a := range p.apps {
		if a.ops == nil {
			continue
		}
		p.eachOperation(a, from, to, func(name string, all []share, failed float64) {
			if n := math.Round(count(all)); n > 0 {
				out = append(out, apm.OperationStats{Namespace: a.ns, ServiceName: a.name, OperationName: name, SpanCount: int64(n), ErrorCount: int64(failed),
					P50Ms: quantile(all, .5), P95Ms: quantile(all, .95), P99Ms: quantile(all, .99)})
			}
		})
	}
	return out
}

// hourStats 一个小时的合计，存成主控存着的样子
func hourStats(all []share, failed float64) apm.RequestStats {
	counts, sum, lo, hi := map[uint16]float64{}, 0.0, math.Inf(1), 0.0
	for _, s := range all {
		counts[apm.LatencyBucketOf(uint64(s.ms*1e6))] += s.n
		sum, lo, hi = sum+s.ms*s.n, min(lo, s.ms), max(hi, s.ms)
	}
	buckets := slices.Sorted(maps.Keys(counts))
	numbers, total := make([]uint64, len(buckets)), uint64(0)
	for i, b := range buckets {
		numbers[i] = uint64(math.Ceil(counts[b]))
		total += numbers[i]
	}
	encoded, err := apm.EncodeLatencyCounts(buckets, numbers)
	if err != nil {
		panic(err)
	}
	return apm.RequestStats{Count: int64(total), Errors: int64(failed), SumNs: uint64(sum * 1e6), MinNs: uint64(lo * 1e6), MaxNs: uint64(hi * 1e6), Latency: encoded}
}

// stored 主控存着这个小时没有：还没过完的没有；历史从 since 起
func (p *play) stored(hour time.Time) bool {
	return !p.now().Before(hour.Add(time.Hour)) && !hour.Before(p.t0.Add(-time.Duration(p.history)*24*time.Hour))
}

// ServicesHour 主控存着的一个小时里各服务的
func (p *play) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	if !p.stored(hour) {
		return nil, nil
	}
	out := &cluster.ServicesHour{}
	for _, a := range p.apps {
		if all, failed := p.requests(a, hour, hour.Add(time.Hour)); count(all) > 0 {
			out.Services = append(out.Services, apm.HourService{Hour: hour.Unix(), Name: a.name, Namespace: a.ns, RequestStats: hourStats(all, failed)})
		}
	}
	return out, nil
}

// OperationsHour 主控存着的一个小时里各接口的
func (p *play) OperationsHour(_ context.Context, _ string, hour time.Time) (out []apm.HourOperation, ok bool, err error) {
	if !p.stored(hour) {
		return nil, false, nil
	}
	for _, a := range p.apps {
		p.eachOperation(a, hour, hour.Add(time.Hour), func(name string, all []share, failed float64) {
			if count(all) > 0 {
				out = append(out, apm.HourOperation{Hour: hour.Unix(), Namespace: a.ns, Service: a.name, Operation: name, RequestStats: hourStats(all, failed)})
			}
		})
	}
	return out, true, nil
}

// RunInto Station 查 ClickHouse
func (p *play) RunInto(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration, out any) error {
	w := q.(command.QueryTracesParams)
	p.mu.Lock()
	p.asked = append(p.asked, w.TimeWindow)
	p.inFlight++
	p.atOnce = max(p.atOnce, p.inFlight)
	p.mu.Unlock()
	defer func() { p.mu.Lock(); p.inFlight--; p.mu.Unlock() }()
	if w.SubAction != command.TraceListServices {
		return fmt.Errorf("没想到会查 %s", w.SubAction)
	}
	if p.down != nil && p.down(p.min) {
		return errors.New("station down")
	}
	from, err1 := time.Parse(time.RFC3339, w.StartTime)
	to, err2 := time.Parse(time.RFC3339, w.EndTime)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	b, err := json.Marshal(p.stats(from, to))
	*(out.(*json.RawMessage)) = b
	return err
}

func (p *play) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return p.store.GetSnapshot(playCluster)
}

// ServiceUsualRanges 平时的范围
func (p *play) ServiceUsualRanges(_ context.Context, _, ns, name string, _ *string) ([]model.ServiceMetricRange, error) {
	for _, a := range p.apps {
		if a.ns == ns && a.name == name && a.usual != nil {
			return a.usual(p.min), nil
		}
	}
	return []model.ServiceMetricRange{{Metric: "apm_error_rate", High: 1}, {Metric: aiops.MetricAPMP99Latency, High: 200}}, nil
}

// rows 变更页与总览看到的行，新的在前
func (p *play) rows() []model.ChangeRow {
	p.t.Helper()
	got, err := p.q.ListChangeRows(context.Background(), model.ChangeListQuery{ClusterID: playCluster, From: p.now().Add(-24 * time.Hour), To: p.now().Add(time.Second), Kinds: []string{changes.KindRollout}, Limit: 50})
	if err != nil {
		p.t.Fatal(err)
	}
	body, err := json.Marshal(got)
	if err != nil {
		p.t.Fatal(err)
	}
	contract.AssertValid(p.t, http.MethodGet, "/api/v2/changes", http.StatusOK, body)
	return got.Rows
}

// said 各行写的，新的在前
func (p *play) said() []string {
	out := []string{}
	for _, r := range p.rows() {
		out = append(out, sayAfter(r.After))
	}
	return out
}

func (p *play) want(m int, rows ...string) {
	p.t.Helper()
	p.until(m)
	if got := p.said(); !slices.Equal(got, rows) {
		p.t.Errorf("第 %d 分钟：\n写的 %q\n要写 %q", m, got, rows)
	}
}

// sayAfter 「几个服务 | 情形/哪一样 几个 点名 几分钟」；有黄色时末尾加 !
func sayAfter(a *model.ReleaseAfter) string {
	if a == nil {
		return "-"
	}
	parts := []string{}
	for _, p := range a.Parts {
		s := p.State
		if p.Kind != "" {
			s += "/" + p.Kind
		}
		if p.Count != a.Services {
			s += fmt.Sprintf(" x%d", p.Count)
		}
		if len(p.Names) > 0 {
			s += " " + strings.Join(p.Names, ",")
		}
		if p.More > 0 {
			s += fmt.Sprintf(" +%d", p.More)
		}
		if p.Failed > 0 {
			s += fmt.Sprintf(" (%d)", p.Failed)
		}
		if p.Minutes > 0 {
			s += fmt.Sprintf(" @%d", p.Minutes)
		}
		parts = append(parts, s)
	}
	out := fmt.Sprintf("%d | %s", a.Services, strings.Join(parts, "; "))
	if a.Tone == model.ToneWarn {
		out += " !"
	}
	return out
}
