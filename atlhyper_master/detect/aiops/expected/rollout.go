package expected

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

var log = logger.Module("AIOps.Expected")

const (
	// changeLookupTimeout 读变更记录最多等多久（在快照处理的主路径上）
	changeLookupTimeout = 3 * time.Second
	// unknownGrace 到了截止时刻却一直没有读数，再等这么久就转成正常故障：恢复要 10 分钟才确认，期间偶尔一轮没读到不算
	unknownGrace = 15 * time.Minute
)

// Snapshots 集群的最新快照
type Snapshots interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// Rollouts 变更记录里工作负载的发布（changes.ChangeRecorder 满足）
type Rollouts interface {
	LastRolloutAt(ctx context.Context, clusterID, workloadKey string, from, to time.Time) (time.Time, bool, error)
}

// RolloutJudge 发布时注定的中断：策略只能停旧起新的发布，从旧的开始停到新的可用后 2 分钟之内断的
type RolloutJudge struct {
	snaps    Snapshots
	rollouts Rollouts
}

// NewRolloutJudge 创建；rollouts 为 nil 时不认回滚与 StatefulSet / DaemonSet 已经完成的发布
func NewRolloutJudge(snaps Snapshots, rollouts Rollouts) *RolloutJudge {
	return &RolloutJudge{snaps: snaps, rollouts: rollouts}
}

// Kind 见 Judge
func (j *RolloutJudge) Kind() string { return aiops.ExpectedKindRollout }

// RolloutWorkloads 计划内的发布记下的编号（IncidentExpected.Ref）→ 正在发布的工作负载键（cluster.ObjectKey 的写法）；认不出为 nil
func RolloutWorkloads(ref string) []string {
	var keys []string
	if json.Unmarshal([]byte(ref), &keys) != nil {
		return nil
	}
	return keys
}

// assessment 中断背后的工作负载这一刻的发布情况
type assessment struct {
	expected *aiops.ExpectedInterruption // 起止与名字；nil = 不是每个后端都在做注定会断的发布
	reason   string                      // 该转成正常故障时的原因；空 = 不用转
	covered  bool                        // 出问题的时刻落在每个后端的发布里
}

// Expect 见 Judge：后面的工作负载全部在做注定会断的发布、出问题的时刻落在发布里、还没到截止时刻才算
func (j *RolloutJudge) Expect(ctx context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	if !concernsRollout(q.Signal) || q.BrokeAt.IsZero() {
		return nil, nil // 别的问题不认；不知道从什么时候开始断的，没法和发布的起止比
	}
	snap, err := j.snaps.GetSnapshot(q.ClusterID)
	if err != nil {
		return nil, fmt.Errorf("读快照: %w", err)
	}
	if snap == nil {
		return nil, aiops.ErrInterruptionNotReady
	}
	a, err := j.assess(ctx, snap, q)
	if err != nil {
		return nil, err
	}
	if a.expected != nil && a.covered && a.reason == "" {
		return a.expected, nil
	}
	if collectedAt(snap, q.Now).Before(q.BrokeAt) {
		return nil, aiops.ErrInterruptionNotReady // 快照取在出问题之前：发布可能还没反映出来
	}
	return nil, nil
}

// concernsRollout 只认「不可用」的两类：发布后错误率、延迟升高多半就是这次发布带来的，照常当故障
func concernsRollout(s aiops.InterruptionSignal) bool {
	return s == aiops.SignalUnreachable || s == aiops.SignalUnavailable
}

// Review 见 Judge：发布期间同一个对象又出了别的问题，马上转成正常故障
func (j *RolloutJudge) Review(ctx context.Context, e aiops.ExpectedInterruption, q aiops.InterruptionQuery) aiops.InterruptionReview {
	if q.OtherSignal {
		return overdue(aiops.OverdueOtherSignal)
	}
	if q.State == aiops.InterruptionUnknown {
		if q.Now.After(e.Until.Add(unknownGrace)) {
			return overdue(aiops.OverdueCannotTell)
		}
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
	}
	late := !q.Now.Before(e.Until)
	snap, err := j.snaps.GetSnapshot(q.ClusterID)
	if err != nil || snap == nil {
		return j.unreadable(e, q, late, err)
	}
	a, err := j.assess(ctx, snap, q)
	if err != nil {
		return j.unreadable(e, q, late, err)
	}
	if a.reason == aiops.OverdueRolloutFailed {
		return overdue(a.reason)
	}
	if q.State == aiops.InterruptionUp {
		return aiops.InterruptionReview{Verdict: aiops.InterruptionClosable}
	}
	switch {
	case a.expected != nil && a.covered && a.reason != "":
		return overdue(a.reason)
	case a.expected != nil && a.covered:
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold, Updated: changed(e, a.expected)}
	case !late:
		// 这一刻对不上（中断期间又发布了一次、开始的时刻已经滚出最近几次探测）：原来的截止时刻之前仍按计划内
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
	case q.BrokeAt.IsZero() || !q.BrokeAt.After(e.Until):
		return overdue(aiops.OverdueStillDown)
	}
	return overdue(aiops.OverdueNotCovered)
}

