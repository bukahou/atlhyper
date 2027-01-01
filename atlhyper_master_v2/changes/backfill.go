package changes

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// baselineRollouts Master 启动后的第一份快照只能当基线，比不出停机期间的发布（Master 自己的发布必在其中）。
// 这一轮按 Deployment 名下的 ReplicaSet 补记：保留期内创建、晚于库里这个对象最近一次发布记录、
// 不是第一个版本（那是创建，不是发布）的，各记一次发布，时间取 ReplicaSet 的创建时间；与库里这个对象最近一条前后值相同的不补（sameAsRecorded）。
// 回滚复用旧 ReplicaSet（创建时间早），补不出来。StatefulSet / DaemonSet 的见 last_images.go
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
		missed := missedRollouts(owned[key], d.Summary.CreatedAt, latest[key], cutoff)
		if len(missed) == 0 {
			continue
		}
		recorded, ok := r.lastRolloutImages(ctx, clusterID, key, cutoff)
		if !ok {
			continue
		}
		for _, c := range missed {
			if sameAsRecorded(c, container, recorded) {
				continue
			}
			detail := map[string]any{}
			var images []imageChange
			if c.from != "" && c.to != "" && c.from != c.to {
				images = append(images, imageChange{Container: container, From: c.from, To: c.to})
			}
			if len(c.sidecars) > 0 {
				images = append(images, c.sidecars...)
				detail[DetailSidecars] = containersOf(c.sidecars)
			}
			if len(images) > 0 {
				detail["images"] = images
			}
			out = append(out, database.ChangeEvent{
				ID: r.newID(), ClusterID: clusterID, At: c.at.UTC(), Kind: KindRollout, EntityKey: key,
				Detail: encodeDetail(detail), Source: SourceK8s,
			})
		}
	}
	return out
}

// lastRolloutImages 库里这个对象最近一条发布记下的镜像改动；读库失败时 ok 为 false（这一轮不补这个对象，免得重复记）
func (r *ChangeRecorder) lastRolloutImages(ctx context.Context, clusterID, key string, since time.Time) ([]imageChange, bool) {
	rows, err := r.repo.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, EntityKey: key, Kinds: []string{KindRollout}, Since: since, Limit: 1})
	if err != nil {
		log.Warn("读这个对象最近的发布记录失败，这次不补记它停机期间的发布", "cluster", clusterID, "entity", key, "err", err)
		return nil, false
	}
	if len(rows) == 0 {
		return nil, true
	}
	var d struct {
		Images []imageChange `json:"images"`
	}
	if err := json.Unmarshal([]byte(rows[0].Detail), &d); err != nil {
		log.Warn("最近的发布记录详情解析不了，按没有镜像改动比", "cluster", clusterID, "entity", key, "err", err)
		return nil, true
	}
	return d.Images, true
}

// sameAsRecorded 补记的这一次与库里这个对象最近一条发布是同一次变化：镜像的前后值都相同（主容器没换、只换了 sidecar 的看 sidecar）。
// Recreate 的新 ReplicaSet 等旧 Pod 停掉才建，晚于旧主控按模板变化记下的那一条，只按时间认不出来（主控自己的发布就是这样）。
// 镜像没变的那次发布（只改了环境变量等）比不出前后值，不算同一次，照常补记
func sameAsRecorded(c missedRollout, container string, recorded []imageChange) bool {
	want := c.sidecars
	if c.from != "" && c.to != "" && !SameImage(c.from, c.to) {
		want = []imageChange{{Container: container, From: c.from, To: c.to}}
	}
	return allRecorded(want, recorded)
}

// allRecorded want 里的每一处镜像变化都在记下的那一条里；want 为空时为假
func allRecorded(want, recorded []imageChange) bool {
	for _, w := range want {
		if !slices.ContainsFunc(recorded, func(rec imageChange) bool {
			return rec.Container == w.Container && SameImage(rec.From, w.From) && SameImage(rec.To, w.To)
		}) {
			return false
		}
	}
	return len(want) > 0
}

type missedRollout struct {
	at       time.Time
	from, to string
	sidecars []imageChange // 各 sidecar 换过的镜像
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
		m := missedRollout{at: rs.CreatedAt, to: rs.Image}
		if i > 0 {
			m.from, m.sidecars = sets[i-1].Image, missedSidecarImages(sets[i-1].SidecarImages, rs.SidecarImages)
		}
		out = append(out, m)
	}
	return out
}
