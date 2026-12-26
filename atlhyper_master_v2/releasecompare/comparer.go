// Package releasecompare 服务详情的发布标记与前后对比：服务背后的工作负载在一段时间里的发布（变更记录，与变更时间线同一份），
// 每次发布前、后各一段时间的请求量、错误率、P95、P99，发布后变没变坏按发布那一刻记下的这个服务平时的范围判（基线，与服务详情
// 「不正常的指标」同一个判据；由变更记录器在发布时经 ReleaseBaselines 记进发布的详情）；样本不够、没记下时只给数。
//
// 每次发布之后 Watcher 在后台算一次、跟着那条发布存下来，总览、变更、服务清单、服务详情、AI 工具都读那一份（OutcomesOf、AfterOf、Comparer）；
// 刚发布、还没算到的与以前的发布，服务详情的发布卡片按时间窗现查（与服务页顶栏同一条查询通道与缓存）
package releasecompare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// Side 发布前、后各比多长：与事件里「源头开始前多久之内的发布算不久前」同一个时长
const Side = 30 * time.Minute

// MaxCompared 一次最多比最新的几次发布（每次两个时间窗，各问 Agent 一次）
const MaxCompared = 10

// 下「变坏」结论的样本门槛：与基线学的那种窗口同一个长度（apm.SnapshotWindow）、同一个请求数门槛（aiops.MinServiceRequests）——
// 拿发布后的一段与平时范围比，这一段至少要和学平时范围用的窗口一样长、一样多请求，比出来才可比
var (
	VerdictMinRequests = aiops.MinServiceRequests
	VerdictMinDuration = apm.SnapshotWindow
)

// maxReleases 时间窗里最多列几次发布
const maxReleases = 100

// settled 时间窗的终点早于现在这么久，数据不会再变：缓存久一些
const settled = 2 * time.Minute

// SnapshotReader 集群快照（认服务背后的工作负载）
type SnapshotReader interface {
	GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error)
}

// ChangeLister 变更时间线（service.Query 满足）
type ChangeLister interface {
	ListChanges(ctx context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error)
}

// Deps 依赖；Now 为空时用 time.Now
type Deps struct {
	Snapshots SnapshotReader
	Changes   ChangeLister
	APM       apmwindow.Querier
	Now       func() time.Time
}

// Comparer 服务的发布与前后对比
type Comparer struct{ d Deps }

// NewReleaseComparer 创建 Comparer
func NewReleaseComparer(d Deps) *Comparer {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Comparer{d: d}
}

// ErrNoSnapshot 集群还没有快照
var ErrNoSnapshot = errors.New("这个集群还没有数据")

// ServiceReleases 服务（链路里的服务名）在 [from, to] 里的发布，新的在前；最新的 MaxCompared 次带前后对比
func (c *Comparer) ServiceReleases(ctx context.Context, clusterID, namespace, name string, from, to time.Time) (*model.ServiceReleases, error) {
	out := &model.ServiceReleases{SideMinutes: int(Side / time.Minute), Releases: []model.ServiceRelease{},
		VerdictMinRequests: VerdictMinRequests, VerdictMinMinutes: int(VerdictMinDuration / time.Minute)}
	snap, workload, items, err := c.rollouts(ctx, clusterID, namespace, name, from, to)
	if err != nil {
		return nil, err
	}
	out.Workload = workload
	now := c.d.Now().UTC()
	for i, it := range items {
		r := model.ServiceRelease{At: it.At, Change: it}
		if i < MaxCompared {
			at, err := time.Parse(time.RFC3339, it.At)
			if err != nil {
				continue
			}
			r.Compare = c.judge(ctx, snap, clusterID, namespace, name, items, i, at, now)
		}
		out.Releases = append(out.Releases, r)
	}
	return out, nil
}