// unreadable 快照或变更记录读不到：截止时刻之前照旧；过了还断着的转成正常故障，已经恢复的可以关
func (j *RolloutJudge) unreadable(e aiops.ExpectedInterruption, q aiops.InterruptionQuery, late bool, err error) aiops.InterruptionReview {
	if err != nil && !errors.Is(err, aiops.ErrInterruptionNotReady) {
		log.Warn("复查计划内的中断读不到数据", "cluster", q.ClusterID, "subject", q.Subject, "until", e.Until, "err", err)
	}
	switch {
	case q.State == aiops.InterruptionUp:
		return aiops.InterruptionReview{Verdict: aiops.InterruptionClosable}
	case late:
		return overdue(aiops.OverdueCannotTell)
	}
	return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
}

// assess 中断背后每个工作负载的发布，合成一份：起止取最晚的，任一个失败、超期、完成后还断着就给出原因
func (j *RolloutJudge) assess(ctx context.Context, snap *cluster.ClusterSnapshot, q aiops.InterruptionQuery) (assessment, error) {
	refs := workloadsOf(snap, q)
	if len(refs) == 0 {
		return assessment{}, nil
	}
	out := assessment{covered: true}
	e := &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout}
	keys, names := make([]string, 0, len(refs)), make([]string, 0, len(refs))
	for _, ref := range refs {
		if !snap.WorkloadsCollected(ref.Kind) || !snap.OwnedPodsCollected(ref.Kind) {
			return assessment{}, aiops.ErrInterruptionNotReady // 有一类是沿用上一轮的：新旧混在一起会认错起止
		}
		w, err := windowOf(snap, ref, j.recorded(ctx, q, ref))
		if err != nil {
			return assessment{}, err
		}
		if w == nil {
			return assessment{}, nil
		}
		out.covered = out.covered && w.covers(q.BrokeAt)
		if reason := w.overdueReason(q.Now, q.State); reason != "" {
			out.reason = reason
		}
		if u := w.until(); u.After(e.Until) {
			e.Until = u
		}
		keys = append(keys, cluster.ObjectKey(ref.Namespace, ref.Kind, ref.Name))
		names = append(names, ref.Name)
	}
	ref, err := json.Marshal(keys)
	if err != nil {
		return assessment{}, fmt.Errorf("记下发布的工作负载: %w", err)
	}
	e.Ref, e.Label = string(ref), strings.Join(names, ", ")
	out.expected = e
	return out, nil
}

// overdueReason 这次发布该不该转成正常故障：失败；完成满 2 分钟还断着；到期限还没完成、还断着。不用转为空串
func (w *rolloutWindow) overdueReason(now time.Time, state aiops.InterruptionState) string {
	switch {
	case w.failed:
		return aiops.OverdueRolloutFailed
	case state == aiops.InterruptionUp || now.Before(w.until()):
		return ""
	case w.completed.IsZero():
		return aiops.OverdueDeadline
	}
	return aiops.OverdueStillDown
}

func (j *RolloutJudge) recorded(ctx context.Context, q aiops.InterruptionQuery, ref serviceresolve.WorkloadRef) recordedRollout {
	return func(kind string) (time.Time, bool, error) {
		if j.rollouts == nil {
			return time.Time{}, false, nil
		}
		ctx, cancel := context.WithTimeout(ctx, changeLookupTimeout)
		defer cancel()
		return j.rollouts.LastRolloutAt(ctx, q.ClusterID, aiops.EntityKey(ref.Namespace, kind, ref.Name), q.Now.Add(-recordLookback), q.Now)
	}
}

// workloadsOf 中断背后的工作负载：从外面打不开的 = 域名在路由表里的全部后端服务后面的；工作负载不可用的 = 主体自己。
// 有一个后端认不出工作负载时为空（不能说「全部都在发布」）
func workloadsOf(snap *cluster.ClusterSnapshot, q aiops.InterruptionQuery) []serviceresolve.WorkloadRef {
	if q.Signal == aiops.SignalUnavailable {
		kind, ns, name := subject.WorkloadOf(q.Subject)
		if kind == "" {
			return nil
		}
		return []serviceresolve.WorkloadRef{{Kind: kind, Namespace: ns, Name: name}}
	}
	var out []serviceresolve.WorkloadRef
	resolver := serviceresolve.Of(snap)
	for _, r := range snap.EntryRoutes() {
		if !strings.EqualFold(r.Host, q.Host) {
			continue
		}
		for _, backend := range r.Backends {
			ns, svc := slo.SplitServiceKey(backend)
			refs := resolver.WorkloadsBehind(ns, svc)
			if len(refs) == 0 {
				return nil
			}
			for _, ref := range refs {
				if !slices.Contains(out, ref) {
					out = append(out, ref)
				}
			}
		}
	}
	return out
}

// collectedAt 判断用到的几类资源里最早的一次采到的时刻
func collectedAt(snap *cluster.ClusterSnapshot, now time.Time) time.Time {
	at := snap.FetchedAt
	for _, kind := range []string{cluster.StaleKindDeployments, cluster.StaleKindStatefulSets, cluster.StaleKindDaemonSets,
		cluster.StaleKindReplicaSets, cluster.StaleKindPods} {
		if last := snap.CollectionOf(kind, now).LastSuccessAt; last.Before(at) {
			at = last
		}
	}
	return at
}

// changed 起止或名字和记下的不一样时给出新值；一样为 nil
func changed(old aiops.ExpectedInterruption, now *aiops.ExpectedInterruption) *aiops.ExpectedInterruption {
	if old.Ref == now.Ref && old.Label == now.Label && old.Until.Equal(now.Until) {
		return nil
	}
	return now
}
