package aiops

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

type chainStub struct {
	service.Query
	out *model.IncidentChain
	ev  *model.LaneEvidence
	inv *model.IncidentInvestigation
	err error
	// programs 事件开始那会儿谁在用
	programs *model.IncidentPrograms
	id       string
	lane     string
	// access 证据接口交下去的调用人权限
	access model.EvidenceAccess
	// detail 时间线取自它（故障链接口）
	detail    *aiops.IncidentDetail
	detailErr error
}

func (s *chainStub) GetAIOpsIncidentDetail(context.Context, string) (*aiops.IncidentDetail, error) {
	return s.detail, s.detailErr
}

func (s *chainStub) GetIncidentInvestigation(_ context.Context, id string, _ func(string) bool) (*model.IncidentInvestigation, error) {
	s.id = id
	return s.inv, s.err
}

func (s *chainStub) GetLaneEvidence(_ context.Context, id, lane string, _ time.Time, access model.EvidenceAccess) (*model.LaneEvidence, error) {
	s.id, s.lane, s.access = id, lane, access
	return s.ev, s.err
}

func (s *chainStub) GetIncidentChain(_ context.Context, id string, _ time.Time) (*model.IncidentChain, error) {
	s.id = id
	return s.out, s.err
}

func TestIncidentChain_Responses(t *testing.T) {
	var full model.IncidentChain
	contract.Fill(&full, aiops.UsualMs, model.ToneWarn)
	// 枚举字段换成规格里的取值
	lane := &full.Lanes[0]
	lane.Type, lane.Role, lane.Status, lane.Reason = "service", model.ChainRoleRoot, "ok", ""
	lane.Metric.Key, lane.Metric.Unit = "service.p95", "ms"
	lane.Marks[0].Kind = "backoff"
	lane.Health, lane.Peak.Unit, lane.Peak.At = model.ChainHealthProblem, "ms", "2026-11-30T05:00:00Z"
	full.Spread.Marks[0].Kind = model.SpreadMarkFound
	full.Spread.Rows[0].Role, full.Spread.Rows[0].Shape, full.Spread.Rows[0].Metric = model.SpreadSource, model.SpreadCurve, lane.Metric
	full.Brief.Line.Unit, full.Brief.Line.Basis, full.Brief.Suspect.At = "percent", model.ChainLineBuiltin, "2026-11-30T04:58:00Z"
	full.Brief.Impact = []model.Phrase{model.NewPhrase("incident.impact_requests", map[string]any{"count": 418, "pct": 18.0})}
	full.Brief.Nearby = []model.Phrase{model.NewPhrase("incident.nic_dropped", map[string]any{"node": "node-2", "count": 3, "at": "2026-11-30T04:59:30Z"})}
	detail := &aiops.IncidentDetail{}
	contract.Fill(&detail.TimelineView, aiops.UsualMs)
	specTimeline(detail.TimelineView)
	lane.Note, lane.Current.At = model.ChainNoteOnset, "2026-11-30T05:00:00Z"
	linkedAt := "2026-11-30T05:00:00Z"
	lane.Linked.StartedAt = &linkedAt // 拓扑归并带出来的行才有 linked（这里只核对形状）
	lane.Linked.ComparedBy = model.ChainComparedByOpening
	ch := &full.Changes[0]
	ch.Kind, ch.At, ch.Detail, ch.Source, ch.Entity.Kind = "rollout", "2026-11-30T05:00:00Z", json.RawMessage(`{"images":[{"container":"app","from":"a:1","to":"a:2"}],"sidecars":["proxy"],"resourcesChanged":true,"envChanged":true,"restarted":true,"envCount":{"from":1,"to":2},"replicas":{"from":1,"to":2},"scaledBy":"manual","hpa":"web-hpa","kind":"configmap","job":"j-1","result":"succeeded","durationSeconds":30,"kernel":{"from":"6.8.0-1","to":"6.8.0-2"},"nic":"eno1","times":3,"spanSeconds":600,"loose":true,"down":true,"kernelVersion":"6.8.0-2","container":"app","from":"a:1","to":"a:2","template":"a:1","restored":false,"action":"scale","status":"success","commandId":"cmd-1","planId":"plan-1","change":"scale","parts":["probes"],"client":"kubectl-edit","clients":["helm"],"argoApp":"shop","argoRevision":"abc1234","argoAutomated":true,"setting":"probe","op":"update","host":"shop.example.com","conditionId":"c","conditionName":"n","detector":"d","fields":[{"key":"path","from":null,"to":"/"}],"usualAtRelease":{"web":[{"metric":"p99Ms","high":400,"learning":false}]}}`), "k8s", "deployment"
	ch.Origin, ch.After.Parts[0].State, ch.After.Parts[0].Kind = "argocd", model.ReleaseStillWorse, model.ReleaseWorseSlower
	related := model.NewPhrase("changes.related_entry_declared_note", map[string]any{"note": "公网流量先经过它"}) // 入口路径上的组件才有
	ch.Related = &related
	full.OtherChanges = []model.ChangeItem{*ch} // 与这起事件无关的一组，形状相同
	full.ChangeSummary = []model.Phrase{model.NewPhrase("changes.no_deploy_24h", nil)}
	full.Timestamps = []string{"2026-11-30T05:00:00Z"}
	full.Window.From, full.Window.To = "2026-11-30T05:00:00Z", "2026-11-30T05:00:00Z"
	full.EmptyReason = model.ChainEmptyNoDrawableMembers
	before := int64(720)
	ch.BeforeStartSeconds = &before // 早于开始才有
	ended := "2026-11-30T05:09:00Z"
	full.Round.Segments = []model.ChainRoundSegment{{Episode: 2, StartedAt: "2026-11-30T05:00:00Z", EndedAt: &ended}, {Episode: 3, StartedAt: "2026-11-30T05:30:00Z"}}
	for name, c := range map[string]struct {
		stub *chainStub
		code int
	}{
		"成功":     {&chainStub{out: &full, detail: detail}, http.StatusOK},
		"没有这起事件": {&chainStub{err: model.ErrIncidentNotFound}, http.StatusNotFound},
		"读取失败":   {&chainStub{err: errors.New("db down")}, http.StatusInternalServerError},
		"时间线读不到": {&chainStub{out: &full, detailErr: errors.New("db down")}, http.StatusInternalServerError},
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}/chain", NewAIOpsIncidentHandler(c.stub).Chain)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, asOperator(httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-7/chain", nil)))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.stub.id != "inc-7" {
			t.Errorf("%s：编号要交下去，拿到 %q", name, c.stub.id)
		}
		if name == "成功" {
			contract.AssertResponse(t, http.MethodGet, "/api/v2/aiops/incidents/{id}/chain", http.StatusOK, rec.Body.Bytes())
		}
	}
}

