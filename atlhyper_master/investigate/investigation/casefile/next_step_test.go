package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

func nextStepContext(t *testing.T, details casefiletest.FakeDetails) *prompts.IncidentPromptContext {
	t.Helper()
	inc := &database.AIOpsIncident{ID: "inc-now", ClusterID: "cluster-1", State: "incident", Severity: "critical", StartedAt: casefiletest.HoldOpened, EscalatedAt: &casefiletest.HoldOpened,
		Subject: "shop/deployment/web", RootCause: "shop/deployment/web", Source: database.IncidentSourceDetected}
	e := &Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: inc}}
	if details != nil {
		e.Details = details
	}
	e.Location = time.FixedZone("", 9*3600)
	ev, err := e.AssembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	return ev.PromptContext(0)
}

// 调查开始时就知道这起事件在哪一步、还要好多久算恢复、多久自动关闭，并写明不列进「还不确定」；摘要与深度分析都有
func TestNextStep_InPrompts(t *testing.T) {
	detail := casefiletest.HoldDetail("inc-now", true, 30)
	detail.Source, detail.EscalatedAt = database.IncidentSourceDetected, &casefiletest.HoldOpened
	pc := nextStepContext(t, casefiletest.FakeDetails{"inc-now": detail})
	confirm := detail.Clearing.ConfirmAt.In(time.FixedZone("", 9*3600)).Format("2006-01-02T15:04:05-07:00")
	for name, prompt := range map[string]string{"深度分析": prompts.BuildAnalysisUserPrompt(pc), "摘要": prompts.BuildBackgroundPrompt(pc).User} {
		for _, want := range []string{"## 这起事件现在在哪一步", "已经回落", "到 " + confirm + " 没有回升就算恢复", "保持 10 分钟", "观察 48 小时", "不列进「还不确定」"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s里没有「%s」：%s", name, want, pc.NextStep)
			}
		}
	}
	// 系统提示词里不写这起事件的规则（逐字不变，缓存才不失效）
	if strings.Contains(prompts.BuildBackgroundPrompt(pc).System, "没有回升就算恢复") {
		t.Error("每起不同的内容不能进系统提示词")
	}
}

// 事件页那一份读不到时：规则照写，写明回落的进度没读到
func TestNextStep_DetailUnread(t *testing.T) {
	for name, details := range map[string]casefiletest.FakeDetails{"没接上": nil, "读不到": {}} {
		if pc := nextStepContext(t, details); !strings.Contains(pc.NextStep, "15 以下并保持 10 分钟") || !strings.Contains(pc.NextStep, "这一次没读到") {
			t.Errorf("%s：%s", name, pc.NextStep)
		}
	}
	detail := casefiletest.HoldDetail("inc-now", false, 30)
	detail.State = aiops.StateStable
	if pc := nextStepContext(t, casefiletest.FakeDetails{"inc-now": detail}); pc.NextStep != "" {
		t.Errorf("已关闭的没有这一节：%s", pc.NextStep)
	}
}
