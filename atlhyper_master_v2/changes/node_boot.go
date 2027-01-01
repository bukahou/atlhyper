package changes

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// rebootKeep 最近的重启在内存里留多久（给 AIOps 引擎判「节点刚重启过」用；更早的看变更记录）
const rebootKeep = time.Hour

// nodeBootState 一个集群各节点上次见到的开机编号与内核（启动后第一次用到时从库里读回）
type nodeBootState struct {
	loaded bool
	nodes  map[string]database.NodeBoot
}

// WithNodeBoots 按开机编号 / 内核版本比出节点重启，记成变更。上次见到的值落库：主控自己重启（常与节点重启同时发生）后也比得出
func (r *ChangeRecorder) WithNodeBoots(repo database.NodeBootRepository) *ChangeRecorder {
	r.boots = repo
	return r
}

// RecentNodeReboots 这个集群 since 之后回来的节点重启（主控这次启动后比出来的，最多留 1 小时），按时刻先后
func (r *ChangeRecorder) RecentNodeReboots(clusterID string, since time.Time) []aiops.NodeReboot {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []aiops.NodeReboot
	for _, rb := range r.reboots[clusterID] {
		if !rb.At.Before(since) {
			out = append(out, rb)
		}
	}
	return out
}

// observeNodeBoots 比对各节点的开机编号与内核，返回要记的重启（已按来源、时刻填好）。
// 开机编号两边都有且不同、或内核两边都有且不同，算重启；第一次见到的节点只记下来；这一轮没采到节点不比
func (r *ChangeRecorder) observeNodeBoots(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot) []database.ChangeEvent {
	if r.boots == nil || nodesStale(snap) {
		return nil
	}
	at := snap.FetchedAt
	if at.IsZero() {
		at = r.now()
	}
	state := r.bootStateOf(ctx, clusterID)
	if state == nil {
		return nil
	}
	var events []database.ChangeEvent
	var upserts []database.NodeBoot
	r.mu.Lock()
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		curr := database.NodeBoot{ClusterID: clusterID, Node: n.Summary.Name, BootID: n.Info.BootID, KernelVersion: n.Info.KernelVersion, SeenAt: at}
		if curr.Node == "" || (curr.BootID == "" && curr.KernelVersion == "") {
			continue
		}
		prev, known := state.nodes[curr.Node]
		if known && prev.BootID == curr.BootID && prev.KernelVersion == curr.KernelVersion {
			continue
		}
		state.nodes[curr.Node] = curr
		upserts = append(upserts, curr)
		if !known || !(differs(prev.BootID, curr.BootID) || differs(prev.KernelVersion, curr.KernelVersion)) {
			continue
		}
		rb := aiops.NodeReboot{ClusterID: clusterID, Node: curr.Node, At: backAt(n, prev.SeenAt, at), KernelFrom: prev.KernelVersion, KernelTo: curr.KernelVersion}
		r.reboots[clusterID] = append(recentReboots(r.reboots[clusterID], at), rb)
		events = append(events, database.ChangeEvent{
			ID: r.newID(), ClusterID: clusterID, At: rb.At.UTC(), Kind: KindNodeRebooted, EntityKey: aiops.EntityKey("", "node", curr.Node),
			Detail: encodeDetail(rebootDetail(rb)), Source: SourceK8s, Origin: OriginUnknown,
		})
	}
	r.mu.Unlock()
	if err := r.boots.Upsert(ctx, upserts); err != nil {
		log.Error("记节点开机编号失败：主控重启后可能把这次重启再记一遍", "cluster", clusterID, "count", len(upserts), "err", err)
	}
	return events
}

// bootStateOf 这个集群的节点开机状态；第一次用到时从库里读回，读失败这一轮不比（下一份再试）
func (r *ChangeRecorder) bootStateOf(ctx context.Context, clusterID string) *nodeBootState {
	r.mu.Lock()
	state := r.bootStates[clusterID]
	r.mu.Unlock()
	if state != nil && state.loaded {
		return state
	}
	rows, err := r.boots.ListByCluster(ctx, clusterID)
	if err != nil {
		log.Warn("读节点上次的开机编号失败，这一轮不比节点重启", "cluster", clusterID, "err", err)
		return nil
	}
	state = &nodeBootState{loaded: true, nodes: map[string]database.NodeBoot{}}
	for _, row := range rows {
		state.nodes[row.Node] = row
	}
	r.mu.Lock()
	r.bootStates[clusterID] = state
	r.mu.Unlock()
	return state
}

// differs 两边都有值且不同
func differs(a, b string) bool { return a != "" && b != "" && a != b }

// backAt 重启后回来的时刻：Ready 条件现在是 True、且变成 True 的时刻晚于上次见到这台节点，就是它；否则用这份快照的时刻
func backAt(n *cluster.Node, prevSeen, snapAt time.Time) time.Time {
	for _, c := range n.Conditions {
		if c.Type == "Ready" && c.Status == "True" && c.LastTransitionTime.After(prevSeen) && !c.LastTransitionTime.After(snapAt) {
			return c.LastTransitionTime
		}
	}
	return snapAt
}

// rebootDetail 变更详情：内核变了记前后，没变记当前版本（不知道时不记）
func rebootDetail(rb aiops.NodeReboot) map[string]any {
	switch {
	case rb.KernelChanged():
		return map[string]any{"kernel": map[string]string{"from": rb.KernelFrom, "to": rb.KernelTo}}
	case rb.KernelTo != "":
		return map[string]any{"kernelVersion": rb.KernelTo}
	}
	return map[string]any{}
}

// recentReboots 去掉早于 now − rebootKeep 的，按时刻先后
func recentReboots(list []aiops.NodeReboot, now time.Time) []aiops.NodeReboot {
	kept := list[:0]
	for _, rb := range list {
		if now.Sub(rb.At) <= rebootKeep {
			kept = append(kept, rb)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].At.Before(kept[j].At) })
	return kept
}

// nodesStale 这一份没采到节点（沿用上一份的不算新的）
func nodesStale(snap *cluster.ClusterSnapshot) bool {
	for _, k := range snap.StaleKinds {
		if k.Kind == staleNodes {
			return true
		}
	}
	return false
}
