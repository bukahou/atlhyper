package tools

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
)

// 共用的几段规则与各角色的系统提示词不按名字介绍工具（介绍了但这个通道没提供，模型会去调不存在的工具；后台摘要根本没有工具）
func TestSharedRulesNameNoTool(t *testing.T) {
	texts := map[string]string{
		"EvidenceRules": prompts.EvidenceRules, "WritingRules": prompts.WritingRules, "Security": prompts.Security,
		"chat":       prompts.BuildChatPrompt(5),
		"analysis":   prompts.BuildAnalysisPrompt(5, "submit_report", prompts.CodeReading{}, nil),
		"postmortem": prompts.BuildPostmortemPrompt(5, 5, "submit_postmortem", prompts.CodeReading{}, nil),
		"background": prompts.BuildBackgroundPrompt(&prompts.IncidentPromptContext{}).System,
	}
	for _, tool := range catalog() {
		for name, text := range texts {
			if strings.Contains(text, tool.Name()) {
				t.Errorf("%s 里点名了工具 %s", name, tool.Name())
			}
		}
	}
	if strings.Contains(prompts.EvidenceRules, "工具") {
		t.Error("证据规则不提工具（下一步写查什么对象的什么数据）")
	}
}

// 收尾工具的名字从调用方传进来（与注册的那个是同一个常量），不写死另一个
func TestPromptNamesItsFinishTool(t *testing.T) {
	analysis := prompts.BuildAnalysisPrompt(5, "finish_a", prompts.CodeReading{}, nil)
	if !strings.Contains(analysis, "finish_a") || strings.Contains(analysis, "submit_report") || strings.Contains(analysis, "submit_postmortem") {
		t.Errorf("分析提示词的收尾工具：%s", analysis)
	}
	pm := prompts.BuildPostmortemPrompt(5, 5, "finish_b", prompts.CodeReading{}, nil)
	if !strings.Contains(pm, "finish_b") || strings.Contains(pm, "submit_postmortem") || strings.Contains(pm, "submit_report") {
		t.Errorf("复盘提示词的收尾工具：%s", pm)
	}
}

// 取证优先级不承诺容器日志（对话里没有 pod.logs.read 的人读不到；分析与复盘只在有被结束后重启的容器时由消息里那一节提示），SLO 用 P95 与目标、预算
func TestAnalysisPromptNoContainerLogs(t *testing.T) {
	p := prompts.BuildAnalysisPrompt(5, "submit_report", prompts.CodeReading{}, nil)
	if strings.Contains(p, "容器日志") || strings.Contains(p, "P99）") || !strings.Contains(p, "P95 对目标") || !strings.Contains(p, "告警条件盯的对象") {
		t.Errorf("分析提示词：%s", p)
	}
	// 系统提示词逐字稳定、不分谁在问：深度分析、复盘、对话的系统提示词都不笼统地让模型去读容器日志；
	// 要日志时指明是应用上报的日志（与资源的现状、事件分开说），不笼统写「日志」让模型以为能读容器的输出
	for name, text := range map[string]string{
		"analysis":   p,
		"postmortem": prompts.BuildPostmortemPrompt(5, 5, "submit_postmortem", prompts.CodeReading{}, nil),
		"chat":       prompts.BuildChatPrompt(5),
	} {
		for _, bad := range []string{"容器日志", "容器的日志", "get_logs", "资源详情、日志、事件", "链路与日志看"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s 提示词里有「%s」", name, bad)
			}
		}
	}
}
