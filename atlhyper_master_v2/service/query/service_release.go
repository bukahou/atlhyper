package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/releasecompare"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// maxRecentReleases 找各工作负载最近一次发布时最多读几条
const maxRecentReleases = 500

// recentReleaseReader 各工作负载最近一次发布（ChangeQuery 满足）
type recentReleaseReader interface {
	recentReleases(ctx context.Context, clusterID string) (recentReleases, error)
}

// recentReleases 各工作负载在 releasecompare.FollowFor 以内最近的一次发布；更早的不算（那次的结论不再挂在服务上）
type recentReleases struct {
	latest map[string]model.ChangeItem // 工作负载的实体键
	now    time.Time
}

func (q *ChangeQuery) recentReleases(ctx context.Context, clusterID string) (recentReleases, error) {
	out := recentReleases{latest: map[string]model.ChangeItem{}, now: q.clock()}
	if q.events == nil {
		return out, nil
	}
	rows, err := q.events.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, Since: out.now.Add(-releasecompare.FollowFor), Kinds: []string{changes.KindRollout}, Limit: maxRecentReleases})
	if err != nil {
		return out, fmt.Errorf("读最近的发布: %w", err)
	}
	for _, e := range rows { // 新的在前
		if _, seen := out.latest[e.EntityKey]; !seen {
			out.latest[e.EntityKey] = eventItem(e, false, out.now)
		}
	}
	return out, nil
}

// of 这个服务（落在 t 上）最近一次发布之后怎么样；没有发布、以前没算过时为 nil
func (r recentReleases) of(t serviceresolve.ServiceTarget, namespace, name, env string) *model.ReleaseOutcome {
	if t.Workload == "" {
		return nil
	}
	it, ok := r.latest[aiops.EntityKey(t.K8sNamespace, strings.ToLower(t.Kind), t.Workload)]
	if !ok {
		return nil
	}
	for _, o := range releasecompare.OutcomesOf(it, r.now) {
		if o.Name == name && (o.Namespace == "" || o.Namespace == namespace) && (o.Environment == "" || o.Environment == env) {
			return &o
		}
	}
	return nil
}

// releasesOf 读不到变更的（测试里没接）当作没有发布
func (q *ServicesQuery) releasesOf(ctx context.Context, clusterID string) (recentReleases, error) {
	if q.releases == nil {
		return recentReleases{}, nil
	}
	return q.releases.recentReleases(ctx, clusterID)
}

// withRelease 发布之后变差了、现在还没好的写在这一行上；好了的、看不出的不写
func withRelease(row model.ServiceRow, o *model.ReleaseOutcome) model.ServiceRow {
	if o != nil && o.State == model.ReleaseStillWorse {
		row.Release, row.Status = o, statusWithRelease(row.Status)
	}
	return row
}

// statusWithRelease 服务的状态加上「发布之后变差了」：服务清单、服务详情、依赖图的方块都经它。
// 风险分已经说了变慢、受波及，或事件还没好的照旧
func statusWithRelease(st model.ViewStatus) model.ViewStatus {
	if st.Code == model.ServiceOK || st.Code == model.ServiceUnknown {
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceReleaseWorse}
	}
	return st
}

// markReleases 依赖图上的服务方块：状态与服务清单一样
func markReleases(m *model.ServiceMapView, snap *cluster.ClusterSnapshot, releases recentReleases) {
	if len(releases.latest) == 0 {
		return
	}
	for i := range m.Nodes {
		n := &m.Nodes[i]
		if n.Kind != "service" {
			continue
		}
		o := releases.of(serviceresolve.Of(snap).ResolveServiceEnv(n.Namespace, n.Name, &n.Environment), n.Namespace, n.Name, n.Environment)
		if o != nil && o.State == model.ReleaseStillWorse {
			n.Status = statusWithRelease(n.Status)
		}
	}
}
