package alertcond

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 计划内的中断：从外面打不开的条件（用户定的与自带检测）过线要开事件时，先问这一次中断是不是计划内的（策略只能停旧起新的
// 发布……）；开了之后每轮复查，到点没恢复就转成正常故障。判断本身在 aiops/expected，这里只交代情况、按结论推进

// expectedWait 说不准时最多等多久再开（两轮）：主控自己发布重启后，第一份快照要晚几秒到几十秒。到了还说不准就按正常故障开
const expectedWait = 2 * tickEvery

// planLookup 要开的这一次中断是不是计划内的：plan 为 nil = 不是；wait = 现在还说不准，这一轮先不开
type planLookup func(v verdict) (plan *aiops.ExpectedInterruption, wait bool)

// SetExpected 接上计划内的中断；没接上时一律按正常故障
func (s *Service) SetExpected(e aiops.ExpectedInterruptions) { s.expected = e }

// watchesReachability 这条条件看的是从外面打不打得开（连续几次失败）：只有它开的事件可能是计划内的中断
func watchesReachability(c *model.AlertCondition) bool {
	return c != nil && c.Metric == "probe.consecutive_failures" && c.Op != model.ConditionOpBelow
}

// refreshExpected 推进之前取一次自己开的这起现在是不是计划内的
func (s *Service) refreshExpected(st *condState) {
	st.expected, st.closable = false, false
	if s.expected != nil && st.incidentID != "" && (st.phase == phaseFiring || st.phase == phaseRecovering) {
		st.expected, st.closable = s.expected.ExpectedState(st.incidentID)
	}
}

// planFor 一条条件这一轮用的 planLookup；看的不是打不打得开时为 nil（一律正常故障）
func (s *Service) planFor(ctx context.Context, st *condState, c *model.AlertCondition, now time.Time) planLookup {
	if s.expected == nil || !watchesReachability(c) {
		return nil
	}
	return func(v verdict) (*aiops.ExpectedInterruption, bool) {
		plan, err := s.expected.ExpectInterruption(ctx, st.interruption(v, aiops.InterruptionDown, now))
		if errors.Is(err, aiops.ErrInterruptionNotReady) {
			if st.waitingSince.IsZero() {
				st.waitingSince = now
			}
			if now.Sub(st.waitingSince) < expectedWait {
				return nil, true
			}
		}
		st.waitingSince = time.Time{}
		if err != nil {
			log.Warn("判断不了是不是计划内的中断，按正常故障开", "cluster", st.clusterID, "subject", v.subjectKey, "host", v.worst.host, "err", err)
			return nil, false
		}
		return plan, false
	}
}

// interruption 问与复查时交代的情况
func (st *condState) interruption(v verdict, state aiops.InterruptionState, now time.Time) aiops.InterruptionQuery {
	subject := st.subject
	if v.subjectKey != "" {
		subject = v.subjectKey
	}
	return aiops.InterruptionQuery{ClusterID: st.clusterID, Subject: subject, Host: v.worst.host, Signal: aiops.SignalUnreachable,
		BrokeAt: v.worst.failingSince, State: state, Now: now}
}

// stepped 一轮里推进过的一条，留着推进完全部之后复查
type stepped struct {
	st      *condState
	c       *model.AlertCondition
	v       verdict
	trigger *aiops.ConditionTrigger
}

// reviewExpected 全部推进完之后复查计划内的事件：同一起上又并进了别的条件的、到点没恢复的，转成正常故障（调用方持锁）
func (s *Service) reviewExpected(ctx context.Context, round []stepped, now time.Time) []emit {
	if s.expected == nil {
		return nil
	}
	for _, r := range round {
		if r.st.phase == phaseAttached && !watchesReachability(r.c) {
			s.expected.NoteOtherSignal(r.st.incidentID)
		}
	}
	var out []emit
	for _, r := range round {
		if !r.st.expected || (r.st.phase != phaseFiring && r.st.phase != phaseRecovering) {
			continue
		}
		review := s.expected.ReviewInterruption(ctx, r.st.incidentID, r.st.interruption(r.v, r.st.interruptionState(r.v), now))
		if review.Verdict == aiops.InterruptionOverdue {
			r.st.expected, r.st.closable = false, false
			out = append(out, r.st.overdue(now, r.c, r.v, r.trigger, review.Reason))
		}
	}
	return out
}

// interruptionState 这一刻还断不断：过线 = 还断着；已在恢复观察、或失败的次数没到线 = 恢复了（零星一次失败不算又断）；没有读数 = 不知道
func (st *condState) interruptionState(v verdict) aiops.InterruptionState {
	switch {
	case st.phase == phaseRecovering:
		return aiops.InterruptionUp
	case !v.has:
		return aiops.InterruptionUnknown
	case len(v.breached) > 0:
		return aiops.InterruptionDown
	}
	return aiops.InterruptionUp
}

// overdue 转成正常故障的那次变化：阶段不变，成员与信号按这一轮的读数
func (st *condState) overdue(now time.Time, c *model.AlertCondition, v verdict, trigger *aiops.ConditionTrigger, reason string) emit {
	out := st.emit(aiops.TransitionExpectedOverdue, now, c, v, trigger)
	state := aiops.StateIncident
	if st.phase == phaseRecovering {
		state = aiops.StateRecovery
	}
	out.transition.FromState, out.transition.ToState = state, state
	out.transition.Overdue = &aiops.ExpectedOverdueDetail{Reason: reason}
	return out
}
