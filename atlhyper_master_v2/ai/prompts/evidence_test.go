package prompts

import (
	"strings"
	"testing"
)

// A7：证据规则须覆盖全部三个 AI 角色（A5 只覆盖了对话；后台分析实测仍按 Pod 名称推测原因，
// 并把 AIOps 状态变化写成「健康检查失败」）
func TestAllRolePrompts_ShareEvidenceRules(t *testing.T) {
	prompts := map[string]string{
		"chat":       BuildChatPrompt(5),
		"analysis":   BuildAnalysisPrompt(5, "submit_report", CodeReading{}, nil),
		"background": BuildBackgroundPrompt(&IncidentPromptContext{}).System,
	}
	for role, p := range prompts {
		for _, must := range []string{
			"不得根据组件名称或常识推测原因",
			"原因未知（证据不足）",
			"AIOps 状态变化（healthy / warning / incident）不等于健康检查或探针失败",
			"没有证据时不得断言影响面",
		} {
			if !strings.Contains(p, must) {
				t.Errorf("%s 提示词缺少：%s", role, must)
			}
		}
	}
}

// A10：Pod 容器状态作为证据段落进入后台分析的用户消息（为空时不出现）
func TestBackgroundPrompt_IncludesPodStates(t *testing.T) {
	with := BuildBackgroundPrompt(&IncidentPromptContext{PodStates: "ns/pod/a:\n  容器 app: 当前 waiting(CrashLoopBackOff) | 重启 5 次 | 上次退出: Error\n"})
	if !strings.Contains(with.User, "## Pod 容器状态") || !strings.Contains(with.User, "上次退出: Error") {
		t.Errorf("应包含 Pod 容器状态段落：\n%s", with.User)
	}
	without := BuildBackgroundPrompt(&IncidentPromptContext{})
	if strings.Contains(without.User, "## Pod 容器状态") {
		t.Error("无数据时不应出现该段落")
	}
}

// 深度分析与后台分析看到同一份证据（深度分析曾只有概要 / 实体 / 时间线）
func TestAnalysisUserPrompt_SharesEvidence(t *testing.T) {
	ctx := &IncidentPromptContext{
		IncidentSummary:   "事件概要: x",
		HistoricalContext: "历史相似事件: y",
		PodStates:         "ns/pod/a:\n  容器 app: 当前 running\n",
	}
	got := BuildAnalysisUserPrompt(ctx)
	for _, want := range []string{"事件概要: x", "历史相似事件: y", "## Pod 容器状态", "请开始调查"} {
		if !strings.Contains(got, want) {
			t.Errorf("深度分析 user prompt 缺 %q：\n%s", want, got)
		}
	}
}

// 资源名只能照抄上下文（曾把 ReplicaSet 名当成 Deployment 名）
func TestSystemPrompts_ExactResourceNames(t *testing.T) {
	for name, sys := range map[string]string{
		"background": BuildBackgroundPrompt(&IncidentPromptContext{}).System,
		"analysis":   BuildAnalysisPrompt(5, "submit_report", CodeReading{}, nil),
	} {
		if !strings.Contains(sys, "资源名称只能使用上下文中出现的完整名称") {
			t.Errorf("%s 系统提示词缺资源名规则", name)
		}
	}
}

// 持久化 event 与同时段事件作为证据段落出现（为空时不出现）
func TestPrompts_RenderEventsAndConcurrent(t *testing.T) {
	ctx := &IncidentPromptContext{K8sEvents: "- [Pod ns/p] Unhealthy（累计 6 次）", ConcurrentIncidents: "同时段其他事件 (1 个)"}
	for name, got := range map[string]string{
		"background": BuildBackgroundPrompt(ctx).User,
		"analysis":   BuildAnalysisUserPrompt(ctx),
	} {
		for _, want := range []string{"## K8s 事件（atlhyper 持久化", "Unhealthy（累计 6 次）", "## 同时段其他事件", "同时段其他事件 (1 个)"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s 缺 %q", name, want)
			}
		}
	}
	if empty := BuildBackgroundPrompt(&IncidentPromptContext{}).User; strings.Contains(empty, "## K8s 事件") || strings.Contains(empty, "## 同时段") {
		t.Error("无数据时不应出现这两节")
	}
}

