package incidents

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/api/query/incidents/chain"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
)

// laneErrorsTimeout 点开服务一环时等「挂着哪几种错误」最久多久：到点先画失败的请求并写明没读到。
// 查询在后台照样跑完，结果留在错误合并的查询缓存里，过一会儿再点开就有
const laneErrorsTimeout = 5 * time.Second

// IncidentErrorReader 一起事件挂着哪几种错误（errorgroups.Service 满足；调查的上下文用同一处）
type IncidentErrorReader interface {
	ErrorsOfIncident(ctx context.Context, q errorgroups.IncidentErrorsQuery) (*errorgroups.IncidentErrors, error)
}

// traceEvidence 服务一环的链路证据看什么：
//   - 告警条件盯着的就是这个服务的一种错误 ⇒ 那一种；
//   - 这一环异常的是错误率，或它自己没有异常信号、是调用出事的服务失败才被连带的 ⇒ 挂在这起事件上、出在这个服务的最主要的一种；
//     一种都没认出来 ⇒ 失败的请求，写明原因；
//   - 其余 ⇒ 最慢的请求。错误率与时延都异常时先看错误，最慢的请求也给。
//
// 只有前两种情况经 Agent 查一次错误（与错误页的列表同一条查询、同一份缓存），其余不多查
func (q *AIOpsQuery) traceEvidence(ctx context.Context, ev *model.LaneEvidence, incidentID string, lane *model.ChainLane, snap *cluster.ClusterSnapshot, now time.Time) {
	name, scope := tracedScope(snap, lane.Entity.Namespace, lane.Entity.Name, lane.Entity.Environment)
	ev.TracedService = &model.LaneTracedService{Service: name, Namespace: scope.Namespace, Environment: scope.Env}
	ev.TraceFocus, ev.SlowRequests = model.TraceFocusLatency, true

	if lane.Linked != nil && lane.Linked.IncidentID != "" { // 源头 / 受影响那一行：看那一起的信号与错误
		incidentID = lane.Linked.IncidentID
	}
	detail, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		chainLog.Warn("读事件详情失败，链路证据只看最慢的请求", "incident", incidentID, "lane", lane.Entity.Key, "err", err)
		return
	}
	if detail == nil {
		return
	}
	ev.SlowOperation = slowOperation(&detail.Incident, lane.Entity.Key)
	signals, err := q.aiopsEngine.GetIncidentSignals(ctx, incidentID)
	if err != nil {
		chainLog.Warn("读事件的信号失败，链路证据只看最慢的请求", "incident", incidentID, "lane", lane.Entity.Key, "err", err)
		return
	}
	detail, signals = chain.CurrentRound(detail, signals)
	watched := q.watchedError(ctx, &detail.Incident)
	onLane := watched != nil && ((watched.Service == lane.Entity.Name && watched.Namespace == lane.Entity.Namespace) || (watched.Service == name && watched.Namespace == scope.Namespace))
	basis, latency := laneErrorsBasis(lane, signals)
	if onLane {
		basis = model.LaneErrorsBasisCondition
	}
	if basis == "" {
		return
	}
	ev.ErrorsBasis, ev.SlowRequests = basis, latency

	query := errorgroups.IncidentErrorsQuery{ClusterID: detail.ClusterID, IncidentID: incidentID, Subject: detail.Subject, Signals: signals, Service: lane.Entity.Key,
		Affected: basis == model.LaneErrorsBasisAffected}
	for _, m := range detail.Members {
		query.Members = append(query.Members, m.EntityKey)
	}
	if watched != nil {
		query.Watched = watched.Fingerprint
	}
	var end time.Time // 零值 = 仍在异常中
	if detail.State != aiops.StateWarning && detail.State != aiops.StateIncident {
		end = detail.StartedAt.Add(time.Duration(detail.DurationS) * time.Second)
	}
	query.From, query.To = aiops.EvidenceWindow(detail.StartedAt, end, now)
	attached := q.laneErrors(ctx, query)

	switch {
	case onLane: // 条件盯的那一种不靠查询认：没读到、这段时间没再出现时照样看它
		ev.TraceFocus, ev.ErrorGroup = model.TraceFocusErrorGroup, watched.Fingerprint
	case attached == nil || (attached.Truncated && len(attached.Items) == 0):
		ev.TraceFocus, ev.ErrorsReason = model.TraceFocusFailedRequests, model.LaneErrorsUnavailable
	case len(attached.Items) == 0 && query.To.Before(now.Add(-command.TelemetryRetention)):
		ev.TraceFocus, ev.ErrorsReason = model.TraceFocusFailedRequests, model.LaneErrorsBeyondRetention
	case len(attached.Items) == 0:
		ev.TraceFocus, ev.ErrorsReason = model.TraceFocusFailedRequests, model.LaneErrorsNone
	default:
		ev.TraceFocus, ev.ErrorGroup = model.TraceFocusErrorGroup, attached.Items[0].Fingerprint
	}
	if ev.ErrorGroup != "" && attached != nil {
		others := 0
		for _, it := range attached.Items {
			if it.Fingerprint != ev.ErrorGroup {
				others++
			}
		}
		ev.OtherErrorGroups = &others
	}
}

// slowOperation 这一环就是变慢的那个服务、又说得出是哪个接口时，给接口名：别的接口碰巧更慢的一次说明不了这一起
func slowOperation(inc *aiops.Incident, laneKey string) string {
	w := inc.What
	if w == nil || w.Kind != aiops.WhatSlow || w.Operation == nil || (laneKey != inc.RootCause && laneKey != inc.Subject) {
		return ""
	}
	return w.Operation.Name
}

// laneErrors 挂在这起事件上、出在这一环的错误；没接上、失败或超时为 nil（原因记日志）
func (q *AIOpsQuery) laneErrors(ctx context.Context, query errorgroups.IncidentErrorsQuery) *errorgroups.IncidentErrors {
	if q.Evidence.Errors == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, laneErrorsTimeout)
	defer cancel()
	got, err := q.Evidence.Errors.ErrorsOfIncident(ctx, query)
	if err != nil {
		chainLog.Warn("读挂在事件上的错误失败，链路证据写明没读到", "incident", query.IncidentID, "lane", query.Service, "err", err)
		return nil
	}
	return got
}

// watchedError 开这起事件的告警条件盯着的那一种错误；不是盯着错误的、或库里已没有那一种时为 nil
func (q *AIOpsQuery) watchedError(ctx context.Context, inc *aiops.Incident) *model.ConditionTargetError {
	t := q.GetIncidentConditionTarget(ctx, inc)
	if t == nil || t.Kind != model.ConditionTargetErrorGroup {
		return nil
	}
	return t.ErrorGroup
}

// laneErrorsBasis 这一环为什么要看错误（自己的错误率异常，或被连带；都不是为空串）、时延异不异常。
// 被连带的一行自己没有信号：它是调用出事的服务失败才连带上的，⛔ 不说成它的错误率异常
func laneErrorsBasis(lane *model.ChainLane, signals []aiops.MemberSignal) (basis string, latency bool) {
	if lane.Role == model.ChainRoleAffected {
		basis = model.LaneErrorsBasisAffected
	}
	for _, s := range signals {
		if s.EntityKey == lane.Entity.Key {
			if aiops.IsErrorRateSignal(s.Metric) {
				basis = model.LaneErrorsBasisErrorRate
			}
			latency = latency || aiops.IsLatencySignal(s.Metric)
		}
	}
	return basis, latency
}
