package expected

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

const (
	// cordonLimit 先封锁再下线的节点，断满这么久还没回来就按故障办
	cordonLimit = 15 * time.Minute
	// cordonAftermath 回来之后的余波：节点那条信号还要挂 NodeDownSettleSeconds，另留一分钟给快照的间隔
	cordonAftermath = model.NodeDownSettleSeconds*time.Second + time.Minute
)

// NodeOutages 一台节点正在算的那一段不就绪或重启（nodedown.Tracker 满足）
type NodeOutages interface {
	Current(clusterID, node string) (nodedown.Episode, bool)
}

// CordonJudge 先封锁、后不就绪（或重启）的节点：人在维护它。只认节点自己那一起；它上面的对象出问题照旧按故障办
type CordonJudge struct {
	outages NodeOutages
}

// NewCordonJudge 创建
func NewCordonJudge(outages NodeOutages) *CordonJudge { return &CordonJudge{outages: outages} }

// Kind 见 Source
func (j *CordonJudge) Kind() string { return aiops.ExpectedKindCordon }

// Expect 见 Judge：这台节点正断着、断的那一刻封锁着、还没满 cordonLimit
func (j *CordonJudge) Expect(_ context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	_, kind, name := aiops.SplitEntityKey(q.Subject)
	if kind != "node" {
		return nil, nil
	}
	ep, ok := j.outages.Current(q.ClusterID, name)
	if !ok || !ep.Cordoned || !q.Now.Before(cordonUntil(ep)) {
		return nil, nil
	}
	return &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindCordon, Ref: name, Label: name, Until: cordonUntil(ep)}, nil
}

// Review 见 Judge。节点自己的信号引擎一律报成「又出了别的问题」（OtherSignal），这里不看它：重启前后 CPU、压力本来就会动，
// 到截止时刻还不好的照样转成正常故障
func (j *CordonJudge) Review(_ context.Context, e aiops.ExpectedInterruption, q aiops.InterruptionQuery) aiops.InterruptionReview {
	if q.State == aiops.InterruptionUp {
		return aiops.InterruptionReview{Verdict: aiops.InterruptionClosable}
	}
	ep, down := j.outages.Current(q.ClusterID, e.Ref)
	var updated *aiops.ExpectedInterruption
	if down {
		until := cordonUntil(ep)
		// 主控重启后，断的那一刻封没封锁可能已经看不出来：与记下的是同一次断的，照旧算
		if !ep.Cordoned && until.After(e.Until) {
			return overdue(aiops.OverdueNotCovered)
		}
		if until.After(e.Until) {
			e.Until, updated = until, &e
		}
	}
	switch {
	case q.Now.Before(e.Until):
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold, Updated: updated}
	case q.State == aiops.InterruptionUnknown && !q.Now.After(e.Until.Add(unknownGrace)):
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
	case q.State == aiops.InterruptionUnknown:
		return overdue(aiops.OverdueCannotTell)
	case down && ep.BackAt.IsZero():
		return overdue(aiops.OverdueNodeNotBack)
	}
	return overdue(aiops.OverdueOtherSignal)
}

// cordonUntil 这一段算到什么时候：断了起 cordonLimit；临到头才回来的，再容它过完余波
func cordonUntil(ep nodedown.Episode) time.Time {
	limit := ep.Since.Add(cordonLimit)
	if aftermath := ep.BackAt.Add(cordonAftermath); !ep.BackAt.IsZero() && !ep.BackAt.After(limit) && aftermath.After(limit) {
		return aftermath
	}
	return limit
}
