package core

import (
	"sort"
	"strings"
	"sync"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// serviceMergeLog 各集群上一次记下的服务实体合并；变化时记一条日志（哪些 K8s Service 并到了哪个链路服务上），平时不重复记
type serviceMergeLog struct {
	mu   sync.Mutex
	last map[string]string // clusterID → 排好序的「命名空间/K8s 名→链路名」
}

func (l *serviceMergeLog) observe(clusterID string, names aiops.ServiceEntityNames) {
	pairs := make([]string, 0, len(names))
	for k8s, traced := range names {
		pairs = append(pairs, k8s+"→"+aiops.ServiceID{Namespace: traced.Namespace, Name: traced.Name, Env: traced.Env}.Key())
	}
	sort.Strings(pairs)
	current := strings.Join(pairs, ", ")

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = map[string]string{}
	}
	previous, seen := l.last[clusterID]
	if seen && previous == current {
		return
	}
	l.last[clusterID] = current
	log.Info("服务实体按链路名合并", "cluster", clusterID, "count", len(pairs), "merged", current)
}
