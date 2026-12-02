package changes

import (
	"context"
	"sort"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
)

// baselineRollouts Master 启动后的第一份快照只能当基线，比不出停机期间的发布（Master 自己的发布必在其中）。
// 这一轮按 ReplicaSet 补记：保留期内创建、晚于库里这个对象最近一次发布记录、不是第一个版本（那是创建）的，
// 各记一次发布，时间取 ReplicaSet 的创建时间。回滚复用旧 ReplicaSet（创建时间早），补不出来。
func (r *ChangeRecorder) baselineRollouts(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, stale map[string]bool) []database.ChangeEvent {
	if stale[staleDeployments] || len(snap.Deployments) == 0 {
		return nil
	}
	latest, err := r.repo.LatestByKind(ctx, clusterID, KindRollout)
	if err != nil {
		log.Warn("读最近的发布记录失败，这次不补记停机期间的发布", "cluster", clusterID, "err", err)
		return nil
	}
	cutoff := r.now().Add(-Keep)
	var out []database.ChangeEvent
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		key := d.Summary.Namespace + "/deployment/" + d.Summary.Name
		container := ""
		if len(d.Template.Containers) > 0 {
			container = d.Template.Containers[0].Name
		}
		for _, c := range missedRollouts(d.ReplicaSets, latest[key], cutoff) {
			detail := map[string]any{}
			if c.from != "" && c.from != c.to {
				detail["images"] = []imageChange{{Container: container, From: c.from, To: c.to}}
			}
			out = append(out, database.ChangeEvent{
				ID: r.newID(), ClusterID: clusterID, At: c.at.UTC(), Kind: KindRollout, EntityKey: key,
				Detail: encodeDetail(detail), Source: SourceK8s,
			})
		}
	}
	return out
}

type missedRollout struct {
	at       time.Time
	from, to string
}

// missedRollouts 按版本排好的 ReplicaSet 里，晚于 recorded、在保留期内、不是第一个版本的那些（带上一版本的镜像）
func missedRollouts(sets []cluster.ReplicaSetBrief, recorded, cutoff time.Time) []missedRollout {
	type rev struct {
		n  int
		rs cluster.ReplicaSetBrief
	}
	revs := make([]rev, 0, len(sets))
	for _, s := range sets {
		if n, err := strconv.Atoi(s.Revision); err == nil {
			revs = append(revs, rev{n, s})
		}
	}
	sort.Slice(revs, func(i, j int) bool { return revs[i].n < revs[j].n })
	var out []missedRollout
	for i, v := range revs {
		if v.n <= 1 || !v.rs.CreatedAt.After(cutoff) || !v.rs.CreatedAt.After(recorded) {
			continue
		}
		from := ""
		if i > 0 {
			from = revs[i-1].rs.Image
		}
		out = append(out, missedRollout{at: v.rs.CreatedAt, from: from, to: v.rs.Image})
	}
	return out
}
