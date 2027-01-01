package incidents

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/slo"
)

var storyAt = time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)

func storyMin(m int) time.Time { return storyAt.Add(time.Duration(m) * time.Minute) }

func storyKinds(list []aiops.IncidentMoment) string {
	out := make([]string, len(list))
	for i, m := range list {
		out[i] = m.Kind
	}
	return strings.Join(out, " ")
}

const storyOrigin = `,"codeOrigin":{"fingerprint":"0123456789abcdef","namespace":"shop","service":"checkout","environment":"","locatedAt":"2026-12-20T02:20:00Z","source":{"repo":"example-org/example-repo"},"primary":null,` +
	`"origin":{"verdict":"introduced","reasons":[],"lines":[],"lastChange":{"sha":"2222222222222222222222222222222222222222","short":"2222222","at":"2026-12-19T10:00:00Z","url":"https://github.com/example-org/example-repo/commit/2222222"},` +
	`"liveSince":{"basis":"history","at":"2026-12-19T10:08:00Z"},"firstSeen":{"at":"%s","basis":"error_group"},"releasesBefore":[],"gapSeconds":120}}`

func storyReport(confidence, tail string) reportsOf {
	return reportsOf{list: []*database.AIReport{{ID: 7, Role: "analysis", CreatedAt: storyMin(20),
		Findings: `{"summary":"s","rootCause":{"statement":"r"},"confirmed":[],"ruledOut":[],"open":[],"confidence":` + confidence + tail + `}`}}}
}

// storyCauses 原因分两栏的报告：两样的把握与查清没有
func storyCauses(direct, root string, directClear, rootClear bool) reportsOf {
	return reportsOf{list: []*database.AIReport{{ID: 7, Role: "analysis", CreatedAt: storyMin(20), Findings: fmt.Sprintf(
		`{"summary":"s","causes":{"direct":{"statement":"a","entityKey":"","confidence":%s,"clear":%t},"root":{"statement":"b","entityKey":"","confidence":%s,"clear":%t},"gap":"g"},`+
			`"rootCause":{"statement":"a b"},"confirmed":[],"ruledOut":[],"open":[],"confidence":%s}`, direct, directClear, root, rootClear, root)}}}
}