// rollouts 服务背后的工作负载（实体键；认不出时为空串、没有发布）与它在 [from, to] 里的发布，新的在前
func (c *Comparer) rollouts(ctx context.Context, clusterID, namespace, name string, from, to time.Time) (*cluster.ClusterSnapshot, string, []model.ChangeItem, error) {
	snap, err := c.d.Snapshots.GetSnapshot(ctx, clusterID)
	if err != nil {
		return nil, "", nil, fmt.Errorf("读快照: %w", err)
	}
	if snap == nil {
		return nil, "", nil, ErrNoSnapshot
	}
	target := serviceresolve.Of(snap).ResolveService(namespace, name)
	if target.Workload == "" {
		return snap, "", nil, nil
	}
	workload := aiops.EntityKey(target.K8sNamespace, strings.ToLower(target.Kind), target.Workload) // 工作负载在落点的 K8s 命名空间里
	resp, err := c.d.Changes.ListChanges(ctx, model.ChangeListQuery{ClusterID: clusterID, From: from, To: to.Add(time.Second),
		EntityKey: workload, Kinds: []string{changes.KindRollout}, Limit: maxReleases})
	if err != nil {
		return nil, "", nil, fmt.Errorf("读发布: %w", err)
	}
	items := changes.MergeRollouts(resp.Items)
	sort.SliceStable(items, func(i, j int) bool { return items[i].At > items[j].At })
	return snap, workload, items, nil
}

// judge 第 i 次发布（新的在前）的前后对比与变没变坏：后台算过的用存着的那一份，与总览、服务清单说的一样；没有的现查，不越过相邻的发布
func (c *Comparer) judge(ctx context.Context, snap *cluster.ClusterSnapshot, clusterID, namespace, name string, items []model.ChangeItem, i int, at, now time.Time) *model.ReleaseCompare {
	it, traced := items[i], tracedNameOf(snap, namespace, name)
	if cmp := storedCompare(it.Check, namespace, name, traced); cmp != nil {
		return cmp
	}
	side := span{at.Add(-Side), at.Add(Side)}
	if i+1 < len(items) {
		side.from = later(side.from, releasedAt(items[i+1]))
	}
	if i > 0 {
		side.to = earlier(side.to, releasedAt(items[i-1]))
	}
	cmp := c.compare(ctx, clusterID, namespace, name, side, at, now)
	if cmp.Status == model.ReleaseCompareOK {
		usual, recorded := usualAtRelease(it.Detail, name, traced)
		cmp.Verdict = verdictOf(cmp.After, usual, recorded)
	}
	return cmp
}

func releasedAt(it model.ChangeItem) time.Time {
	at, _ := time.Parse(time.RFC3339, it.At)
	return at
}

// storedCompare 后台算好、跟着发布存着的那一份里这个服务的；没算过、没有它时为 nil
func storedCompare(check *model.ReleaseCheck, namespace string, names ...string) *model.ReleaseCompare {
	if check == nil {
		return nil
	}
	for _, s := range check.Services {
		if s.Namespace == namespace && slices.Contains(names, s.Name) {
			return s.Compare
		}
	}
	return nil
}

// compare 发布前 [side.from, at) 与发布后 [at, side.to)（不晚于现在）的服务统计；任一边查不到时整次标 failed
func (c *Comparer) compare(ctx context.Context, clusterID, namespace, name string, side span, at, now time.Time) *model.ReleaseCompare {
	before, err := c.window(ctx, clusterID, namespace, name, side.from, at, now)
	if err != nil {
		return &model.ReleaseCompare{Status: model.ReleaseCompareFailed}
	}
	end := earlier(side.to, now)
	after, err := c.window(ctx, clusterID, namespace, name, at, end, now)
	if err != nil {
		return &model.ReleaseCompare{Status: model.ReleaseCompareFailed}
	}
	after.Partial = end.Before(at.Add(Side))
	return &model.ReleaseCompare{Status: model.ReleaseCompareOK, Before: before, After: after}
}

// window 一段时间里这个服务的请求量、错误率（与服务详情同一个算法：1 - 成功率）、P95；这段时间没有它的请求时为 0
func (c *Comparer) window(ctx context.Context, clusterID, namespace, name string, from, to, now time.Time) (*model.ReleaseWindow, error) {
	w := &model.ReleaseWindow{From: from.UTC().Format(time.RFC3339), To: to.UTC().Format(time.RFC3339)}
	if !to.After(from) {
		return w, nil
	}
	ttl := 30 * time.Second
	if now.Sub(to) > settled {
		ttl = apmwindow.CacheTTL(apmwindow.MaxWindowMinutes)
	}
	services, err := apmwindow.Services(ctx, c.d.APM, clusterID, command.TimeWindow{StartTime: w.From, EndTime: w.To}, ttl)
	if err != nil {
		return nil, err
	}
	fillWindow(w, services, serviceresolve.TracedIdentity{Namespace: namespace, Name: name})
	return w, nil
}

