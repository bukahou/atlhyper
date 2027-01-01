package investigation

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// submitQuickLook 用这一次的工具交一份，返回退回的各处（没退回为空）
func submitQuickLook(t *testing.T, tool *toolkit.Tool, f model.QuickLookFindings) []string {
	t.Helper()
	if f.Basis == nil {
		f.Basis = []string{}
	}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tool.Call(context.Background(), "", allowAll, raw)
	var out []string
	for _, is := range toolkit.Issues(err) {
		out = append(out, is.Field+" "+is.Category)
	}
	return out
}

func quickLookEvidence() *incidentEvidence {
	return &incidentEvidence{incident: makeTestIncident(), entities: append(makeTestEntities(), &database.AIOpsIncidentEntity{EntityKey: "_cluster/node/worker-3"}),
		historical: []*database.AIOpsIncident{{ID: "inc-old-001"}},
		code:       &codeEvidence{findings: []codeFinding{{fingerprint: "9f2c1d0ab3e4"}}}}
}

// 第一次交的不合格逐处退回；第二次能修的修好收下：长的截在句子上，多的、写着内部叫法的依据去掉，实体键换成名字
func TestQuickLookTool_RejectsOnceThenMends(t *testing.T) {
	long := "节点 worker-3 的内存从 04:10 起一直在涨，涨到上限之后容器被终止。" + strings.Repeat("之后又起来接着涨，", 20)
	bad := model.QuickLookFindings{Verdict: "likely", Likely: "_cluster/node/worker-3 的内存不够用。Pod 被赶走了。",
		Basis:   []string{long, "错误 9f2c1d0ab3e4 在涨", "上次退出是内存超限", "剩余内存 120 MiB", "第五条"},
		Missing: "没看 default/pod/api-abc 的堆"}
	box := &quickLookBox{}
	tool := newQuickLookTool(box, internalWordsOf(quickLookEvidence(), "submit_quick_look"))
	if got, want := submitQuickLook(t, tool, bad), []string{"likely too_many", "basis too_many", "basis[0] too_long", "basis[1] invalid_value"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("退回的各处：%v，要 %v", got, want)
	}
	if box.take() != nil {
		t.Fatal("退回的不收下")
	}
	if got := submitQuickLook(t, tool, bad); got != nil {
		t.Fatalf("第二次修好收下：%v", got)
	}
	want := model.QuickLookFindings{Verdict: "likely", Likely: "节点 worker-3 的内存不够用",
		Basis:   []string{"节点 worker-3 的内存从 04:10 起一直在涨，涨到上限之后容器被终止。", "上次退出是内存超限", "剩余内存 120 MiB"},
		Missing: "没看 Pod default/api-abc 的堆"}
	if got := box.take(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Errorf("收下的：%+v\n要 %+v", got, want)
	}
}

// 说得出、说不出要与那一句对得上：对不上的修不了，每次都退回
func TestQuickLookTool_VerdictMatchesSentence(t *testing.T) {
	for name, f := range map[string]model.QuickLookFindings{
		"说得出却没写":      {Verdict: "likely"},
		"说不出却写了":      {Verdict: "unclear", Likely: "多半是内存"},
		"最可能那句写着错误指纹": {Verdict: "likely", Likely: "错误 9f2c1d0ab3e4 变多"},
	} {
		tool := newQuickLookTool(&quickLookBox{}, internalWordsOf(quickLookEvidence(), "submit_quick_look"))
		for i := range 2 {
			if got := submitQuickLook(t, tool, f); len(got) != 1 || !strings.HasPrefix(got[0], "likely ") {
				t.Errorf("%s 第 %d 次：%v", name, i+1, got)
			}
		}
	}
	box := &quickLookBox{}
	if got := submitQuickLook(t, newQuickLookTool(box, internalWords{}), model.QuickLookFindings{Verdict: "unclear", Missing: "数据库那边的慢查询"}); got != nil || box.take() == nil {
		t.Errorf("说不出的照实收下：%v", got)
	}
}

func TestClipToSentence(t *testing.T) {
	for in, want := range map[string]string{
		"短的。": "短的。",
		"第一句完了。第二句太长了放不下":      "第一句完了。",
		"一句里有停顿，后面还有很多字放不下":    "一句里有停顿…",
		"一二三四五六七八九十一二三四五":      "一二三四五六七八九…",
		"First one. Second is": "First…",
	} {
		if got := clipToSentence(in, 10); got != want {
			t.Errorf("%q → %q，要 %q", in, got, want)
		}
	}
	if got := clipToSentence("It ran out of memory. Then restarted twice", 30); got != "It ran out of memory." {
		t.Errorf("英文截在句号上：%q", got)
	}
}

// 存下的一份：几样都在 findings 里，读回来与刚做完的一样；以前存的只有文字
func TestQuickLook_SavedAndReadBack(t *testing.T) {
	reports := &captureReportRepo{}
	e := NewEnricher(&mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}, reports, newMockAIService(throttleSummary))
	made, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(reports.saved) != 1 {
		t.Fatalf("存了 %d 份", len(reports.saved))
	}
	saved := reports.saved[0]
	if saved.Role != "background" || saved.RootCauseAnalysis != "内存上限不够用" || saved.Summary != "" || saved.Recommendations != "" {
		t.Fatalf("存下的：%+v", saved)
	}
	read, err := reportToSummarizeResponse(saved)
	if err != nil || !reflect.DeepEqual(read.QuickLook, made.QuickLook) || read.Text != "" {
		t.Errorf("读回来：%+v %v", read, err)
	}
	old, err := reportToSummarizeResponse(&database.AIReport{RootCauseAnalysis: "1. 现象", Summary: "变慢了", SimilarIncidents: "null", CreatedAt: time.Now()})
	if err != nil || old.QuickLook != nil || old.Text != "1. 现象\n变慢了" {
		t.Errorf("以前存的：%+v %v", old, err)
	}
}

// 按 strict 发给厂商的参数结构：每个字段都必填，verdict 是枚举，上限写在字段说明里（strict 会去掉长度约束）
func TestQuickLookTool_WireSchema(t *testing.T) {
	raw := claudeWireSchema(t, newQuickLookTool(&quickLookBox{}, internalWords{}).Definition())
	var got struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Enum        []string `json:"enum"`
			Description string   `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Required, []string{"verdict", "likely", "basis", "missing"}) || !reflect.DeepEqual(got.Properties["verdict"].Enum, []string{"likely", "unclear"}) {
		t.Errorf("结构：%s", raw)
	}
	for _, f := range []string{"likely", "basis", "missing"} {
		if !strings.Contains(got.Properties[f].Description, "不超过 120 字") {
			t.Errorf("%s 的说明没写上限：%s", f, got.Properties[f].Description)
		}
	}
}
