package aiops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

type statsQuery struct {
	stubIncidentQuery
	stats *aiops.IncidentStats
}

func (s *statsQuery) GetAIOpsIncidentStats(context.Context, string, time.Time) (*aiops.IncidentStats, error) {
	return s.stats, nil
}

func fillWhat(w *aiops.IncidentWhat) {
	w.Kind, w.Number.Bound, w.Condition.Op, w.Script.Over, w.Container.Over = aiops.WhatFailing, aiops.UsualMost, aiops.ConditionOpAbove, aiops.ItemOverQuiet, aiops.ItemOverGone
	w.Disk.Role, w.Disk.Over = string(model.DiskRoleData), aiops.ItemOverGone
	w.Middleware.Over, w.Hardware.Over = aiops.ItemOverGone, aiops.ItemOverGone
	for i := range w.Hardware.Findings {
		w.Hardware.Findings[i].Part, w.Hardware.Findings[i].Tone = "disk", "warn"
	}
	for i := range w.Middleware.Findings {
		w.Middleware.Findings[i].Tone = "warn"
	}
}

// 各字段都填上（枚举取合法值），以能看操作人的人请求：响应与规格逐项一致
func filledIncident() aiops.Incident {
	var inc aiops.Incident
	contract.Fill(&inc, aiops.StateIncident, aiops.SourceAPMServices, aiops.EvidenceReused, aiops.UsualMs)
	fillWhat(inc.What)
	inc.Severity, inc.CloseReason, inc.Source, inc.PostmortemStatus = "high", "recovered", "detected", "draft"
	inc.PeakRiskLevel = "warning"
	inc.OwnerStatus = aiops.OwnerClaimed
	if inc.Detector != nil {
		inc.Detector.Key = "probe_unreachable"
	}
	if inc.Expected != nil {
		inc.Expected.Kind = aiops.ExpectedKindRollout
	}
	if inc.Root != nil {
		inc.Root.Severity = "medium"
		fillWhat(inc.Root.What)
	}
	for i := range inc.Impacted {
		inc.Impacted[i].IncidentID = "inc-impacted" // 和这一起不是同一起，才会合成一行
		inc.Impacted[i].Severity = "medium"
		fillWhat(inc.Impacted[i].What)
	}
	if inc.Blamed != nil {
		inc.Blamed.Kind = aiops.SharedDatabase
	}
	if inc.CoGroup != nil {
		inc.CoGroup.Kind = "replicas"
		for i := range inc.CoGroup.Members {
			inc.CoGroup.Members[i].Severity = "high"
			fillWhat(inc.CoGroup.Members[i].What)
		}
	}
	return inc
}

func asOperator(r *http.Request) *http.Request {
	return r.WithContext(middleware.WithPrincipal(r.Context(), middleware.Principal{UserID: 1, Name: "ops", Level: middleware.RoleOperator}))
}

