// engine_transitions.go 事件变化：订阅、把一轮里的变化先写库再发出去、记录引擎以外来的变化。

package core

import (
	"context"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// SubscribeTransitions 订阅事件变化（须在 Start 之前调用）
func (e *engine) SubscribeTransitions(fn func(aiops.IncidentTransition)) {
	if fn == nil {
		return
	}
	e.transitionSubscribers = append(e.transitionSubscribers, fn)
}

// publishTransition 把一次事件变化发给全部订阅者
func (e *engine) publishTransition(t aiops.IncidentTransition) {
	for _, fn := range e.transitionSubscribers {
		fn(t)
	}
}

// ==================== 事件变化 ====================

// smTransitions 状态机的变化接进引擎（statemachine.TransitionHandler）：当下只改计划内事件的登记，落库与发出在状态机放开锁之后
type smTransitions struct{ *engine }

// NoteTransition 拿着状态机里这个集群的锁时调：只改内存里的登记、给变化带上计划内的标记
func (t smTransitions) NoteTransition(transition *aiops.IncidentTransition) {
	t.trackExpected(transition)
}

// OnTransition 出锁之后调，同一个集群一条做完再来下一条
func (t smTransitions) OnTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	t.applyTransition(ctx, transition, risk)
}

// OnTransition 一次事件变化从头到尾：登记计划内的标记，再落库、发给订阅者（引擎外开的事件走这里）
func (e *engine) OnTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	e.trackExpected(&transition)
	e.applyTransition(ctx, transition, risk)
}

// applyTransition 先落库，再发给订阅者。
// 顺序不能反：订阅者（AI 后台分析、复盘、通知）拿到变化后会回头读这条事件。写库进了重试队列（存储卡住）时，
// 这次变化排在这些写入后面，写成之后才发；各次变化按发生的先后发出
func (e *engine) applyTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	transition.MemoryKill, transition.MemoryEnd = e.memoryKillOf(ctx, transition, risk), e.memoryEndOf(transition)
	e.incidentStore.ApplyTransition(ctx, transition, risk)
	e.recordRecovery(ctx, transition)
	if transition.Kind == aiops.TransitionSeverityCapped {
		return // 只记时间线：状态、严重度都没变，不归组、不发给订阅者（通知、调查、复盘）
	}
	e.trackCoGroup(ctx, transition, risk) // 建事件那一行落库之后再记组，组员变化先于这次变化发给订阅者
	if transition.Problem == nil {
		transition.Problem = incident.ProblemOf(risk) // 通知标题写「什么问题」：与事件页的主证据同一个判断
	}
	sinceEpisode(&transition)
	e.describeNow(&transition)
	e.incidentStore.RecordHappened(ctx, transition)
	if (transition.Kind == aiops.TransitionCreated || transition.Kind == aiops.TransitionExpectedOverdue) && risk != nil {
		transition.WeakOpening = risk.OnlyOneWeakSignal()
	}
	e.incidentStore.AfterPendingWrites(ctx, "发出事件变化 "+string(transition.Kind)+" "+transition.IncidentID, func() {
		e.publishTransition(transition)
	})
}

// sinceEpisode 「已经多久」从事件这一段的开始算：持续变差自己记的开始与它差不到几分钟的是同一段，别写成两个数；
// 比它还早的（中间恢复过）也从这一段算；晚得多的（一起事件里后来又变差的另一种）照自己的
func sinceEpisode(t *aiops.IncidentTransition) {
	p := t.Problem
	if p == nil || p.Usual == nil || p.Usual.Since.IsZero() || t.EpisodeStartedAt.IsZero() || p.Usual.Since.Sub(t.EpisodeStartedAt) > sustained.JoinedWithin {
		return
	}
	problem, usual := *p, *p.Usual
	usual.Since, problem.Usual = t.EpisodeStartedAt, &usual
	t.Problem = &problem
}

// RecordExternalTransition 见 aiops.Engine：与状态机的变化走同一条路（先落库，再发给订阅者）
func (e *engine) RecordExternalTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	e.OnTransition(ctx, transition, risk)
	e.external.observe(transition)
}
