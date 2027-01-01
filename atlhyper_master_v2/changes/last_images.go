package changes

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// last_images.go StatefulSet / DaemonSet 停机期间的更新：它们没有 ReplicaSet 可以回头看，所以上次见到的镜像落库，
// 主控启动后的第一份快照与它比（Station 自己就是 StatefulSet，每次更新主控都同时在重启）。
// 只比镜像：只改了环境变量、资源的认不出来（Pod 模板的签名随程序版本会变，落库比会把每个对象都误记一次）

// savedImages 一个对象的镜像：容器名 → 镜像。Sidecars 为 nil = 旧版 Agent 不带，不知道
type savedImages struct {
	Containers map[string]string `json:"containers"`
	Sidecars   map[string]string `json:"sidecars,omitempty"`
	seenAt     time.Time
}

func (s savedImages) same(o savedImages) bool {
	return maps.Equal(s.Containers, o.Containers) && maps.Equal(s.Sidecars, o.Sidecars)
}

// WithWorkloadImages 上次见到的镜像落库，重启后补得出 StatefulSet / DaemonSet 停机期间的更新
func (r *ChangeRecorder) WithWorkloadImages(repo database.WorkloadImagesRepository) *ChangeRecorder {
	r.images = repo
	return r
}

// noteImages 这一份里换过镜像的落库。first = 主控启动后的第一份：与库里不同的是停机期间换的，返回要补记的发布
func (r *ChangeRecorder) noteImages(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, first bool) []database.ChangeEvent {
	if r.images == nil {
		return nil
	}
	saved, ok := r.savedImagesOf(ctx, clusterID)
	if !ok {
		return nil
	}
	at := snap.FetchedAt
	if at.IsZero() {
		at = r.now()
	}
	stale := map[string]bool{}
	for _, k := range snap.StaleKinds {
		stale[k.Kind] = true
	}
	var missed []database.ChangeEvent
	var rows []database.WorkloadImages
	here := map[string]bool{}
	note := func(kind, ns, name string, created time.Time, tpl cluster.PodTemplate) {
		key := aiops.EntityKey(ns, kind, name)
		here[key] = true
		now := savedImages{Containers: containerImages(tpl), seenAt: at}
		if tpl.Sidecars != nil {
			now.Sidecars = containerImages(cluster.PodTemplate{Containers: tpl.Sidecars})
		}
		before, known := saved[key]
		if known && before.same(now) || len(now.Containers) == 0 {
			return
		}
		if first && known && !created.After(before.seenAt) { // 删掉重建的不是更新
			if e := r.missedUpdate(ctx, clusterID, key, before, now, updatedAt(snap, kind, ns, name, now, before.seenAt)); e != nil {
				missed = append(missed, *e)
			}
		}
		saved[key] = now
		raw, err := json.Marshal(now)
		if err != nil {
			log.Error("记不下这个对象的镜像", "cluster", clusterID, "entity", key, "err", err)
			return
		}
		rows = append(rows, database.WorkloadImages{EntityKey: key, Images: string(raw), SeenAt: at})
	}
	if !stale[staleStatefulSets] {
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i]
			note("statefulset", s.Summary.Namespace, s.Summary.Name, s.Summary.CreatedAt, s.Template)
		}
	}
	if !stale[staleDaemonSets] {
		for i := range snap.DaemonSets {
			d := &snap.DaemonSets[i]
			note("daemonset", d.Summary.Namespace, d.Summary.Name, d.Summary.CreatedAt, d.Template)
		}
	}
	var gone []string
	for key := range saved {
		if !here[key] && !stale[workloadStaleKind[entityType(key)]] {
			gone = append(gone, key)
			delete(saved, key)
		}
	}
	slices.Sort(gone)
	if err := r.images.Save(ctx, clusterID, rows, gone); err != nil {
		log.Error("记各对象的镜像失败：主控重启后可能把这次更新再记一遍", "cluster", clusterID, "count", len(rows), "err", err)
	}
	return missed
}