// 事件页的几种情况：原因查到哪一步、来龙去脉的时刻
func TestIncidentStory(t *testing.T) {
	ptr := func(at time.Time) *time.Time { return &at }
	base := func(edit func(*aiops.IncidentDetail)) *aiops.IncidentDetail {
		d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: storyAt, Subject: "shop/service/checkout", SubjectType: "service"}}
		d.LastActiveAt, d.RoundStartedAt = storyAt, storyAt
		if edit != nil {
			edit(d)
		}
		return d
	}
	recovered := func(d *aiops.IncidentDetail) { d.State, d.DurationS = aiops.StateRecovery, 19*60 }
	rollout := &fixedChanges{items: []model.ChangeItem{
		{At: storyMin(-1).Format(time.RFC3339), Kind: record.KindRollout, Entity: model.ChangeEntity{Key: "staging/deployment/checkout", Namespace: "staging", Name: "checkout"}, Detail: []byte(`{}`)},
		{At: storyMin(-2).Format(time.RFC3339), Kind: record.KindRollout, Entity: model.ChangeEntity{Key: "shop/deployment/checkout", Namespace: "shop", Name: "checkout"}, Detail: []byte(`{"images":[{"container":"app","from":"example/checkout:3.5.5-aaa1111","to":"example/checkout:3.5.6-abc1234"}]}`)},
	}}
	for _, c := range []struct {
		name    string
		detail  *aiops.IncidentDetail
		reports reportsOf
		job     investigation.AnalysisJob
		state   string
		moments string // 详情
		withInv string // 调查结果（没有结论为空）
	}{
		{"查清了，定位到代码：前面加上提交与上线；第一次出错与开始差 2 分钟，不另列", base(recovered), storyReport("0.9", strings.Replace(storyOrigin, "%s", "2026-12-20T01:58:00Z", 1)), investigation.AnalysisJob{},
			"found", "started recovered", "changed live started recovered"},
		{"老错误又出现：另列第一次出错", base(recovered), storyReport("0.9", strings.Replace(storyOrigin, "%s", "2026-12-19T10:10:00Z", 1)), investigation.AnalysisJob{},
			"found", "started recovered", "changed live first_seen started recovered"},
		{"查完没查清：把握不到门槛", base(nil), storyReport("0.4", ""), investigation.AnalysisJob{}, "unclear", "started", "started"},
		{"原因分两栏：都查清了", base(nil), storyCauses("0.9", "0.8", true, true), investigation.AnalysisJob{}, "found", "started", "started"},
		{"原因分两栏：只查清了直接原因", base(nil), storyCauses("0.9", "0.4", true, false), investigation.AnalysisJob{}, "partial", "started", "started"},
		{"原因分两栏：都没查清", base(nil), storyCauses("0.5", "0.3", false, false), investigation.AnalysisJob{}, "unclear", "started", "started"},
		{"正在查", base(nil), reportsOf{}, investigation.AnalysisJob{IncidentID: "inc-1", State: investigation.JobRunning, StartedAt: storyMin(1)}, "running", "started", ""},
		{"没查过", base(nil), reportsOf{}, investigation.AnalysisJob{}, "none", "started", ""},
		{"计划内（发布）：发布、断开、恢复、关闭", base(func(d *aiops.IncidentDetail) {
			recovered(d)
			d.State, d.DurationS, d.ResolvedAt = aiops.StateStable, 60, ptr(storyMin(11))
			d.Expected = &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, Label: "checkout", Ref: `["shop/Deployment/checkout"]`, Until: storyMin(2)}
		}), reportsOf{}, investigation.AnalysisJob{}, "none", "release started recovered closed", ""},
		{"计划内（维护时段）：没有发布这一刻", base(func(d *aiops.IncidentDetail) {
			d.Expected = &aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Label: "checkout", Until: storyMin(30)}
		}), reportsOf{}, investigation.AnalysisJob{}, "none", "started", ""},
		{"计划内的中断转成正常故障", base(func(d *aiops.IncidentDetail) {
			d.Expected = &aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Label: "夜间维护", Until: storyMin(30), OverdueAt: ptr(storyMin(31))}
		}), reportsOf{}, investigation.AnalysisJob{}, "none", "started overdue", ""},
		{"复发过", base(func(d *aiops.IncidentDetail) { d.Recurrence, d.LastActiveAt = 1, storyMin(50) }), reportsOf{}, investigation.AnalysisJob{}, "none", "started reopened", ""},
		{"归到源头下的", base(func(d *aiops.IncidentDetail) {
			d.RootIncidentID, d.Root = "inc-0", &aiops.IncidentLinkRef{IncidentID: "inc-0"}
		}), reportsOf{}, investigation.AnalysisJob{}, "none", "started", ""},
	} {
		q := NewAIOpsQuery(nil, &chainEngine{detail: c.detail}, nil, nil)
		q.aiReportRepo, q.aiopsAI, q.Changes = c.reports, runningAnalyzer{job: c.job}, rollout
		d, err := q.GetAIOpsIncidentDetail(context.Background(), "inc-1")
		if err != nil {
			t.Fatalf("%s：%v", c.name, err)
		}
		if d.InvestigationState != c.state || storyKinds(d.Moments) != c.moments {
			t.Errorf("%s：%s / %s，要 %s / %s", c.name, d.InvestigationState, storyKinds(d.Moments), c.state, c.moments)
		}
		inv, err := q.GetIncidentInvestigation(context.Background(), "inc-1", nil)
		if err != nil || storyKinds(inv.Moments) != c.withInv || inv.Moments == nil {
			t.Errorf("%s：调查结果的时刻 %s，要 %s（%v）", c.name, storyKinds(inv.Moments), c.withInv, err)
		}
		if isRollout := c.detail.Expected != nil && c.detail.Expected.Kind == aiops.ExpectedKindRollout; (d.ExpectedRelease != nil) != isRollout {
			t.Errorf("%s：只有计划内的发布带那次发布：%+v", c.name, d.ExpectedRelease)
		} else if isRollout && (d.ExpectedRelease.From != "3.5.5-aaa1111" || d.ExpectedRelease.To != "3.5.6-abc1234") {
			t.Errorf("%s：按记下的工作负载找（别的命名空间里同名的不算）、带前后标签：%+v", c.name, d.ExpectedRelease)
		}
		for _, m := range inv.Moments {
			if m.Kind == aiops.MomentChanged && (m.Ref != "2222222" || m.URL == "") {
				t.Errorf("%s：提交带短号与页面：%+v", c.name, m)
			}
		}
	}
	if d, err := NewAIOpsQuery(nil, &chainEngine{}, nil, nil).GetAIOpsIncidentDetail(context.Background(), "inc-9"); d != nil || err != nil {
		t.Errorf("事件号不存在：%+v %v", d, err)
	}
}

