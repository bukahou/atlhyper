package live

import (
	"context"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

const (
	// HistoryRetention 版本历史留多久（与错误分组一致：「当时跑的是哪个版本」要覆盖错误留着的那么久）
	HistoryRetention = model.ErrorRetentionDays * 24 * time.Hour
	// HistoryFlushEvery 最后看到的时刻多久写一次库（每轮都看，不每轮都写；库里的最后看到最多晚这么久）
	HistoryFlushEvery = 5 * time.Minute
	// historyForget 内存里多久没看到的放掉（库里还在）
	historyForget = 24 * time.Hour
)

// HistoryStore 版本历史存哪（database.CodeLocateRepository 满足）
type HistoryStore interface {
	UpsertWorkloadRevisions(ctx context.Context, rows []database.WorkloadRevision) error
}

type historyKey struct{ cluster, k8sNs, kind, workload, container, digest string }

type historyRow struct {
	row     database.WorkloadRevision
	written time.Time // 上次写库时的最后看到；零 = 还没写过
}

// History 每个工作负载的每个容器跑过哪些镜像摘要：后台每轮看快照（Observe），隔一阵写一次库（Flush）。
// 记的是 K8s 落点（集群、K8s 命名空间、工作负载、容器），不是服务身份
type History struct {
	store HistoryStore
	mu    sync.Mutex
	rows  map[historyKey]*historyRow
}

// NewWorkloadHistory 创建
func NewWorkloadHistory(store HistoryStore) *History {
	return &History{store: store, rows: map[historyKey]*historyRow{}}
}

// Observe 一份快照里属于 Deployment / StatefulSet / DaemonSet 的 Pod 的每个容器（不含 init）跑的摘要；没有摘要的不记
func (h *History) Observe(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) {
	if snap == nil {
		return
	}
	r := serviceresolve.Of(snap)
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range snap.Pods {
		p := &snap.Pods[i]
		kind, workload := r.PodWorkload(p.Summary.Namespace, p.Summary.Name)
		if workload == "" {
			continue
		}
		for j := range p.Containers {
			c := &p.Containers[j]
			ref, _, digest := ImageOf(c)
			if digest == "" {
				continue
			}
			k := historyKey{clusterID, p.Summary.Namespace, kind, workload, c.Name, digest}
			if row, ok := h.rows[k]; ok {
				if now.After(row.row.LastSeen) {
					row.row.LastSeen, row.row.ImageRef = now, ref
				}
				continue
			}
			h.rows[k] = &historyRow{row: database.WorkloadRevision{ClusterID: clusterID, K8sNamespace: p.Summary.Namespace, Kind: kind,
				Workload: workload, Container: c.Name, Digest: digest, ImageRef: ref, FirstSeen: now, LastSeen: now}}
		}
	}
}

// Flush 写库：没写过的、最后看到比上次写的晚 HistoryFlushEvery 以上的；写失败的下次再写。内存里很久没看到的放掉
func (h *History) Flush(ctx context.Context, now time.Time) error {
	h.mu.Lock()
	var batch []database.WorkloadRevision
	var keys []historyKey
	for k, row := range h.rows {
		if row.written.IsZero() || row.row.LastSeen.Sub(row.written) >= HistoryFlushEvery {
			batch = append(batch, row.row)
			keys = append(keys, k)
		}
	}
	h.mu.Unlock()
	sort.Slice(batch, func(i, j int) bool { return batch[i].LastSeen.Before(batch[j].LastSeen) })
	if len(batch) > 0 {
		if err := h.store.UpsertWorkloadRevisions(ctx, batch); err != nil {
			return err
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	written := make(map[historyKey]time.Time, len(batch))
	for _, w := range batch {
		written[historyKey{w.ClusterID, w.K8sNamespace, w.Kind, w.Workload, w.Container, w.Digest}] = w.LastSeen
	}
	for _, k := range keys {
		if row, ok := h.rows[k]; ok {
			row.written = written[k]
		}
	}
	for k, row := range h.rows {
		if now.Sub(row.row.LastSeen) > historyForget && !row.written.Before(row.row.LastSeen) {
			delete(h.rows, k)
		}
	}
	return nil
}

func (h *History) size() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.rows)
}