// savedImagesOf 库里记着的；第一次用到时读回，读失败这一轮不比（下一份再试，那时已不是第一份，只落库不补记）
func (r *ChangeRecorder) savedImagesOf(ctx context.Context, clusterID string) (map[string]savedImages, bool) {
	r.mu.Lock()
	saved := r.lastImages[clusterID]
	r.mu.Unlock()
	if saved != nil {
		return saved, true
	}
	rows, err := r.images.ListByCluster(ctx, clusterID)
	if err != nil {
		log.Warn("读各对象上次的镜像失败，这一轮不比", "cluster", clusterID, "err", err)
		return nil, false
	}
	saved = make(map[string]savedImages, len(rows))
	for _, row := range rows {
		var s savedImages
		if err := json.Unmarshal([]byte(row.Images), &s); err != nil {
			log.Warn("这个对象上次的镜像解析不了，当没见过", "cluster", clusterID, "entity", row.EntityKey, "err", err)
			continue
		}
		s.seenAt = row.SeenAt
		saved[row.EntityKey] = s
	}
	r.mu.Lock()
	r.lastImages[clusterID] = saved
	r.mu.Unlock()
	return saved, true
}

// missedUpdate 停机期间的一次更新；两边都有的容器镜像都没换（只加减了容器、只是写法不同），或旧主控停下之前已经记过同一次的，为 nil
func (r *ChangeRecorder) missedUpdate(ctx context.Context, clusterID, key string, before, now savedImages, at time.Time) *database.ChangeEvent {
	images := imagesChanged(before.Containers, now.Containers)
	sidecars := imagesChanged(before.Sidecars, now.Sidecars)
	all := slices.Concat(images, sidecars)
	if len(all) == 0 {
		return nil
	}
	recorded, ok := r.lastRolloutImages(ctx, clusterID, key, r.now().Add(-Keep))
	if !ok || allRecorded(all, recorded) {
		return nil
	}
	detail := map[string]any{"images": all}
	if len(sidecars) > 0 {
		detail[DetailSidecars] = containersOf(sidecars)
	}
	return &database.ChangeEvent{ID: r.newID(), ClusterID: clusterID, At: at.UTC(), Kind: KindRollout, EntityKey: key, Detail: encodeDetail(detail), Source: SourceK8s}
}

// imagesChanged 两边都有、镜像不同的容器，按容器名排
func imagesChanged(before, now map[string]string) []imageChange {
	var out []imageChange
	for _, name := range slices.Sorted(maps.Keys(now)) {
		if from, ok := before[name]; ok && !SameImage(from, now[name]) {
			out = append(out, imageChange{Container: name, From: from, To: now[name]})
		}
	}
	return out
}

// updatedAt 什么时候换的：名下已经是新镜像的 Pod 里最早建的那个（晚于上次见到旧镜像的时刻）；还没有这样的 Pod 时用这份快照的时刻
func updatedAt(snap *cluster.ClusterSnapshot, kind, ns, name string, now savedImages, after time.Time) time.Time {
	at := snap.FetchedAt
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != ns || p.Summary.OwnerName != name || !isOwnerKind(p.Summary.OwnerKind, kind) || !p.Summary.CreatedAt.After(after) || !p.Summary.CreatedAt.Before(at) {
			continue
		}
		updated := true
		for j := range p.Containers {
			c := &p.Containers[j]
			if want, ok := now.Containers[c.Name]; ok && !SameImage(want, c.ConfiguredImage()) {
				updated = false
			}
		}
		if updated {
			at = p.Summary.CreatedAt
		}
	}
	return at
}

func isOwnerKind(ownerKind, kind string) bool {
	return kind == "statefulset" && ownerKind == "StatefulSet" || kind == "daemonset" && ownerKind == "DaemonSet"
}
