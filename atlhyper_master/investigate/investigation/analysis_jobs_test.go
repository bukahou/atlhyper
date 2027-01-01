package investigation

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
)

// C：深度分析状态跟踪（内存，按事件记最近一次）
func TestAnalysisJobs_Lifecycle(t *testing.T) {
	now := time.Unix(1000, 0)
	j := newAnalysisJobs(func() time.Time { return now })

	if _, ok := j.get("inc-1"); ok {
		t.Fatal("未触发时应查不到")
	}
	if j.start(AnalysisRequest{IncidentID: "inc-1"}, 0) == nil {
		t.Fatal("首次应可启动")
	}
	if j.start(AnalysisRequest{IncidentID: "inc-1"}, 0) != nil {
		t.Error("进行中不得重复启动")
	}
	st, _ := j.get("inc-1")
	if st.State != JobRunning || st.FinishedAt != nil {
		t.Errorf("应为 running：%+v", st)
	}

	now = now.Add(11 * time.Second)
	j.finish("inc-1", nil)
	st, _ = j.get("inc-1")
	if st.State != JobSucceeded || st.FinishedAt == nil || st.ErrorCode != "" {
		t.Errorf("应为 succeeded：%+v", st)
	}
	if j.start(AnalysisRequest{IncidentID: "inc-1"}, 0) == nil {
		t.Error("结束后应可再次启动")
	}
}

func TestAnalysisJobs_FailureCarriesCode(t *testing.T) {
	j := newAnalysisJobs(time.Now)
	cases := map[error]string{
		fmt.Errorf("深度分析失败: AI 配置错误: %w", ai.ErrRoleNotAssigned): "ai_role_unassigned",
		fmt.Errorf("x: %w", context.DeadlineExceeded):            "ai_timeout",
		errors.New("LLM 返回空响应"):                                  "ai_upstream",
	}
	for err, want := range cases {
		j.start(AnalysisRequest{IncidentID: "inc-x"}, 0)
		j.finish("inc-x", err)
		st, _ := j.get("inc-x")
		if st.State != JobFailed || st.ErrorCode != want {
			t.Errorf("%v → %+v, want code %s", err, st, want)
		}
	}
}

// 旧记录不无限累积：结束超过保留期的条目在下次启动时清掉
func TestAnalysisJobs_PrunesOldFinished(t *testing.T) {
	now := time.Unix(1000, 0)
	j := newAnalysisJobs(func() time.Time { return now })
	j.start(AnalysisRequest{IncidentID: "old"}, 0)
	j.finish("old", nil)
	now = now.Add(jobRetention + time.Minute)
	j.start(AnalysisRequest{IncidentID: "new"}, 0)
	if _, ok := j.get("old"); ok {
		t.Error("超过保留期的已结束记录应被清理")
	}
}

// 进行中的分析记下已完成的各轮；结束后不再追加；取到的是副本
func TestAnalysisJobs_StepsWhileRunning(t *testing.T) {
	now := time.Unix(1000, 0)
	j := newAnalysisJobs(func() time.Time { return now })
	j.addStep("inc-1", ai.AnalyzeStep{Round: 1}) // 没在进行中：忽略
	j.start(AnalysisRequest{IncidentID: "inc-1"}, 0)
	j.addStep("inc-1", ai.AnalyzeStep{Round: 1, ToolCalls: []ai.ToolCallRecord{{Tool: "get_events"}}})
	got, _ := j.get("inc-1")
	if len(got.Steps) != 1 || got.Steps[0].ToolCalls[0].Tool != "get_events" {
		t.Fatalf("steps = %+v", got.Steps)
	}
	got.Steps[0].Round = 99
	again, _ := j.get("inc-1")
	if again.Steps[0].Round != 1 {
		t.Error("取到的应是副本")
	}
	j.finish("inc-1", nil)
	j.addStep("inc-1", ai.AnalyzeStep{Round: 2})
	if done, _ := j.get("inc-1"); len(done.Steps) != 1 {
		t.Errorf("结束后不应再追加：%d", len(done.Steps))
	}
}
