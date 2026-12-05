// Package releasecompare 服务详情的发布标记与前后对比：服务背后的工作负载在一段时间里的发布（变更记录，与变更时间线同一份），
// 每次发布前、后各一段时间的请求量、错误率、P95（按时间窗现查服务统计，与服务页顶栏同一条查询通道与缓存）。
// 只给数，不下「变坏」的结论（门槛没有依据，由页面如实显示两边的数）
package releasecompare

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// Side 发布前、后各比多长：与事件里「源头开始前多久之内的发布算不久前」同一个时长
const Side = 30 * time.Minute

// MaxCompared 一次最多比最新的几次发布（每次两个时间窗，各问 Agent 一次）
const MaxCompared = 10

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
	out := &model.ServiceReleases{SideMinutes: int(Side / time.Minute), Releases: []model.ServiceRelease{}}
	snap, err := c.d.Snapshots.GetSnapshot(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读快照: %w", err)
	}
	if snap == nil {
		return nil, ErrNoSnapshot
	}
	target := snap.ResolveService(namespace, name)
	if target.Workload == "" {
		return out, nil
	}
	out.Workload = aiops.EntityKey(namespace, strings.ToLower(target.Kind), target.Workload)
	resp, err := c.d.Changes.ListChanges(ctx, model.ChangeListQuery{ClusterID: clusterID, From: from, To: to.Add(time.Second),
		EntityKey: out.Workload, Kinds: []string{changes.KindRollout}, Limit: maxReleases})
	if err != nil {
		return nil, fmt.Errorf("读发布: %w", err)
	}
	items := changes.MergeRollouts(resp.Items)
	sort.SliceStable(items, func(i, j int) bool { return items[i].At > items[j].At })
	now := c.d.Now().UTC()
	for i, it := range items {
		r := model.ServiceRelease{At: it.At, Change: it}
		if i < MaxCompared {
			at, err := time.Parse(time.RFC3339, it.At)
			if err != nil {
				continue
			}
			r.Compare = c.compare(ctx, clusterID, namespace, name, at, now)
		}
		out.Releases = append(out.Releases, r)
	}
	return out, nil
}

// compare 发布前 [at-Side, at) 与发布后 [at, at+Side)（不晚于现在）的服务统计；任一边查不到时整次标 failed
func (c *Comparer) compare(ctx context.Context, clusterID, namespace, name string, at, now time.Time) *model.ReleaseCompare {
	before, err := c.window(ctx, clusterID, namespace, name, at.Add(-Side), at, now)
	if err != nil {
		return &model.ReleaseCompare{Status: model.ReleaseCompareFailed}
	}
	end := at.Add(Side)
	partial := end.After(now)
	if partial {
		end = now
	}
	after, err := c.window(ctx, clusterID, namespace, name, at, end, now)
	if err != nil {
		return &model.ReleaseCompare{Status: model.ReleaseCompareFailed}
	}
	after.Partial = partial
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
	for _, s := range services {
		if s.Name == name && s.Namespace == namespace && s.SpanCount > 0 {
			w.Requests = s.SpanCount
			w.ErrorPct = round2((1 - s.SuccessRate) * 100)
			w.P95Ms = round2(s.P95Ms)
		}
	}
	return w, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