func TestLaneEvidence_Responses(t *testing.T) {
	v := 6.0
	sub := model.NewPhrase("evidence.last_at", map[string]any{"at": "2026-11-30T05:20:00Z"})
	others, env := 1, "production"
	full := &model.LaneEvidence{LaneKey: "lane-data/pod/db-0", Sections: []model.EvidenceSection{{Kind: model.EvidenceKindKV, Title: model.NewPhrase("evidence.containers", nil),
		Items: []model.EvidenceItem{{Tone: model.ToneCrit, Text: model.NewPhrase("evidence.event", map[string]any{"reason": "OOMKilling", "count": 6}), Sub: &sub}},
		Rows:  []model.EvidenceRow{{Label: model.NewPhrase("kv.restarts", map[string]any{"container": "db"}), Value: &v, Unit: "", Text: "", Tone: model.ToneWarn}}}},
		Why:               &model.EvidenceWhy{Tone: model.ToneCrit, Phrase: model.NewPhrase("why.root_first", nil), Source: "rules"},
		InvestigationHeld: &model.EvidenceHeld{Pct: 60, MinPct: 70},
		TraceFocus:        model.TraceFocusErrorGroup, ErrorGroup: "0123456789abcdef", OtherErrorGroups: &others,
		TracedService: &model.LaneTracedService{Service: "checkout", Namespace: "shop", Environment: &env}}
	for name, c := range map[string]struct {
		query string
		stub  *chainStub
		code  int
	}{
		"成功":      {"lane=data%2Fpod%2Fdb-0", &chainStub{ev: full}, http.StatusOK},
		"缺 lane":  {"", &chainStub{ev: full}, http.StatusBadRequest},
		"链里没有这一环": {"lane=x", &chainStub{err: model.ErrLaneNotFound}, http.StatusNotFound},
		"读取失败":    {"lane=x", &chainStub{err: errors.New("db")}, http.StatusInternalServerError},
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}/evidence", NewAIOpsIncidentHandler(c.stub).Evidence)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-7/evidence?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if name == "成功" {
			if c.stub.lane != "data/pod/db-0" {
				t.Errorf("lane 要原样交下去：%q", c.stub.lane)
			}
			contract.AssertResponse(t, http.MethodGet, "/api/v2/aiops/incidents/{id}/evidence", http.StatusOK, rec.Body.Bytes())
		}
	}
}

