// atlhyper_master_v2/processor/admission.go
// 快照的接收顺序：同一集群一份一份处理；同一 Agent 进程重复送到的、比已收下的更早采集的不再处理
package processor

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"AtlHyper/model_v3/cluster"
)

const (
	// maxAgentRunIDLen 进程标识的长度上限（Agent 用的是 36 个字符的 UUID）
	maxAgentRunIDLen = 64
	// runHandoverAfter 正在收的进程停报这么久，就改收另一个进程的（它的第一份没收到时，不至于一直收不进来）。
	// Agent 默认 10 秒一份，30 秒 = 连着三份没到
	runHandoverAfter = 30 * time.Second
	// replacedRunsKept 记住最近几个被换下的进程（它们的快照之后再到不收）
	replacedRunsKept = 16
)

// errMalformedVersion 进程标识与序号只带了一个，或进程标识过长
var errMalformedVersion = errors.New("snapshot version malformed")

// admission 一份快照收不收
type admission int

const (
	admitted       admission = iota
	staleInSameRun           // 同一进程的序号不比已收下的大：重复送到，或比已收下的更早采集
	otherRunActive           // 另一个进程的，而正在收的进程还在报
)

// clusterIngest 一个集群的接收状态。mu 从判定一直持有到回调结束：
// 回调读到的就是触发它的那一份，同一集群的下一份等着，别的集群不受影响
type clusterIngest struct {
	mu             sync.Mutex
	lastAcceptedAt time.Time // 主控时钟上一次收下的时刻
	replacedRuns   []string  // 最近被换下的进程，旧的在前
	loggedRun      string    // 已记过「不收」的那个进程（同一进程只记一次）
	apm            apmReadings
}

func validateVersion(s *cluster.ClusterSnapshot) error {
	if (s.AgentRunID == "") != (s.SnapshotSeq == 0) {
		return fmt.Errorf("%w: agentRunId=%q snapshotSeq=%d", errMalformedVersion, s.AgentRunID, s.SnapshotSeq)
	}
	if len(s.AgentRunID) > maxAgentRunIDLen {
		return fmt.Errorf("%w: agentRunId longer than %d", errMalformedVersion, maxAgentRunIDLen)
	}
	return nil
}

// decide 判定 next 收不收（prev 为存储里现在的那份，可为 nil）。
//   - 旧版 Agent 的（不带进程标识），或现在那份来自旧版 Agent：照收（与不分先后时一样）
//   - 同一进程：序号更大才收
//   - 另一个进程：它的第一份（序号 1，且不是刚被换下的进程）收下并从此换成它；
//     正在收的进程停报满 runHandoverAfter 也收（换下的进程回来了、新进程第一份没收到）
func (c *clusterIngest) decide(prev, next *cluster.ClusterSnapshot, now time.Time) admission {
	if next.AgentRunID == "" || prev == nil || prev.AgentRunID == "" {
		return admitted
	}
	if next.AgentRunID == prev.AgentRunID {
		if next.SnapshotSeq > prev.SnapshotSeq {
			return admitted
		}
		return staleInSameRun
	}
	if now.Sub(c.lastAcceptedAt) >= runHandoverAfter {
		return admitted
	}
	if next.SnapshotSeq == 1 && !slices.Contains(c.replacedRuns, next.AgentRunID) {
		return admitted
	}
	return otherRunActive
}

// accepted 收下 next 之后记账；换了进程时返回被换下的那个（没换为空）
func (c *clusterIngest) accepted(prev, next *cluster.ClusterSnapshot, now time.Time) (replaced string) {
	c.lastAcceptedAt = now
	if next.AgentRunID == "" || prev == nil || prev.AgentRunID == "" || prev.AgentRunID == next.AgentRunID {
		return ""
	}
	c.replacedRuns = slices.DeleteFunc(c.replacedRuns, func(r string) bool { return r == next.AgentRunID || r == prev.AgentRunID })
	c.replacedRuns = append(c.replacedRuns, prev.AgentRunID)
	if len(c.replacedRuns) > replacedRunsKept {
		c.replacedRuns = c.replacedRuns[len(c.replacedRuns)-replacedRunsKept:]
	}
	c.loggedRun = ""
	return prev.AgentRunID
}

// ingestFor 取一个集群的接收状态（没有就建）
func (p *processorImpl) ingestFor(clusterID string) *clusterIngest {
	p.ingestMu.Lock()
	defer p.ingestMu.Unlock()
	c := p.ingests[clusterID]
	if c == nil {
		c = &clusterIngest{}
		p.ingests[clusterID] = c
	}
	return c
}

func (p *processorImpl) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// logIgnored 不收的快照记一条：同一进程的重复只记 Debug；另一个进程的每个进程记一次 Warn
func logIgnored(c *clusterIngest, clusterID string, verdict admission, prev, next *cluster.ClusterSnapshot) {
	if verdict == staleInSameRun {
		log.Debug("同一 Agent 进程的快照重复送到或比已收下的更早，不再处理",
			"cluster", clusterID, "run", next.AgentRunID, "seq", next.SnapshotSeq, "已收序号", prev.SnapshotSeq)
		return
	}
	if c.loggedRun == next.AgentRunID {
		return
	}
	c.loggedRun = next.AgentRunID
	log.Warn("另一个 Agent 进程的快照，正在收的进程还在上报，不收",
		"cluster", clusterID, "run", next.AgentRunID, "seq", next.SnapshotSeq, "正在收", prev.AgentRunID)
}
