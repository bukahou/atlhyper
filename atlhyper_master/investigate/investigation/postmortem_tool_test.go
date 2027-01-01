package investigation

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

func TestPostmortemTool_ValidatesAndKeeps(t *testing.T) {
	box := &postmortemBox{}
	tool := newPostmortemTool(box)
	long := strings.Repeat("长", 2001)
	for name, raw := range map[string]string{
		"缺 sections": `{"actionItems":[]}`,
		"正文太长":       `{"sections":{"summary":"` + long + `","impact":"","rootCause":"","recovery":"","improvements":[]},"actionItems":[]}`,
		"后续事项是空的":    `{"sections":{"summary":"a","impact":"","rootCause":"","recovery":"","improvements":[]},"actionItems":[{"text":""}]}`,
		"多了字段":       `{"sections":{"summary":"a","impact":"","rootCause":"","recovery":"","improvements":[]},"actionItems":[],"x":1}`,
	} {
		if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(raw)); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("%s：应退回，实际 %v", name, err)
		}
	}
	if box.take() != nil {
		t.Fatal("不合格的不收")
	}
	good := `{"sections":{"summary":"库内存超限","impact":"下单失败 13 分钟","rootCause":"上限太小","recovery":"调大上限","improvements":["早点告警"]},"actionItems":[{"text":"加告警条件"}]}`
	if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(good)); err != nil {
		t.Fatal(err)
	}
	got := box.take()
	if got == nil || got.Sections.RootCause != "上限太小" || len(got.items()) != 1 || got.items()[0].Text != "加告警条件" {
		t.Errorf("收下：%+v", got)
	}
}

// 复盘正文里出现工具名：退回
func TestPostmortemTool_RejectsToolNames(t *testing.T) {
	box := &postmortemBox{}
	tool := newPostmortemTool(box, "query_logs")
	raw := `{"sections":{"summary":"库内存超限","impact":"下单失败 13 分钟","rootCause":"上限太小","recovery":"调大上限","improvements":["query_logs 查不到日志时早点告警"]},"actionItems":[{"text":"加告警条件"}]}`
	if _, err := tool.Call(context.Background(), "c1", allowAll, []byte(raw)); !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), "query_logs") {
		t.Fatalf("应退回并说出是哪个名字：%v", err)
	}
	if box.take() != nil {
		t.Fatal("不收")
	}
}