var rejectedPoints = []aiops.InvestigationRejectedPoint{{Round: 2, Field: "proposals[0].change.image", Section: "change", Category: "invalid_value", Detail: "写成 shop/web:latest"}}

func TestInvestigation_Responses(t *testing.T) {
	full := &model.IncidentInvestigation{Status: model.InvestigationDone, ReportID: 7, StartedAt: "2026-11-30T05:21:00Z", Trigger: "auto", DurationMs: 41000, Structured: true,
		Findings: model.InvestigationFindings{Summary: "s", RootCause: model.InvestigationRoot{Statement: "内存不够", EntityKey: "data/pod/db-0"},
			Causes:    &model.InvestigationCauses{Direct: model.InvestigationCause{Statement: "内存超限被终止", EntityKey: "data/pod/db-0", Confidence: 0.9, Clear: true}, Root: model.InvestigationCause{Statement: "数据涨得快", Confidence: 0.4}, Gap: "没有数据量的曲线"},
			Confirmed: []model.InvestigationPoint{{Statement: "最早", Basis: "早 1 分钟", EntityKey: "data/pod/db-0", Key: "db-first"}}, RuledOut: []model.InvestigationPoint{{Statement: "不是发布", Basis: "24 小时没变更", EntityKey: "x", Key: "recent-deploy"}}, Open: []model.InvestigationPoint{{Statement: "为什么涨得快", Basis: "缺数据", EntityKey: "y", Key: "fast-growth"}}, Confidence: 0.8,
			InvestigationCodeColumns: model.InvestigationCodeColumns{CodeLocations: []model.InvestigationCodeLocation{{Repo: "example-org/example-repo", Revision: strings.Repeat("3", 40), Path: "internal/checkout/api.go", StartLine: 180, EndLine: 190,
				Role: model.CodeRoleErrorSite, Statement: "没判空", Basis: "调用栈第 0 帧", URL: "https://github.com/example-org/example-repo/blob/x/internal/checkout/api.go#L180-L190"}},
				CodeFixes: []model.InvestigationCodeFix{{Key: "nil-check", Repo: "example-org/example-repo", Path: "internal/checkout/api.go", StartLine: 188, EndLine: 188, Title: "先判空",
					Rationale: "空购物车", Suggestion: "if cart == nil {}", Revision: strings.Repeat("3", 40), URL: "https://github.com/example-org/example-repo/blob/x/internal/checkout/api.go#L188"}}},
			CodeOrigin: &model.InvestigationCodeOrigin{Fingerprint: "0123456789abcdef", Namespace: "shop", Service: "checkout", Environment: "dev", LocatedAt: "2026-11-30T05:20:00Z",
				Source:  model.CodeSourceRef{Repo: "example-org/example-repo", Revision: strings.Repeat("3", 40), Short: "3333333", RepoBasis: "image", RevisionBasis: "image", SampleRevision: "pod"},
				Primary: &model.ErrorCodePrimary{FrameIndex: 0, RepoPath: "internal/checkout/api.go", Line: 188, Function: "checkout.Pay", URL: "https://github.com/example-org/example-repo/blob/x/internal/checkout/api.go#L188"},
				Origin: model.CodeOrigin{Verdict: "preexisting", Reasons: []string{"error_before_change"}, Lines: []model.CodeLineRange{{FrameIndex: 0, Path: "internal/checkout/api.go", From: 185, To: 191}},
					LastChange:     &model.CodeCommitRef{SHA: strings.Repeat("2", 40), Short: "2222222", Title: "改结算", Author: "dev-a", At: "2026-11-29T01:00:00Z", URL: "https://github.com/example-org/example-repo/commit/2", FrameIndex: 0},
					LiveSince:      &model.CodeLiveSince{At: "2026-11-29T02:00:00Z", Revision: "2222222", Basis: "history", HistoryFrom: "2026-11-20T00:00:00Z"},
					FirstSeen:      &model.CodeFirstSeen{At: "2026-11-28T00:00:00Z", Basis: "error_group"},
					ReleasesBefore: []model.CodeReleaseNear{{At: "2026-11-27T00:00:00Z", Workload: "shop/deployment/checkout", FromRevision: "1111111", ToRevision: "2222222", Compared: true, Commits: 2, TouchedStackFiles: []string{"internal/checkout/api.go"}}},
					GapSeconds:     func() *int64 { g := int64(60); return &g }()}}},
		Proposals: []model.InvestigationProposal{{Title: "调到 1Gi", Rationale: "估算", Command: "kubectl ...", Change: func() *model.PlanChange {
			three := int32(3)
			return &model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres",
				Replicas: &three, Image: "postgres:16", Requests: map[string]string{"cpu": "1"}, Limits: map[string]string{"memory": "1Gi"}}
		}()}},
		Steps: []model.InvestigationStep{{Round: 1, Tool: "get_cluster_risk", Summary: "62", Changes: []model.InvestigationSubmittedChange{}, Rejections: []model.InvestigationRejection{}},
			{Round: 1, Tool: "query_logs", Summary: "<REDACTED:url_userinfo>", Redacted: 1, Narrowed: &command.Narrowing{Attributes: 3, Fields: 0, Rows: 1},
				Changes: []model.InvestigationSubmittedChange{}, Rejections: []model.InvestigationRejection{}},
			{Round: 1, Tool: "query_logs", Withheld: &model.AIToolWithheld{Reason: model.AIToolWithheldExpired, Label: "logs", Permission: "logs.read", RetentionDays: 30},
				Changes: []model.InvestigationSubmittedChange{}, Rejections: []model.InvestigationRejection{}},
			{Round: 1, Tool: "query_cluster", Target: "shop/web-1", Withheld: &model.AIToolWithheld{Reason: model.AIToolWithheldCeiling, Label: "container_logs",
				ViewAt: &model.AIToolViewAt{Kind: "pod", Namespace: "shop", Name: "web-1"}},
				Changes: []model.InvestigationSubmittedChange{}, Rejections: []model.InvestigationRejection{}},
			{Round: 2, Tool: "submit_report", Summary: "执行失败", Changes: []model.InvestigationSubmittedChange{{Proposal: 0, Change: `{"kind":"set_resources"}`}},
				Rejections: []model.InvestigationRejection{{Field: "proposals[0].change.container", Category: "invalid_value", Detail: "没写"}}}},
		Model: "m", TokensIn: 1, TokensOut: 1, RequestedBy: "alice", Note: "dd 是故意的", NoteMaxLength: 500,
		History: []model.InvestigationHistoryItem{{ReportID: 6, StartedAt: "2026-11-30T05:00:00Z", Trigger: "auto_escalation", RootCause: "内存上限不够", Confidence: 0.88, Structured: true,
			Lead: &model.InvestigationLead{Kind: model.CauseKindRoot, Statement: "内存上限不够", Confidence: 0.88}}},
		RejectedParts: []string{},
		// 之后又查了一次没查完：结论仍是这一份
		LastFailure: &model.InvestigationFailure{ErrorCode: "ai_budget_exhausted", StartedAt: "2026-11-30T06:00:00Z", RequestedBy: "bob", Note: "看一下 DNS",
			RejectedParts: []string{"change"}, ReportRejections: 1, Rejections: rejectedPoints},
		// 形状核对用：done 时实际为空数组，各处只在 failed 且各步不在时给
		Rejections: rejectedPoints, RejectedAt: model.RejectedAtList,
		Conclusion: model.InvestigationStateFound, Moments: []aiops.IncidentMoment{{Kind: aiops.MomentChanged, At: time.Date(2026, 11, 30, 4, 0, 0, 0, time.UTC), Ref: "2222222", URL: "https://github.com/example-org/example-repo/commit/2222222"}}}
	// 交的报告都被退回：失败也带各步（交上去的改动与退回的各处）、退回次数与不合格的栏
	rejected := &model.IncidentInvestigation{Status: model.InvestigationFailed, ErrorCode: "ai_report_rejected", StartedAt: "2026-12-04T13:21:00Z",
		Findings:  model.InvestigationFindings{Confirmed: []model.InvestigationPoint{}, RuledOut: []model.InvestigationPoint{}, Open: []model.InvestigationPoint{}},
		Proposals: []model.InvestigationProposal{}, History: []model.InvestigationHistoryItem{}, NoteMaxLength: 500,
		Steps: []model.InvestigationStep{{Round: 7, Tool: "submit_report", Summary: "执行失败",
			Changes:    []model.InvestigationSubmittedChange{{Proposal: 0, Change: `{"kind":"set_resources","limits":{"memory":"64MiB"}}`}},
			Rejections: []model.InvestigationRejection{{Field: "proposals[0].change.limits.memory", Category: "invalid_value", Detail: "写成 \"64MiB\"……"}}}},
		ReportRejections: 6, RejectedParts: []string{"change", "confirmed", "structure", "directCause", "rootCause", "causeGap"}, Rejections: []aiops.InvestigationRejectedPoint{}, RejectedAt: model.RejectedAtSteps, Moments: []aiops.IncidentMoment{}}
	// 还没查过：自动调查因额度用完没调用，带上哪一项
	skipped := &model.IncidentInvestigation{Status: model.InvestigationNone,
		QuickLook: &model.InvestigationQuickLook{At: "2026-12-08T03:00:00Z", Verdict: model.QuickLookLikely, Likely: "多半是内存漏了", Basis: []string{"上次退出是内存超限"}, Missing: "没看堆"},
		Findings:  model.InvestigationFindings{Confirmed: []model.InvestigationPoint{}, RuledOut: []model.InvestigationPoint{}, Open: []model.InvestigationPoint{}},
		Proposals: []model.InvestigationProposal{}, Steps: []model.InvestigationStep{}, History: []model.InvestigationHistoryItem{}, RejectedParts: []string{}, NoteMaxLength: 500,
		Rejections: []aiops.InvestigationRejectedPoint{}, Moments: []aiops.IncidentMoment{},
		BudgetSkip: &aiops.BudgetExhaustion{Role: "analysis", Period: budget.PeriodDaily, Limit: budget.LimitCalls, ResetsAt: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)}}
	for name, c := range map[string]struct {
		stub *chainStub
		code int
	}{
		"成功":    {&chainStub{inv: full}, http.StatusOK},
		"报告被退回": {&chainStub{inv: rejected}, http.StatusOK},
		"额度用完":  {&chainStub{inv: skipped}, http.StatusOK},
		"读取失败":  {&chainStub{err: errors.New("db")}, http.StatusInternalServerError},
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}/investigation", NewAIOpsIncidentHandler(c.stub).Investigation)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-7/investigation", nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		switch name {
		case "成功":
			// 调查提不了抓剖析（交报告工具里没有只有它用的几项），改动里不会出现
			absent := []string{"budgetSkip.role", "budgetSkip.period", "budgetSkip.limit", "budgetSkip.resetsAt", "quickLook.at", "quickLook.verdict", "quickLook.likely", "quickLook.basis", "quickLook.missing", "quickLook.text"} // 只在 status = none 时有，见「额度用完」
			for _, f := range model.CaptureProfileFields {
				absent = append(absent, "proposals[].change."+f)
			}
			contract.AssertResponse(t, http.MethodGet, "/api/v2/aiops/incidents/{id}/investigation", http.StatusOK, rec.Body.Bytes(), absent...)
		case "报告被退回", "额度用完":
			contract.AssertValid(t, http.MethodGet, "/api/v2/aiops/incidents/{id}/investigation", http.StatusOK, rec.Body.Bytes())
		}
	}
}