// 规则：不再说「事件只保留 1 小时」了事；同时段多工作负载出事要考虑共同依赖且须有证据
func TestEvidenceRules_PersistedEventsAndCommonDependency(t *testing.T) {
	for _, want := range []string{"持久化事件的查询", "K8s 事件（atlhyper 持久化）", "共同依赖", "待验证假设"} {
		if !strings.Contains(EvidenceRules, want) {
			t.Errorf("EvidenceRules 缺 %q", want)
		}
	}
}

// 写给人看的文字：时间按上下文给的时区写、不写工具名与字段名（调查、复盘、对话都一样）
func TestRolePrompts_WritingRules(t *testing.T) {
	for role, p := range map[string]string{
		"chat":       BuildChatPrompt(5),
		"analysis":   BuildAnalysisPrompt(5, "submit_report", CodeReading{}, nil),
		"postmortem": BuildPostmortemPrompt(5, 5, "submit_postmortem", CodeReading{}, nil),
	} {
		if !strings.Contains(p, WritingRules) {
			t.Errorf("%s 提示词缺少写法规则", role)
		}
	}
}

// 事件证据的第一行说明时间是哪个时区（工具返回的是 UTC）；没给时区时不写这一行
func TestIncidentEvidence_TimeZoneLine(t *testing.T) {
	with := BuildAnalysisUserPrompt(&IncidentPromptContext{TimeZone: "Asia/Tokyo（UTC+09:00）", IncidentSummary: "事件概要"})
	if !strings.Contains(with, "Asia/Tokyo（UTC+09:00）") || strings.Index(with, "Asia/Tokyo") > strings.Index(with, "事件概要") {
		t.Errorf("时区说明在证据最前面：\n%s", with)
	}
	if strings.Contains(BuildPostmortemUserPrompt(&IncidentPromptContext{}, PostmortemTimes{}, "", nil), "时区") {
		t.Error("没给时区时不写")
	}
}

// 写法规则也管对象与指标的写法：对象写「类型 名字」、不写实体键；指标、关系写叫法、不写代码名；交上去的各段文字一样
func TestWritingRules_CoverEntityKeysAndCodeNames(t *testing.T) {
	for _, want := range []string{"实体键", "_cluster/node/", "container_anomaly", "runs_on", "节点 node-1", "依据"} {
		if !strings.Contains(WritingRules, want) {
			t.Errorf("WritingRules 缺 %q", want)
		}
	}
	// 分析提示词自己也按这套说法写：方向用上游 / 下游，不用代码名
	for _, internal := range []string{"upstream", "downstream"} {
		if strings.Contains(BuildAnalysisPrompt(5, "submit_report", CodeReading{}, nil), internal) {
			t.Errorf("analysis 提示词里有 %q", internal)
		}
	}
}

// 交报告、交复盘稿的两份提示词说清：说查过什么、没查到什么时也不写工具名（交上去会按注册表核对、退回）
func TestSubmitPrompts_NoToolNameWhenSayingWhatWasChecked(t *testing.T) {
	for role, p := range map[string]string{
		"analysis":   BuildAnalysisPrompt(5, "submit_report", CodeReading{}, nil),
		"postmortem": BuildPostmortemPrompt(5, 5, "submit_postmortem", CodeReading{}, nil),
	} {
		if !strings.Contains(p, "没查到什么时也一样") || !strings.Contains(p, "出现工具名会退回") {
			t.Errorf("%s 提示词没说清查过什么时也不写工具名", role)
		}
	}
	if strings.Contains(BuildChatPrompt(5), "出现工具名会退回") {
		t.Error("对话没有交报告这一步，不写会退回")
	}
}

// 自己能查的不写成叫人去查：深度分析的提示词说清先自己查、查不到写为什么；不再要求「给出下一步应查什么」
func TestAnalysisPrompt_DigsItself(t *testing.T) {
	p := BuildAnalysisPrompt(5, "submit_report", CodeReading{}, nil)
	for _, want := range []string{"你手上的工具能查的", "不写成叫人", "没有采集、没有权限、过了保留期、这一次查询失败", "只看过平均不说「不在下游」", "占上限多少", "那次发布前后", "按来源数个数"} {
		if !strings.Contains(p, want) {
			t.Errorf("深度分析的提示词缺「%s」", want)
		}
	}
	for role, p := range map[string]string{"chat": BuildChatPrompt(5), "analysis": p, "background": BuildBackgroundPrompt(&IncidentPromptContext{}).System} {
		if strings.Contains(p, "下一步应查什么") {
			t.Errorf("%s：还在要求把该查的写成建议", role)
		}
	}
}
