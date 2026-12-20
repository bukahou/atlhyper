package prompts

import (
	"strings"
	"testing"
)

// 「查代码」一段：工具名按这一次的清单点名（清单上没有的不出现）；同一份清单两次渲染逐字相同；数值从调用方的常量来
func TestCodeReading_Render(t *testing.T) {
	c := CodeReading{ReadFile: "read_x", History: "history_x", ReadCommit: "commit_x", MaxToolCalls: 30, SubmitTool: "submit_x", MaxSuggestionLines: 40}
	all := func(string) bool { return true }
	got := c.Render(all)
	for _, want := range []string{"（read_x）", "（history_x）", "（commit_x）", "最多调用 30 次", "用 submit_x 交，先交它再交报告", "最多 40 行", CodeSection} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	if got != c.Render(all) {
		t.Error("同一份清单两次渲染不同")
	}
	onlyRead := c.Render(func(n string) bool { return n == "read_x" })
	if strings.Contains(onlyRead, "history_x") || strings.Contains(onlyRead, "commit_x") || strings.Contains(onlyRead, "submit_x") || !strings.Contains(onlyRead, "read_x") {
		t.Errorf("清单上没有的工具不点名：\n%s", onlyRead)
	}
	if !strings.Contains(onlyRead, "写进正文") {
		t.Errorf("清单上没有交代码两栏的工具时写进正文：\n%s", onlyRead)
	}
	none := c.Render(nil)
	for _, name := range []string{"read_x", "history_x", "commit_x"} {
		if strings.Contains(none, name) {
			t.Errorf("一个都没有时不点名 %s：\n%s", name, none)
		}
	}
	if !strings.Contains(none, "读不了代码") {
		t.Errorf("读不了代码时照那一节写：\n%s", none)
	}
	pm := CodeReading{ReadFile: "read_x", MaxToolCalls: 30}.Render(all)
	if strings.Contains(pm, "submit_x") || strings.Contains(pm, "先交它再交报告") || !strings.Contains(pm, "写进正文") {
		t.Errorf("复盘没有两栏：\n%s", pm)
	}
}
