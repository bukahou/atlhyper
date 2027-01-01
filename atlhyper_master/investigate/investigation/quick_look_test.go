package investigation

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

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
