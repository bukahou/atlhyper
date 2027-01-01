package tools

import (
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

func catalogNames() []string {
	var names []string
	for _, tool := range catalog() {
		names = append(names, tool.Name())
	}
	return names
}

// unlistedIn 一份清单的说明与参数说明里点名了、清单上却没有的工具（「工具: 被点名的」）
func unlistedIn(defs []llm.ToolDefinition, names []string) []string {
	var listed []string
	for _, d := range defs {
		listed = append(listed, d.Name)
	}
	var out []string
	for _, d := range defs {
		for _, name := range toolkit.UnlistedMentions(d.Description+"\n"+string(d.Parameters), names, listed) {
			out = append(out, d.Name+": "+name)
		}
	}
	return out
}

func levelAllow(level int) toolkit.PermissionCheck {
	return func(p string) bool { return middleware.Allowed(level, middleware.Permission(p)) }
}

// 对话、深度分析、复盘各通道，每一级拿到的清单：说明与参数说明里点名的工具都在这份清单上（MCP 的见 mcpserver）；
// 阳性对照：往 0 级的清单里塞一句点名 0 级没有的 query_traces，核对要报出来
func TestDescriptionsNameOnlyListedTools(t *testing.T) {
	reg := toolkit.NewRegistry()
	reg.Register(catalog()...)
	b, err := toolbase.NewToolBase(reg, &auditRows{}, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	names := catalogNames()
	for _, ch := range []toolbase.Channel{toolbase.ChannelChat, toolbase.ChannelAnalysis, toolbase.ChannelPostmortem} {
		for _, level := range middleware.RoleLevels() {
			defs := b.Definitions(toolbase.Caller{Channel: ch, Allow: levelAllow(level)})
			if len(defs) == 0 {
				t.Fatalf("%s %d 级没有工具", ch, level)
			}
			if bad := unlistedIn(defs, names); len(bad) > 0 {
				t.Errorf("%s %d 级点名了清单上没有的工具：%v", ch, level, bad)
			}
			if again := b.Definitions(toolbase.Caller{Channel: ch, Allow: levelAllow(level)}); fmt.Sprint(again) != fmt.Sprint(defs) {
				t.Errorf("%s %d 级两次渲染不一样", ch, level)
			}
		}
	}

	defs := b.Definitions(toolbase.Caller{Channel: toolbase.ChannelChat, Allow: levelAllow(0)})
	for i := range defs {
		if defs[i].Name == "query_slo" {
			defs[i].Description += "具体的慢请求用 query_traces。"
		}
	}
	if bad := unlistedIn(defs, names); len(bad) != 1 || bad[0] != "query_slo: query_traces" {
		t.Errorf("阳性对照没报出来：%v", bad)
	}
}

// 说明、参数说明、「这里拿不到」里点名别的工具一律经 Mentions：清单上只有它自己时，渲染出来的不点名任何别的工具
func TestToolsNameOthersOnlyThroughMentions(t *testing.T) {
	names := catalogNames()
	for _, tool := range catalog() {
		self := func(n string) bool { return n == tool.Name() }
		for _, ceiling := range []toolkit.Sensitivity{toolkit.S0Shape, toolkit.S2Credential} {
			d := tool.DefinitionFor(ceiling, self)
			if bad := toolkit.UnlistedMentions(d.Description+"\n"+string(d.Parameters), names, []string{tool.Name()}); len(bad) > 0 {
				t.Errorf("%s（上限 %s）写死点名了 %v", tool.Name(), ceiling, bad)
			}
		}
	}
}
