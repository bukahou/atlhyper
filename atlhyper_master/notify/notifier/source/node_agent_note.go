package source

import (
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/nodeagents"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// node_agent_note.go 节点上的 Agent 断了 → 告警：断满 nodeagents.TellAfter 说一次，写清哪台、看不到什么、应用照常；回来说一声。
// 节点自己没了的（没就绪、被封锁）不说；全部节点一起断的合成一条

const (
	// nodeAgentAgain 回来之后又断的，隔这么久再说：抖一下的不来回说
	nodeAgentAgain = time.Hour
	// allNodes 至少这么多台时，全断了才合成一条
	allNodes = 2
)

// NodeAgentReader 各台节点上的 Agent 断没断（nodeagents.Memory 满足）；没有装这一层、不知道时为 nil
type NodeAgentReader interface {
	Current(clusterID string, now time.Time) []nodeagents.Node
}

func (s *DataNoteSource) nodeAgentNotes(clusterID string, now time.Time) (notes []dataNote) {
	if s.config.NodeAgents == nil {
		return nil
	}
	nodes := s.config.NodeAgents.Current(clusterID, now)
	var last, since time.Time // 全断的时候：最后一次有读数、最晚断的那台从什么时候起
	gone, known := 0, 0
	for _, n := range nodes {
		if n.Unsure {
			continue
		}
		if known++; n.GoneSince.IsZero() {
			continue
		}
		gone++
		if n.LastAt.After(last) {
			last = n.LastAt
		}
		if n.GoneSince.After(since) {
			since = n.GoneSince
		}
	}
	if known == 0 {
		return nil
	}
	note := func(on bool, since, last time.Time, a alert.Alert, saidGone, saidBack alert.SummaryCode) dataNote {
		if last.IsZero() { // 主控启动以来没见过它的读数
			last = since
		}
		a.Say(alert.SummaryFacts{Code: saidGone, LastedSeconds: int64(now.Sub(last) / time.Second)})
		return dataNote{on: on, since: since, alert: a, after: nodeagents.TellAfter, again: nodeAgentAgain, enabled: s.config.NodeAgentEnabled, from: last,
			back: func(lasted time.Duration) alert.SummaryFacts {
				return alert.SummaryFacts{Code: saidBack, LastedSeconds: int64(lasted / time.Second)}
			}}
	}
	all := gone >= allNodes && gone == known
	notes = append(notes, note(all, since, last, noteAlert(clusterID, alert.NodeAgentFingerprint(clusterID, ""), alert.SignalNodeAgentsGone, alert.SummaryFacts{}),
		alert.SummaryNodeAgentsGone, alert.SummaryNodeAgentsBack))
	for _, n := range nodes {
		if on := !n.GoneSince.IsZero(); !n.Unsure && !(on && all) {
			notes = append(notes, note(on, n.GoneSince, n.LastAt, nodeNote(clusterID, n.Name, alert.NodeAgentFingerprint(clusterID, n.Name), alert.SignalNodeAgentGone, alert.SummaryFacts{}),
				alert.SummaryNodeAgentGone, alert.SummaryNodeAgentBack))
		}
	}
	return notes
}