// 证据按调用人的权限裁：调查结论要 ai.analyze（与调查接口同一个权限），日志正文要 logs.read，剖析要 profiles.read
func TestLaneEvidence_AccessByLevel(t *testing.T) {
	ev := &model.LaneEvidence{LaneKey: "lane-data/pod/db-0", Sections: []model.EvidenceSection{{Kind: model.EvidenceKindList, Title: model.NewPhrase("evidence.logs_at_onset", nil),
		Items: []model.EvidenceItem{}, Rows: []model.EvidenceRow{}, Locked: true, Permission: model.EvidencePermLogs}},
		Why: &model.EvidenceWhy{Tone: model.ToneCrit, Source: "investigation", Phrase: model.NewPhrase("why.investigation_root", map[string]any{"statement": "内存上限太小"})}}
	for _, c := range []struct {
		principal                     middleware.Principal
		investigation, logs, profiles bool
	}{
		{middleware.Principal{Level: middleware.RoleMember}, false, false, false},
		{middleware.Principal{UserID: 1, Level: middleware.RoleViewer}, false, true, true},
		{middleware.Principal{UserID: 1, Level: middleware.RoleOperator}, true, true, true},
	} {
		stub := &chainStub{ev: ev}
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}/evidence", NewAIOpsIncidentHandler(stub).Evidence)
		req := httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-7/evidence?lane=data%2Fpod%2Fdb-0", nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), c.principal))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		got := []bool{stub.access.Allowed(model.EvidencePermInvestigation), stub.access.Allowed(model.EvidencePermLogs), stub.access.Allowed(model.EvidencePermProfiles)}
		if rec.Code != http.StatusOK || got[0] != c.investigation || got[1] != c.logs || got[2] != c.profiles {
			t.Errorf("level %d：%d %v", c.principal.Level, rec.Code, got)
		}
		contract.AssertValid(t, http.MethodGet, "/api/v2/aiops/incidents/{id}/evidence", rec.Code, rec.Body.Bytes())
	}
}

