package releasecompare_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/datahub/memory"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/releasecompare"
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
	// swapped 最近一版第几分钟换完（K8s 写在 Deployment 的状态里）；0 = 没报状态（旧版 Agent），看不出什么时候换完
	swapped int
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
	stuck    int              // 从第几分钟起 Station 的服务统计取不到、一直是那时的（0 = 没有）
}

func newPlay(t testing.TB, apps ...*playApp) *play {
	t.Helper()
	p := &play{t: t, t0: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC), apps: apps, db: sqlitetest.Open(t), store: memory.NewMemoryStore(1000*time.Hour, 1000*time.Hour, 1000*time.Hour)}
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
	p.watch = releasecompare.NewReleaseWatcher(releasecompare.WatchDeps{Releases: p.db.ChangeEvents, Clusters: p.store, APM: p, Now: func() time.Time { return p.now().Add(p.ahead) }})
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
	snap := &cluster.ClusterSnapshot{ClusterID: playCluster, FetchedAt: p.now(), OTel: &cluster.OTelSnapshot{APMServicesAt: stats}}
	for _, a := range p.apps {
		d := cluster.Deployment{
			Summary:  cluster.DeploymentSummary{Name: a.name, Namespace: a.ns, Replicas: 1},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: a.image}}},
		}
		if a.swapped > 0 {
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
	case p.now().Before(p.at(a.swapped)):
		d.Summary.Updated, progress.Reason, progress.LastUpdateTime = 2, "ReplicaSetUpdated", p.now()
	default:
		progress.LastUpdateTime = p.at(a.swapped)
	}
	d.Status = cluster.DeploymentStatus{Replicas: want, UpdatedReplicas: d.Summary.Updated, AvailableReplicas: want, Conditions: []cluster.DeploymentCondition{progress}}
}

// stats 这段时间里各服务的统计：一分钟里 90% 是 ms、8% 是 1.5 倍、2% 是 3 倍
func (p *play) stats(from, to time.Time) []apm.APMService {
	out := []apm.APMService{}
	for _, a := range p.apps {
		if a.untraced {
			continue
		}
		type share struct{ ms, n float64 }
		var all []share
		var total, failed float64
		for m := int(from.Sub(p.t0) / time.Minute); p.at(m).Before(to); m++ {
			n := a.perMin(m)
			if p.at(m).Before(from) {
				n *= float64(p.at(m+1).Sub(from)) / float64(time.Minute)
			}
			if end := p.at(m + 1); end.After(to) {
				n *= float64(to.Sub(p.at(m))) / float64(time.Minute)
			}
			if a.calls != nil {
				each := a.calls(m)
				for _, ms := range each {
					all = append(all, share{ms, n / a.perMin(m)})
				}
				total += n / a.perMin(m) * float64(len(each))
				continue
			}
			total, failed = total+n, failed+n*a.errPct(m)/100
			all = append(all, share{a.ms(m), n * .9}, share{a.ms(m) * 1.5, n * .08}, share{a.ms(m) * 3, n * .02})
		}
		if int64(total) == 0 {
			continue
		}
		slices.SortFunc(all, func(x, y share) int { return cmp.Compare(x.ms, y.ms) })
		quantile := func(q float64) float64 {
			seen := 0.0
			for _, s := range all {
				if seen += s.n; seen >= q*total {
					return s.ms
				}
			}
			return all[len(all)-1].ms
		}
		out = append(out, apm.APMService{Namespace: a.ns, Name: a.name, SpanCount: int64(total), ErrorCount: int64(failed), SuccessRate: 1 - failed/total,
			RPS: total / to.Sub(from).Seconds(), P50Ms: quantile(.5), P95Ms: quantile(.95), P99Ms: quantile(.99)})
	}
	return out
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
