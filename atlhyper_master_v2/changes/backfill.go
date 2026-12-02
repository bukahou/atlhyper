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
// 这一轮按 Deployment 名下的 ReplicaSet 补记：保留期内创建、晚于库里这个对象最近一次发布记录、
// 不是第一个版本（那是创建，不是发布）的，各记一次发布，时间取 ReplicaSet 的创建时间。回滚复用旧 ReplicaSet（创建时间早），补不出来
func (r *ChangeRecorder) baselineRollouts(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, stale map[string]bool) []database.ChangeEvent {
	if stale[staleDeployments] || len(snap.Deployments) == 0 || len(snap.ReplicaSets) == 0 {
		return nil
	}
	latest, err := r.repo.LatestByKind(ctx, clusterID, KindRollout)
	if err != nil {
		log.Warn("读最近的发布记录失败，这次不补记停机期间的发布", "cluster", clusterID, "err", err)
		return nil
	}
	owned := map[string][]cluster.ReplicaSet{}
	for _, rs := range snap.ReplicaSets {
		if rs.OwnerKind == "Deployment" {
			key := rs.Namespace + "/deployment/" + rs.OwnerName
			owned[key] = append(owned[key], rs)
		}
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
		for _, c := range missedRollouts(owned[key], d.Summary.CreatedAt, latest[key], cutoff) {
			detail := map[string]any{}
			if c.from != "" && c.to != "" && c.from != c.to {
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

// createdTogether ReplicaSet 与 Deployment 同时创建（旧版 Agent 没带版本号时，据此认出第一个版本）
const createdTogether = 10 * time.Second

// missedRollouts 按版本（没有版本号时按创建时间）排好的 ReplicaSet 里，晚于 recorded、在保留期内、不是第一个版本的那些（带上一版本的镜像）
func missedRollouts(sets []cluster.ReplicaSet, deploymentCreated, recorded, cutoff time.Time) []missedRollout {
	revOf := func(rs cluster.ReplicaSet) int {
		n, err := strconv.Atoi(rs.Revision)
		if err != nil {
			return 0
		}
		return n
	}
	sort.SliceStable(sets, func(i, j int) bool {
		ri, rj := revOf(sets[i]), revOf(sets[j])
		if ri != rj && ri > 0 && rj > 0 {
			return ri < rj
		}
		return sets[i].CreatedAt.Before(sets[j].CreatedAt)
	})
	var out []missedRollout
	for i, rs := range sets {
		first := revOf(rs) == 1 || (rs.Revision == "" && rs.CreatedAt.Sub(deploymentCreated).Abs() <= createdTogether)
		if first || !rs.CreatedAt.After(cutoff) || !rs.CreatedAt.After(recorded) {
			continue
		}
		from := ""
		if i > 0 {
			from = sets[i-1].Image
		}
		out = append(out, missedRollout{at: rs.CreatedAt, from: from, to: rs.Image})
	}
	return out
}