// 证据里裁剪用的权限名与网关的权限表是同一份
func TestEvidencePermissions_MatchGateway(t *testing.T) {
	for model, gw := range map[string]middleware.Permission{
		model.EvidencePermInvestigation: middleware.PermAIAnalyze,
		model.EvidencePermLogs:          middleware.PermLogsRead,
		model.EvidencePermProfiles:      middleware.PermProfilesRead,
	} {
		if model != string(gw) {
			t.Errorf("%q ≠ %q", model, gw)
		}
	}
}

func (s *chainStub) GetIncidentPrograms(_ context.Context, id string, _ time.Time) (*model.IncidentPrograms, error) {
	s.id = id
	return s.programs, s.err
}

func TestIncidentPrograms_Responses(t *testing.T) {
	at := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	named := model.NewIncidentUsage("node-1", false, metrics.ProgramCPU, model.UsageAtPeak, at, at.Add(time.Hour))
	named.State, named.Total, named.Programs = model.ProgramsOK, 80, []model.IncidentProgram{{Kind: "service", Name: "backup.py", Inside: "cron", Value: 31}, {Kind: "pods", Value: 20}}
	unknown := model.NewIncidentUsage("nas-1", true, metrics.ProgramWrite, model.UsageBefore, at, at.Add(time.Hour))
	for name, c := range map[string]struct {
		stub *chainStub
		code int
	}{
		"说得出与说不出":  {&chainStub{programs: &model.IncidentPrograms{Items: []model.IncidentUsage{named, unknown}}}, http.StatusOK},
		"与用量无关的事件": {&chainStub{programs: &model.IncidentPrograms{Items: []model.IncidentUsage{}}}, http.StatusOK},
		"没有这起事件":   {&chainStub{err: model.ErrIncidentNotFound}, http.StatusNotFound},
		"读取失败":     {&chainStub{err: errors.New("db down")}, http.StatusInternalServerError},
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}/programs", NewAIOpsIncidentHandler(c.stub).Programs)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-7/programs", nil))
		if rec.Code != c.code || c.stub.id != "inc-7" {
			t.Errorf("%s：%d %s，编号 %q", name, rec.Code, rec.Body, c.stub.id)
		}
		switch {
		case c.code != http.StatusOK:
		case len(c.stub.programs.Items) == 0:
			if got := strings.TrimSpace(rec.Body.String()); got != `{"items":[]}` {
				t.Errorf("%s：%s", name, got)
			}
		default:
			contract.AssertResponse(t, http.MethodGet, "/api/v2/aiops/incidents/{id}/programs", http.StatusOK, rec.Body.Bytes())
		}
	}
}
