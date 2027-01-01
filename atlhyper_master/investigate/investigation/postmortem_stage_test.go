package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
)

// 起草复盘的提示词按事件现在的阶段写：系统提示词不预设「已经恢复」（逐字不变，阶段写在用户消息里）；
// 还在恢复观察的不写成已经恢复，失联关闭的写不知道是否恢复；已经恢复并关闭的照旧
func TestDraftPostmortem_PromptFollowsStage(t *testing.T) {
	closedAt := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	lostAt := closedAt.Format(time.RFC3339)
	var recover int64 = 780
	cases := []struct {
		name, state, reason string
		times               model.PostmortemTimes
		want, unwanted      []string
	}{
		{"恢复观察中", "recovery", "", model.PostmortemTimes{RecoverSeconds: &recover},
			[]string{"还在观察是否稳定"}, []string{"已经恢复的事件"}},
		{"已恢复并关闭", "stable", "recovered", model.PostmortemTimes{RecoverSeconds: &recover},
			[]string{"请为以下已经恢复的事件起草复盘"}, []string{"还在观察"}},
		{"失联关闭", "stable", "stale", model.PostmortemTimes{LostClosedAt: &lostAt},
			[]string{"因失联而关闭", "实际何时恢复不知道"}, []string{"已经恢复的事件"}},
	}
	var system string
	for _, c := range cases {
		inc := casefiletest.MakeTestIncident()
		inc.State, inc.CloseReason = c.state, c.reason
		if c.state == "stable" {
			inc.ResolvedAt = &closedAt
		}
		repo := &casefiletest.MockIncidentRepo{Incident: inc, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
		svc := &promptCapturingAIService{mockAIService: newMockAIService(`{}`)}
		e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
		_, _ = e.DraftPostmortem(context.Background(), "inc-test-001", c.times, nil)
		if svc.req == nil {
			t.Fatalf("%s：没有调用模型", c.name)
		}
		for _, w := range c.want {
			if !strings.Contains(svc.req.UserPrompt, w) {
				t.Errorf("%s：用户消息里应有 %q", c.name, w)
			}
		}
		for _, w := range c.unwanted {
			if strings.Contains(svc.req.UserPrompt, w) {
				t.Errorf("%s：用户消息里不应有 %q", c.name, w)
			}
		}
		if strings.Contains(svc.req.SystemPrompt, "事件已经恢复") {
			t.Errorf("%s：系统提示词不预设事件已经恢复", c.name)
		}
		if system != "" && svc.req.SystemPrompt != system {
			t.Errorf("%s：系统提示词逐字不变", c.name)
		}
		system = svc.req.SystemPrompt
	}
}
