package toolbase

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

var (
	viewPolicy = ViewPolicy{ContentRetention: 30 * 24 * time.Hour}
	logsRow    = Stored{Content: "原文", Figure: []byte(`{"kind":"trace"}`), Access: toolkit.Access{Permission: "logs.read", Sensitivity: toolkit.S1Content}, Label: toolkit.LabelLogs, CreatedAt: fixedNow.Add(-time.Hour)}
)

// 读回按当前权限裁：没有存时那项权限的人看到「权限不够」，内容与图都不给；有权限照常
func TestViewHidesWithoutPermission(t *testing.T) {
	got := viewPolicy.View(logsRow, func(p string) bool { return p != "logs.read" }, fixedNow)
	if got.Content != "" || got.Figure != nil || got.Withheld == nil || got.Withheld.Reason != WithheldPermission ||
		got.Withheld.Permission != "logs.read" || got.Withheld.Label != toolkit.LabelLogs {
		t.Errorf("没有权限：%+v", got)
	}
	if got := viewPolicy.View(logsRow, nil, fixedNow); got.Withheld == nil {
		t.Error("没有权限判断一律裁")
	}
	if got := viewPolicy.View(logsRow, allowAll, fixedNow); got.Content != "原文" || got.Withheld != nil || got.Figure == nil {
		t.Errorf("有权限照常：%+v", got)
	}
	shape := Stored{Content: "形状", Access: toolkit.Access{Sensitivity: toolkit.S0Shape}}
	if got := viewPolicy.View(shape, func(string) bool { return false }, fixedNow); got.Content != "形状" {
		t.Errorf("不要权限的照常：%+v", got)
	}
}

// 内容档过了保留期：「已过保留期（N 天）」，即使清理任务还没跑到；形状档不过期；保留期为 0 不过期
func TestViewExpiresS1(t *testing.T) {
	old := logsRow
	old.CreatedAt = fixedNow.Add(-31 * 24 * time.Hour)
	got := viewPolicy.View(old, allowAll, fixedNow)
	if got.Content != "" || got.Withheld == nil || got.Withheld.Reason != WithheldExpired || got.Withheld.RetentionDays != 30 {
		t.Errorf("过期：%+v", got)
	}
	if got := (ViewPolicy{}).View(old, allowAll, fixedNow); got.Withheld != nil {
		t.Errorf("保留期为 0 不过期：%+v", got)
	}
	shape := Stored{Content: "形状", Access: toolkit.Access{Permission: "base.read", Sensitivity: toolkit.S0Shape}, CreatedAt: old.CreatedAt}
	if got := viewPolicy.View(shape, allowAll, fixedNow); got.Withheld != nil {
		t.Errorf("形状档不过期：%+v", got)
	}
	// 清理任务清过的：存的就是「已过保留期」，读回补上天数
	cleared := Stored{Access: logsRow.Access, Label: logsRow.Label, Withheld: &Withheld{Reason: WithheldExpired, Label: toolkit.LabelLogs}}
	if got := viewPolicy.View(cleared, allowAll, fixedNow); got.Withheld.RetentionDays != 30 {
		t.Errorf("清过的：%+v", got.Withheld)
	}
}

// 存时就没存的（凭据档）照旧是占位，不论权限；回放给模型的话按原因说
func TestViewKeepsStoredPlaceholder(t *testing.T) {
	s2 := Stored{Access: toolkit.Access{Permission: "pod.logs.read", Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelContainerLogs,
		Withheld: &Withheld{Reason: WithheldSensitivity, Label: toolkit.LabelContainerLogs}, CreatedAt: fixedNow}
	got := viewPolicy.View(s2, allowAll, fixedNow)
	if got.Withheld == nil || got.Withheld.Reason != WithheldSensitivity || got.Content != "" {
		t.Errorf("%+v", got)
	}
	for reason, want := range map[WithheldReason]string{
		WithheldSensitivity: "正文不保存",
		WithheldPermission:  "权限",
		WithheldExpired:     "30 天",
	} {
		if text := ReplayText(Withheld{Reason: reason, RetentionDays: 30}); !strings.Contains(text, want) || !strings.HasPrefix(text, "这一步的结果已不保留") {
			t.Errorf("%s：%s", reason, text)
		}
	}
}
