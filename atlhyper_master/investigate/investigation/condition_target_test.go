package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

type fakeTargets map[string]*model.ConditionTargetView

func (f fakeTargets) DescribeTarget(_ context.Context, id string) (*model.ConditionTargetView, error) {
	v, ok := f[id]
	if !ok {
		return nil, model.ErrConditionNotFound
	}
	return v, nil
}

// 条件盯指纹 A 的一种错误，同一服务同一时段另有更多的错误 B：起草与调查的上下文写出 A（指纹、操作、类型）并要求先看它，不出现 B
func TestAnalysisContextHasConditionTarget(t *testing.T) {
	repo := sandboxIncident()
	repo.incident.Source, repo.incident.ConditionID = database.IncidentSourceCondition, "cond-1"
	aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
	e := NewEnricher(repo, &historyReportRepo{}, aiSvc)
	e.SetAnalysisToolPolicy(2, func(string) bool { return true })
	e.SetConditionTargets(fakeTargets{"cond-1": model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{
		Fingerprint: "0123456789abcdef", Service: "checkout", Namespace: "shop", Type: "TimeoutError", Operation: "POST /api/pay"})})
	e.SetTimeZone(time.UTC)
	if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil); err != nil {
		t.Fatal(err)
	}
	prompt := aiSvc.req.UserPrompt
	for _, want := range []string{"告警条件盯的对象", "指纹 0123456789abcdef", "服务 shop/checkout", "操作 POST /api/pay", "类型 TimeoutError", "先看这一种错误本身"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("上下文里应有 %q", want)
		}
	}
	if strings.Contains(prompt, "fedcba9876543210") || strings.Contains(prompt, "query_errors") {
		t.Errorf("不出现别的错误，也不写工具名")
	}

	// 条件已删除：写明无从得知
	e.SetConditionTargets(fakeTargets{})
	if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aiSvc.req.UserPrompt, "告警条件已经删除") {
		t.Errorf("条件删除后要写明：%s", aiSvc.req.UserPrompt[:200])
	}
}

// 调用别人出的错，分析的权限没有 traces.read 时不写被调的路径（与错误页同一条规则）
func TestConditionTargetHidesCallPathWithoutTraces(t *testing.T) {
	v := model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{Fingerprint: "0123456789abcdef", Service: "gw", Namespace: "shop",
		Operation: "POST /history.v1.HistoryService/GetProgress", Call: true})
	text := describeConditionTarget(v.ForReader(false))
	if strings.Contains(text, "GetProgress") || !strings.Contains(text, "调用别人") {
		t.Errorf("被调的路径要隐去：%s", text)
	}
	if !strings.Contains(describeConditionTarget(v.ForReader(true)), "GetProgress") {
		t.Errorf("有权限时写出被调的路径")
	}
}
