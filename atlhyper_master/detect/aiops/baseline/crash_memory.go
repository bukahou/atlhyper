package baseline

import (
	"sync"
	"time"

	"AtlHyper/model_v3/cluster"
)

// RepeatCrashWindow 容器这一次结束之前这么久里还结束过（这次是近期的第二次起），「刚崩溃过」不提前结束、照旧挂满 RecentCrashWindow。
// 每次就绪几分钟又崩的慢循环，每一段信号撑不满升级要的保持时间；第二次起不提前，升级不再被推迟
const RepeatCrashWindow = 30 * time.Minute

// CrashMemory 跨快照记下各容器最近一次结束的时刻：K8s 的容器状态只留上一次结束，判断「近期是不是已经结束过」只能由主控自己记。
// 只在内存里：主控重启后从头记，重启后看到的第一次结束没有可比的上一次，按只结束过一次算。
// 有界：只留这份快照里还在的 Pod、上一次结束在 RepeatCrashWindow 内的容器。并发安全
type CrashMemory struct {
	mu       sync.Mutex
	clusters map[string]map[containerRef]*crashRecord
}

// containerRef 集群内的一个容器：命名空间 / Pod 名 / 容器名
type containerRef struct {
	namespace, pod, container string
}

// crashRecord 一个容器最近一次看到的结束
type crashRecord struct {
	podCreated time.Time // 同名 Pod 被删掉重建（StatefulSet 等）时建好的时刻会变，变了从头记
	last       time.Time // 最近一次结束的时刻
	repeat     bool      // last 之前 RepeatCrashWindow 内还结束过
}

// RepeatCrashes 一份快照里上一次结束是「近期第二次起」的容器；nil = 都不是
type RepeatCrashes map[containerRef]bool

// Has 这个容器的上一次结束是不是近期的第二次起
func (r RepeatCrashes) Has(namespace, pod, container string) bool {
	return r[containerRef{namespace, pod, container}]
}

// NewCrashMemory 创建空的容器结束记录
func NewCrashMemory() *CrashMemory {
	return &CrashMemory{clusters: make(map[string]map[containerRef]*crashRecord)}
}

// Observe 记下这份快照里各容器上一次结束的时刻（at 为这次检测的时刻），返回上一次结束是近期第二次起的容器。
// 同一次结束只记一次：上一次结束的时刻没变（沿用的旧快照、重复投递）或比记下的还早（乱序到的旧快照）都不算新的一次。
// 结束只在容器被 kubelet 重启时才会换（滚动替换、缩容、删除时容器这一次的状态变成结束，上一次结束不变）：与「刚崩溃过」看的是同一个字段。
// Pod 不在这份快照里的记录清掉；这一轮 Pod 没采到（沿用或留空）时不按在不在清。nil 接收者什么都不记
func (m *CrashMemory) Observe(clusterID string, snap *cluster.ClusterSnapshot, at time.Time) RepeatCrashes {
	if m == nil || snap == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	records := m.clusters[clusterID]
	if records == nil {
		records = make(map[containerRef]*crashRecord)
		m.clusters[clusterID] = records
	}
	cutoff := at.Add(-RepeatCrashWindow)
	var repeats RepeatCrashes
	present := make(map[containerRef]bool)
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		if pod.IsFinished() {
			continue
		}
		for j := range pod.Containers {
			c := &pod.Containers[j]
			ref := containerRef{pod.Summary.Namespace, pod.Summary.Name, c.Name}
			present[ref] = true
			ended, ok := c.LastTerminatedAt()
			if !ok || ended.Before(cutoff) {
				delete(records, ref)
				continue
			}
			rec := records[ref]
			if rec != nil && !rec.podCreated.Equal(pod.Summary.CreatedAt) {
				rec = nil
			}
			switch {
			case rec == nil:
				rec = &crashRecord{podCreated: pod.Summary.CreatedAt, last: ended}
				records[ref] = rec
			case ended.After(rec.last):
				rec.repeat = ended.Sub(rec.last) <= RepeatCrashWindow
				rec.last = ended
			}
			if rec.repeat && rec.last.Equal(ended) {
				if repeats == nil {
					repeats = make(RepeatCrashes)
				}
				repeats[ref] = true
			}
		}
	}
	podsCollected := snap.CollectionOf(cluster.StaleKindPods, at).State == cluster.CollectionCollected
	for ref, rec := range records {
		if rec.last.Before(cutoff) || (podsCollected && !present[ref]) {
			delete(records, ref)
		}
	}
	return repeats
}

// tracked 这个集群记着几个容器（测试核对有界用）
func (m *CrashMemory) tracked(clusterID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.clusters[clusterID])
}
