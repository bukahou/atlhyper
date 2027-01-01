package anthropic

import (
	"reflect"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 只要最低一档思考：认得的型号发 output_config.effort = low，别的字段与默认请求逐字段相同；
// 默认（提问、深度分析）不发 output_config 与 thinking（阳性对照：与原来的请求体相同）
func TestBuildParams_MinimalThinking(t *testing.T) {
	base := llm.Request{SystemPrompt: "你是 SRE 助手", Messages: []llm.Message{{Role: "user", Content: "q"}}}
	for _, model := range []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-sonnet-5-6", "claude-opus-5-5", "claude-opus-5-6", "claude-fable-5-2"} {
		minimal := base
		minimal.Thinking = llm.ThinkingMinimal
		pMin, err := buildParams(model, &minimal)
		if err != nil {
			t.Fatal(err)
		}
		pDef, err := buildParams(model, &base)
		if err != nil {
			t.Fatal(err)
		}
		gotMin, gotDef := wire(t, pMin), wire(t, pDef)
		if oc, _ := gotMin["output_config"].(map[string]any); oc == nil || oc["effort"] != "low" || len(oc) != 1 {
			t.Errorf("%s：最低一档应发 output_config.effort=low：%v", model, gotMin["output_config"])
		}
		for _, key := range []string{"output_config", "thinking"} {
			if _, ok := gotDef[key]; ok {
				t.Errorf("%s：默认不应发 %s：%v", model, key, gotDef[key])
			}
		}
		if _, ok := gotMin["thinking"]; ok {
			t.Errorf("%s：只调强度，不发 thinking", model)
		}
		delete(gotMin, "output_config")
		if !reflect.DeepEqual(gotMin, gotDef) {
			t.Errorf("%s：除 output_config 外应与默认请求相同\n min %v\n def %v", model, gotMin, gotDef)
		}
	}
	// 没登记接受 effort 的型号（老型号收到会 400）：照默认发
	old := base
	old.Thinking = llm.ThinkingMinimal
	p, err := buildParams("claude-haiku-4-5", &old)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := wire(t, p)["output_config"]; ok {
		t.Error("没登记的型号不发 output_config")
	}
}
