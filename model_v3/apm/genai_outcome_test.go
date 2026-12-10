package apm

import "testing"

// 一次调用按最终是否完成算：中途工具被退回、模型改了再来而最终交了报告的，不算出错
func TestCallFailed(t *testing.T) {
	cases := []struct {
		name                      string
		agents, agentsFailed      int
		lastInferenceFailed, want bool
	}{
		{"调查完成（中途工具被退回过）", 1, 0, false, false},
		{"调查本身失败", 1, 1, false, true},
		{"没有 invoke_agent：最后一轮问模型失败", 0, 0, true, true},
		{"没有 invoke_agent：前面失败、最后一轮成功", 0, 0, false, false},
	}
	for _, c := range cases {
		if got := CallFailed(c.agents, c.agentsFailed, c.lastInferenceFailed); got != c.want {
			t.Errorf("%s：%v，want %v", c.name, got, c.want)
		}
	}
}

func TestIsToolReturned(t *testing.T) {
	for _, typ := range []string{ToolErrorInvalidParams, ToolErrorUnknownTool, ToolErrorPermissionDenied, ToolErrorNotFound} {
		if !IsToolReturned(typ) {
			t.Errorf("%s 是退回给模型的", typ)
		}
	}
	for _, typ := range []string{ToolErrorOther, "timeout", ""} {
		if IsToolReturned(typ) {
			t.Errorf("%s 不是退回", typ)
		}
	}
}
