package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

func capturePlan(status string, step model.PlanStep) *model.ActionPlan {
	return &model.ActionPlan{ID: "plan-2", Title: "看协程卡在哪", Status: status,
		Change: model.PlanChange{Kind: model.ChangeCaptureProfile, Service: "checkout", Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "checkout"}},
		Steps:  []model.PlanStep{{At: "2026-12-01T00:10:00Z", Status: model.PlanExecuting, Actor: "alice"}, step},
	}
}

// 只抓剖析的方案没有改任何东西：给模型的上下文里不写「达标」「改动保留」（现在与经过两处），写抓到了、没改东西；
// 改过对象的方案照旧。判断与事件「按方案恢复」同一个（PlanChange.ChangesTarget）
func TestBuildPlans_ReadOnlyIsNotAttained(t *testing.T) {
	captured := capturePlan(model.PlanSucceeded, model.PlanStep{At: "2026-12-01T00:10:05Z", Status: model.PlanSucceeded, Code: model.PlanCodeProfileCaptured})
	got := buildPlans([]*model.ActionPlan{captured}, time.UTC)
	for _, bad := range []string{"达标", "改动保留", "改动生效"} {
		if strings.Contains(got, bad) {
			t.Errorf("只抓剖析的方案写了「%s」：%s", bad, got)
		}
	}
	if !strings.Contains(got, "现在：抓到了剖析（只读，没有改任何东西，事件恢复不恢复都不是它的作用）") || !strings.Contains(got, " 抓到了剖析\n") {
		t.Errorf("抓到了：%s", got)
	}
	missed := capturePlan(model.PlanFailed, model.PlanStep{At: "2026-12-01T00:10:05Z", Status: model.PlanFailed, Code: model.PlanCodeProfileUnreached})
	if got := buildPlans([]*model.ActionPlan{missed}, time.UTC); !strings.Contains(got, "现在：没抓到剖析（只读，没有改任何东西）") || !strings.Contains(got, " 没抓到剖析（连不上剖析端口或超时）") {
		t.Errorf("没抓到：%s", got)
	}
	// 种类认不出的不当成改过对象（与事件「按方案恢复」同一个口径）
	unknown := confirmedPlan("")
	unknown.Change.Kind = "from_newer_version"
	if got := buildPlans([]*model.ActionPlan{unknown}, time.UTC); strings.Contains(got, "达标") || !strings.Contains(got, "认不出") {
		t.Errorf("种类认不出的：%s", got)
	}
	if got := buildPlans([]*model.ActionPlan{confirmedPlan("")}, time.UTC); !strings.Contains(got, "现在：达标，改动保留") {
		t.Errorf("改过对象的照旧：%s", got)
	}
}

// 每个状态对改过对象的、只读的两种方案都有说法（新增状态漏了就是空白）
func TestPlanStatusText_AllStatuses(t *testing.T) {
	for _, kind := range []string{model.ChangeScale, model.ChangeCaptureProfile, "from_newer_version"} {
		for status := range planStatusLabels {
			if planStatusText(model.PlanChange{Kind: kind}, status) == "" {
				t.Errorf("%s 的方案状态 %s 没有说法", kind, status)
			}
		}
	}
}
