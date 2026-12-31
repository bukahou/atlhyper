package tools

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// podHasProblem 没就绪（正常结束的不算）、近 24 小时重启过、正在被删除、或有容器停在某个原因上。
// 被赶走、替它的已经在跑的（replaced）不算：K8s 把它的对象一直留着，页面的清单也不把它算成不正常
func podHasProblem(p *cluster.Pod, replaced convert.ReplacedPods, now time.Time) bool {
	if p.IsSucceeded() || replaced.Has(p) {
		return false
	}
	if !p.IsRunning() || p.Summary.DeletionTimestamp != nil || recentlyRestarted(p, now) {
		return true
	}
	return slices.ContainsFunc(p.Containers, func(c cluster.PodContainerDetail) bool { return !c.Ready || c.StateReason != "" })
}
