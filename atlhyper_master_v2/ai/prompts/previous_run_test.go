package prompts

import (
	"strings"
	"testing"
)

// 被结束后又重启的容器：深度分析与复盘（能调工具）的消息里提示可以读上一次运行的日志；后台摘要（不能调工具）不写
func TestPreviousRunsOnlyWhereToolsExist(t *testing.T) {
	ctx := &IncidentPromptContext{IncidentSummary: "s", PodStates: "shop/pod/web-1:\n  容器 app: 当前 running | 重启 3 次 | 上次退出: OOMKilled\n",
		PreviousRuns: "- Pod shop/web-1 的容器 app\n"}
	for name, text := range map[string]string{
		"analysis":   BuildAnalysisUserPrompt(ctx),
		"postmortem": BuildPostmortemUserPrompt(ctx, PostmortemTimes{}, "", nil),
	} {
		if !strings.Contains(text, "## 被结束后又重启的容器") || !strings.Contains(text, "Pod shop/web-1 的容器 app") ||
			!strings.Contains(text, "上一次运行") || !strings.Contains(text, "「Pod 容器状态」") {
			t.Errorf("%s：\n%s", name, text)
		}
	}
	if bg := BuildBackgroundPrompt(ctx); strings.Contains(bg.User, "上一次运行") || strings.Contains(bg.System, "上一次运行") {
		t.Errorf("后台摘要不能调工具，不写：\n%s", bg.User)
	}
	empty := &IncidentPromptContext{IncidentSummary: "s"}
	if strings.Contains(BuildAnalysisUserPrompt(empty), "被结束后又重启") {
		t.Error("没有这样的容器时不写这一节")
	}
}