type storyHistory struct{ points []apm.TimePoint }

func (h storyHistory) ServiceSeries(context.Context, string, string, string, time.Time, time.Time, time.Duration) (*apm.ServiceTimeSeries, error) {
	return &apm.ServiceTimeSeries{Points: h.points}, nil
}
func (h storyHistory) IngressSeries(context.Context, string, time.Time, time.Time, time.Duration) ([]slo.SLOHistoryPoint, error) {
	return nil, nil
}
func (h storyHistory) EdgeSeries(context.Context, string, string, time.Time, time.Time, time.Duration) (*apm.EdgeSeries, error) {
	return &apm.EdgeSeries{}, nil
}

// 图上的线：开立或并入的条件在同一个指标上设的（几条取最低的）；别的指标、别的条件的不算；没有时画系统的固定门槛（要是它判出来的）
func TestIncidentChain_Line(t *testing.T) {
	svc := aiops.IncidentMember{EntityKey: "shop/service/checkout", EntityType: "service", Namespace: "shop", Name: "checkout"}
	rows := conditionList{rows: []*database.AlertCondition{
		{ID: "c1", Metric: aiops.MetricConditionErrorRate, Op: model.ConditionOpAbove, Threshold: 8, Unit: "percent", TargetJSON: `{}`},
		{ID: "c2", Metric: aiops.MetricConditionErrorRate, Op: model.ConditionOpAbove, Threshold: 5, Unit: "percent", TargetJSON: `{}`},
		{ID: "c3", Metric: aiops.MetricConditionErrorRate, Op: model.ConditionOpAbove, Threshold: 1, Unit: "percent", TargetJSON: `{}`},
		{ID: "c4", Metric: "service.p95", Op: model.ConditionOpAbove, Threshold: 300, Unit: "ms", TargetJSON: `{}`},
	}}
	for _, c := range []struct {
		name, condition, matched, metric string
		value                            float64
		basis                            string
	}{
		{"条件开立、另一条并入：取低的", "c1", "c2", aiops.MetricConditionErrorRate, 5, model.ChainLineCondition},
		{"系统判出来的：固定门槛", "", "", aiops.MetricAPMHighErrorRate, aiops.HighErrorRatePercent, model.ChainLineBuiltin},
		{"按平时比判出来的：没有线", "", "", "apm_error_rate", 0, ""},
		{"并入的条件盯的是别的指标：不画它的线", "", "c4", "apm_error_rate", 0, ""},
	} {
		d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: storyAt, RootCause: svc.EntityKey, ConditionID: c.condition}, Members: []aiops.IncidentMember{svc}}
		if c.condition != "" {
			d.Source = database.IncidentSourceCondition
		}
		if c.matched != "" {
			d.Timeline = []*aiops.IncidentTimeline{{EventType: aiops.TimelineConditionMatched, Detail: `{"conditionId":"` + c.matched + `"}`}}
		}
		q := NewAIOpsQuery(nil, &signalEngine{chainEngine: chainEngine{detail: d}, signals: []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: c.metric, FirstSeen: storyAt}}}, nil, nil)
		q.Conditions, q.History = rows, storyHistory{points: []apm.TimePoint{{Timestamp: storyMin(1), RPS: 1, SuccessRate: 0.5, ErrorCount: 30}}}
		got, err := q.GetIncidentChain(context.Background(), "inc-1", storyMin(5))
		if err != nil {
			t.Fatal(err)
		}
		line := got.Brief.Line
		if (line == nil) != (c.basis == "") || line != nil && (line.Value != c.value || line.Basis != c.basis) {
			t.Errorf("%s：%+v", c.name, line)
		}
	}
}