func TestIncidentEndpoints_MatchSpec(t *testing.T) {
	inc := filledIncident()
	var detail aiops.IncidentDetail
	contract.Fill(&detail, aiops.StateIncident, aiops.SourceAPMServices, aiops.EvidenceReused, aiops.UsualMs)
	detail.Incident = inc
	// 规格里是枚举的纯字符串字段：填合法值
	detail.EvidenceStatus = "recorded"
	if detail.ActualRecovery != nil {
		detail.ActualRecovery.Basis = aiops.ActualRecoveryPodsReady
		detail.ActualRecovery.UnknownReason = aiops.RecoveryUnknownNoReadyState
	}
	detail.Verdict.Template, detail.Verdict.MemberNoun, detail.Verdict.Suffix = "some_members", "pod", "unavailable_percent"
	for i := range detail.Members {
		detail.Members[i].StatusTone = "ok"
	}
	if detail.Headline != nil {
		detail.Headline.Signal = "restarts"
	}
	for i := range detail.Evidence {
		detail.Evidence[i].Signal = "restarts"
	}
	specTimeline(detail.TimelineView)
	detail.RecurRule = aiops.RecurRuleSame
	detail.InvestigationState = model.InvestigationStateFound
	detail.NewUsual.Status = aiops.NewUsualStatusAccepted
	for i := range detail.NewUsual.Items {
		detail.NewUsual.Items[i].Metric, detail.NewUsual.Items[i].EndReason, detail.NewUsual.Items[i].Usual.Unit = aiops.MetricSustainedLatency, "", aiops.UsualMs
	}

	for i := range detail.Moments {
		detail.Moments[i].Kind = aiops.MomentStarted
	}
	detail.Showcase = []string{aiops.ShowcaseErrors}
	detail.ImpactsStatus, detail.ImpactsUnchecked = aiops.ImpactsStatusOK, []string{aiops.ImpactSourceProbe}
	for i := range detail.Impacts {
		detail.Impacts[i].Kind, detail.Impacts[i].Edge, detail.Impacts[i].Source = "service", "calls", aiops.ImpactSourceCallerEdge
	}
	if detail.RootNote != nil {
		detail.RootNote.Code = aiops.RootNoteUnder
	}
	var stats aiops.IncidentStats
	contract.Fill(&stats)
	var planned aiops.PlannedRepeat
	contract.Fill(&planned)
	planned.Expected.Kind = aiops.ExpectedKindWindow
	causes := map[string]*model.IncidentCause{inc.ID: {State: model.InvestigationStatePartial, Statement: "s", Gap: "g"}}
	target := model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{Fingerprint: "0123456789abcdef", Service: "s", Namespace: "n", Type: "T", Operation: "op"})
	h := NewAIOpsIncidentHandler(&statsQuery{stubIncidentQuery: stubIncidentQuery{incidents: []*aiops.Incident{&inc}, detail: &detail, target: target, planned: []aiops.PlannedRepeat{planned}, causes: causes, envGroups: map[string]string{inc.ID: "production"}}, stats: &stats})

	for _, c := range []struct {
		path, target string
		handle       http.HandlerFunc
		pathID       string
	}{
		{"/api/v2/aiops/incidents", "/api/v2/aiops/incidents?cluster_id=c1", h.List, ""},
		{"/api/v2/aiops/incidents/stats", "/api/v2/aiops/incidents/stats?cluster_id=c1", h.Stats, ""},
		{"/api/v2/aiops/incidents/{id}", "/api/v2/aiops/incidents/inc-1", h.Detail, "inc-1"},
	} {
		req := asOperator(httptest.NewRequest(http.MethodGet, c.target, nil))
		if c.pathID != "" {
			req.SetPathValue("id", c.pathID)
		}
		rec := httptest.NewRecorder()
		c.handle(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.path, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodGet, c.path, http.StatusOK, rec.Body.Bytes())
	}
}

// specTimeline contract.Fill 填出来的时间线里，枚举字段换成规格里的取值（详情与故障链的时间线共用）
func specTimeline(view []aiops.IncidentTimelineItem) {
	for i := range view {
		view[i].Kind = "claimed"
		if d := view[i].Detector; d != nil {
			d.Key = "cert_expiring"
		}
		if p := view[i].Plan; p != nil {
			p.TakenOver = &aiops.PlanTakenOver{Kind: model.PlanTakenByWriter, By: "kubectl-edit", At: "2026-12-01T05:01:00Z"}
			p.Execution = model.PlanExecConfirmed
			p.Change = "set_resources"
			for j := range p.Gaps {
				p.Gaps[j].Need = "fresh_data"
			}
		}
		if x := view[i].Expected; x != nil {
			x.Kind, x.Reason = aiops.ExpectedKindRollout, aiops.OverdueStillDown
		}
		if sk := view[i].Skip; sk != nil {
			sk.Reason, sk.Scope, sk.GroupKind, sk.Trigger = aiops.InvestigationSkipDailyCap, aiops.InvestigationScopeSubject, "replicas", "state_escalated"
			if sk.Budget != nil {
				sk.Budget.Period, sk.Budget.Limit = "daily", "calls"
			}
		}
		if c := view[i].Cap; c != nil {
			c.Reason, c.RiskSeverity, c.Ceiling = aiops.SeverityCapOldVersionServing, "critical", "high"
		}
		for j := range view[i].NewUsual {
			item := &view[i].NewUsual[j]
			item.Metric, item.EndReason = aiops.MetricSustainedErrorRate, aiops.NewUsualUndone
		}
		if f := view[i].Failure; f != nil {
			f.Role, f.Trigger, f.RejectedParts, f.ErrorCode = aiops.InvestigationRoleAnalysis, "manual", []string{"change"}, "ai_report_rejected"
			f.Rejections = []aiops.InvestigationRejectedPoint{{Round: 1, Field: "summary", Section: "summary", Category: "too_long", Detail: "x"}}
		}
	}
}