// fillWindow 把这个服务的统计写进 w；没有它的请求时不动。认不准环境（为空串）而有几行时取请求最多的那一行
func fillWindow(w *model.ReleaseWindow, services []apm.APMService, id serviceresolve.TracedIdentity) {
	for _, s := range services {
		if s.Name == id.Name && s.Namespace == id.Namespace && (id.Env == "" || s.Environment == id.Env) && s.SpanCount > w.Requests {
			w.Requests = s.SpanCount
			w.ErrorPct = round2((1 - s.SuccessRate) * 100)
			w.P95Ms = round2(s.P95Ms)
			w.P99Ms = round2(s.P99Ms)
		}
	}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// usualAtRelease 发布详情里记下的这个服务当时平时的范围（按指标名）；recorded = 这次发布记过（没有这个服务时为空）。
// 服务名先按页面给的、再按对应规则认成的链路名找
func usualAtRelease(detail json.RawMessage, names ...string) (map[string]model.ReleaseUsualRange, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(detail, &fields) != nil {
		return nil, false
	}
	raw, ok := fields[changes.DetailUsualAtRelease]
	if !ok {
		return nil, false
	}
	var byService map[string][]model.ReleaseUsualRange
	if json.Unmarshal(raw, &byService) != nil {
		return nil, false
	}
	out := map[string]model.ReleaseUsualRange{}
	for _, name := range names {
		if ranges, found := byService[name]; found {
			for _, r := range ranges {
				out[r.Metric] = r
			}
			break
		}
	}
	return out, true
}

// verdictMetrics 拿发布后的哪几项与平时范围比：错误率（基线里是 apm_error_rate，已换成百分数）、P99（apm_p99_latency，毫秒）
var verdictMetrics = []struct {
	name, baseline string
	after          func(*model.ReleaseWindow) float64
}{
	{"errorPct", "apm_error_rate", func(w *model.ReleaseWindow) float64 { return w.ErrorPct }},
	{"p99Ms", aiops.MetricAPMP99Latency, func(w *model.ReleaseWindow) float64 { return w.P99Ms }},
}

// verdictOf 发布后变没变坏：这次发布没记下当时的范围 → 只给数；发布后不满样本门槛 → 样本不够；
// 当时没有学好的平时范围 → 判不了；有一项高过当时平时范围的上沿 → 变坏（只看往上走：错误率、延迟变低不算变坏）
func verdictOf(after *model.ReleaseWindow, usual map[string]model.ReleaseUsualRange, recorded bool) *model.ReleaseVerdict {
	v := &model.ReleaseVerdict{Status: model.ReleaseVerdictNormal, Metrics: []model.ReleaseVerdictMetric{}}
	if !recorded {
		v.Status = model.ReleaseVerdictNotRecorded
		return v
	}
	from, err1 := time.Parse(time.RFC3339, after.From)
	to, err2 := time.Parse(time.RFC3339, after.To)
	if err1 != nil || err2 != nil || to.Sub(from) < VerdictMinDuration || after.Requests < int64(VerdictMinRequests) {
		v.Status = model.ReleaseVerdictFewSamples
		return v
	}
	for _, m := range verdictMetrics {
		r, ok := usual[m.name]
		if !ok || r.Learning {
			continue
		}
		val := m.after(after)
		worse := val > r.High
		v.Metrics = append(v.Metrics, model.ReleaseVerdictMetric{Metric: m.name, After: val, High: r.High, Worse: worse})
		if worse {
			v.Status = model.ReleaseVerdictWorse
		}
	}
	if len(v.Metrics) == 0 {
		v.Status = model.ReleaseVerdictNoBaseline
	}
	return v
}

// tracedNameOf 这个服务在链路里的名字：问的是 K8s Service 名时按 K8s 落点反查（TracedIdentityOf），认不出时原样。
// 发布时记下的平时范围按链路名分，问的名字对不上时用它再找一次
func tracedNameOf(snap *cluster.ClusterSnapshot, namespace, name string) string {
	if id, ok := serviceresolve.Of(snap).TracedIdentityOf(namespace, name); ok {
		return id.Name
	}
	return name
}
