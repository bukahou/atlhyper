package anthropic

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// keysOf 一段 JSON 对象的键，按出现的顺序
func keysOf(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("不是对象：%s", raw)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

// rawAt 按路径取一段 JSON（路径里的数字是数组下标）
func rawAt(t *testing.T, raw json.RawMessage, path ...string) json.RawMessage {
	t.Helper()
	for _, p := range path {
		if p[0] >= '0' && p[0] <= '9' {
			var list []json.RawMessage
			if err := json.Unmarshal(raw, &list); err != nil {
				t.Fatalf("%s 不是数组：%v", p, err)
			}
			raw = list[int(p[0]-'0')]
			continue
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatalf("%s 的上一层不是对象：%v", p, err)
		}
		raw = obj[p]
	}
	return raw
}

// strict 的工具按 schema 里字段的顺序生成参数，模型写过的字段之前的字段就回不去了：
// 发出去的 properties 必须保持定义里的顺序（不能被重新排成字母序）。没标 strict 的也保持，模型按定义的顺序读
func TestBuildParams_ToolSchemaKeepsPropertyOrder(t *testing.T) {
	schema := `{"type":"object","properties":{
		"summary":{"type":"string"},
		"proposals":{"type":"array","items":{"type":"object","properties":{
			"title":{"type":"string"},
			"change":{"type":["null","object"],"properties":{
				"kind":{"type":"string","enum":["set_resources","scale"]},
				"target":{"type":"object","properties":{"kind":{"type":"string"},"namespace":{"type":"string"},"name":{"type":"string"}},"required":["kind","namespace","name"]},
				"container":{"type":"string"},
				"limits":{"type":"object","properties":{"memory":{"type":"string"},"cpu":{"type":"string"}}}
			},"required":["kind","target"]}
		},"required":["title"]}},
		"confidence":{"type":"number"}
	},"required":["summary","proposals","confidence"]}`
	for _, strict := range []bool{true, false} {
		params := mustBuild(t, &llm.Request{
			Messages: []llm.Message{{Role: "user", Content: "交"}},
			Tools:    []llm.ToolDefinition{{Name: "submit", Parameters: json.RawMessage(schema), Strict: strict}},
		})
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		in := rawAt(t, raw, "tools", "0", "input_schema")
		for _, c := range []struct {
			path []string
			want []string
		}{
			{[]string{"properties"}, []string{"summary", "proposals", "confidence"}},
			{[]string{"properties", "proposals", "items", "properties"}, []string{"title", "change"}},
			{[]string{"properties", "proposals", "items", "properties", "change", "properties"}, []string{"kind", "target", "container", "limits"}},
			{[]string{"properties", "proposals", "items", "properties", "change", "properties", "target", "properties"}, []string{"kind", "namespace", "name"}},
			{[]string{"properties", "proposals", "items", "properties", "change", "properties", "limits", "properties"}, []string{"memory", "cpu"}},
		} {
			if got := keysOf(t, rawAt(t, in, c.path...)); !slices.Equal(got, c.want) {
				t.Errorf("strict=%v %s 的顺序 = %v，要 %v", strict, strings.Join(c.path, "."), got, c.want)
			}
		}
		var required []string
		if err := json.Unmarshal(rawAt(t, in, "required"), &required); err != nil || !slices.Equal(required, []string{"summary", "proposals", "confidence"}) {
			t.Errorf("strict=%v required = %v（%v）", strict, required, err)
		}
	}
}

// strict 去掉的约束（长度、条数、取值范围）照样写进说明：模型看得到上限，服务端照常按完整结构校验
func TestBuildParams_StrictToolKeepsDroppedConstraintsInDescription(t *testing.T) {
	schema := `{"type":"object","properties":{
		"summary":{"type":"string","description":"发生了什么","maxLength":2000},
		"items":{"type":"array","maxItems":10,"items":{"type":"string","minLength":1,"maxLength":300}},
		"count":{"type":"integer","minimum":0,"maximum":5}
	}}`
	params := mustBuild(t, &llm.Request{
		Messages: []llm.Message{{Role: "user", Content: "交"}},
		Tools:    []llm.ToolDefinition{{Name: "submit", Parameters: json.RawMessage(schema), Strict: true}},
	})
	props := wire(t, params)["tools"].([]any)[0].(map[string]any)["input_schema"].(map[string]any)["properties"].(map[string]any)
	for path, want := range map[string][]string{
		"summary": {"发生了什么", "maxLength: 2000"},
		"items":   {"maxItems: 10"},
		"count":   {"minimum: 0", "maximum: 5"},
	} {
		node := props[path].(map[string]any)
		desc, _ := node["description"].(string)
		for _, w := range want {
			if !strings.Contains(desc, w) {
				t.Errorf("%s 的说明要含 %q：%q", path, w, desc)
			}
		}
	}
	item := props["items"].(map[string]any)["items"].(map[string]any)
	if desc, _ := item["description"].(string); !strings.Contains(desc, "minLength: 1") || !strings.Contains(desc, "maxLength: 300") {
		t.Errorf("数组每一项的说明也要写上去掉的约束：%q", desc)
	}
	if _, ok := props["summary"].(map[string]any)["maxLength"]; ok {
		t.Error("strict 不支持的约束要去掉")
	}
}
