package nodedown

import (
	"time"

	"AtlHyper/model_v3/cluster"
)

// cordonLag 看到它封锁着的那份快照可以比不就绪的时刻早这么多：真断了之后控制器过几十秒才标出来，快照也有间隔
const cordonLag = time.Minute

// seeCordoned 记下这一份快照里哪些节点封锁着，返回这个集群各节点最近一次封锁着的时刻
func (t *Tracker) seeCordoned(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) map[string]time.Time {
	seen := t.cordoned[clusterID]
	if seen == nil {
		seen = map[string]time.Time{}
		t.cordoned[clusterID] = seen
	}
	for i := range snap.Nodes {
		if n := &snap.Nodes[i]; n.Spec.Unschedulable {
			seen[n.Summary.Name] = now
		}
	}
	return seen
}

// cordonedAt 不就绪的那一刻封没封锁：last 是最近一次看到它封锁着的时刻（从没看到为零）
func cordonedAt(last, down time.Time) bool {
	return !last.IsZero() && !last.Before(down.Add(-cordonLag))
}

// Current 这台节点正在算的那一段；没有时 ok = false
func (t *Tracker) Current(clusterID, node string) (Episode, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ep := t.episodes[clusterID][node]; ep != nil {
		return *ep, true
	}
	return Episode{}, false
}
