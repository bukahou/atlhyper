package investigation

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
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

func TestPostmortemUserPrompt_Times(t *testing.T) {
	n := int64(185)
	p := prompts.BuildPostmortemUserPrompt(&prompts.IncidentPromptContext{}, prompts.PostmortemTimes{Notify: &n}, "", nil)
	for _, want := range []string{"通知（开立 → 第一次发出通知）：3 分 5 秒", "接手（第一次通知 → 有人认领；没人认领时取第一次有人批准方案）：没有人认领、也没有人批准方案", "这起事件没有调查结论"} {
		if !strings.Contains(p, want) {
			t.Errorf("用户消息里应有 %q", want)
		}
	}
}

// 模型没交复盘稿：归为「没交报告」（ai_no_report），⛔ 不说成模型服务出错
func TestDraftPostmortem_NoDraftIsNoReport(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	e := NewEnricher(repo, nil, &textOnlyAIService{newMockAIService(`{}`)})
	_, err := e.DraftPostmortem(context.Background(), "inc-test-001", model.PostmortemTimes{}, nil)
	if !errors.Is(err, ai.ErrNoReport) || ai.ErrorCode(err) != ai.CodeNoReport {
		t.Errorf("没交稿应归为没交报告：%v（%s）", err, ai.ErrorCode(err))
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
