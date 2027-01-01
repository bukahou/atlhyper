package incidents

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 错误详情里挂着的那起事件：有权限时说查到哪一步、把握、有没有改法；没有权限时只说有这起事件
func TestErrorIncident(t *testing.T) {
	at := time.Date(2026, 12, 8, 2, 20, 0, 0, time.UTC)
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", SubjectName: "checkout", State: aiops.StateIncident, StartedAt: at}}
	report := func(findings, proposals string) reportsOf {
		return reportsOf{list: []*database.AIReport{{ID: 7, Role: "analysis", CreatedAt: at, Findings: findings, Proposals: proposals}}}
	}
	const root = `{"summary":"s","rootCause":{"statement":"r"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.9`
	const twoCauses = `{"summary":"s","causes":{"direct":{"statement":"a","entityKey":"","confidence":0.9,"clear":true},"root":{"statement":"","entityKey":"","confidence":0.3,"clear":false},"gap":"g"},` +
		`"rootCause":{"statement":"a b"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.3}`
	cases := []struct {
		name    string
		reports reportsOf
		can     bool
		want    model.ErrorIncidentView
	}{
		{"没有读结论的权限", report(root+"}", `[{"title":"改","rationale":"r"}]`), false, model.ErrorIncidentView{Investigation: "hidden"}},
		{"还没查过", reportsOf{}, true, model.ErrorIncidentView{Investigation: "none"}},
		{"查完，有方案", report(root+"}", `[{"title":"改","rationale":"r"}]`), true, model.ErrorIncidentView{Investigation: "done", ConfidencePct: 90, HasFix: true}},
		{"查完，只有代码修改建议", report(root+`,"codeFixes":[{"key":"k","path":"a.go"}]}`, `[]`), true, model.ErrorIncidentView{Investigation: "done", ConfidencePct: 90, HasFix: true}},
		{"查完，只查清了直接原因", report(twoCauses, `[]`), true, model.ErrorIncidentView{Investigation: "done", ConfidencePct: 30, CauseKind: "direct", CausePct: 90}},
		{"没有读结论的权限：查清了哪一样也不给", report(twoCauses, `[]`), false, model.ErrorIncidentView{Investigation: "hidden"}},
		{"查完，没有改法", report(root+"}", `[]`), true, model.ErrorIncidentView{Investigation: "done", ConfidencePct: 90}},
	}
	for _, c := range cases {
		q := &AIOpsQuery{aiReportRepo: c.reports, aiopsEngine: groupEngine{detail: detail}}
		c.want.ID, c.want.SubjectName, c.want.State = "inc-1", "checkout", "incident"
		if got := q.ErrorIncident(context.Background(), "inc-1", c.can); got == nil || *got != c.want {
			t.Errorf("%s：得到 %+v，期望 %+v", c.name, got, c.want)
		}
	}
	if got := (&AIOpsQuery{aiopsEngine: groupEngine{}}).ErrorIncident(context.Background(), "inc-9", true); got != nil {
		t.Errorf("查不到这起事件：%+v", got)
	}
}
