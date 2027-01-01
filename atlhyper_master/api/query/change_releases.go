package query

import (
	"context"
	"fmt"

	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// maxRecentReleases 找各工作负载最近一次发布时最多读几条
const maxRecentReleases = 500

// RecentReleases 见 recentReleaseReader（服务页用）
func (q *ChangeQuery) RecentReleases(ctx context.Context, clusterID string) (servicesquery.RecentReleases, error) {
	out := servicesquery.RecentReleases{ByWorkload: map[string][]model.ChangeItem{}, Now: q.clock()}
	if q.events == nil {
		return out, nil
	}
	rows, err := q.events.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, Since: out.Now.Add(-releasecompare.FollowFor), Kinds: []string{record.KindRollout}, Limit: maxRecentReleases})
	if err != nil {
		return out, fmt.Errorf("读最近的发布: %w", err)
	}
	for _, e := range rows { // 新的在前
		out.ByWorkload[e.EntityKey] = append(out.ByWorkload[e.EntityKey], eventItem(e, false, out.Now))
	}
	return out, nil
}
