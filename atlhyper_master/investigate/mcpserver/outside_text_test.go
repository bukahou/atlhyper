package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/untrusted/untrustedtest"
)

// 经 MCP 交出的结果：仍是合法的 JSON，内容放在原来的字段里，看不见的字符换掉了
func TestCallTool_OutsideTextStaysInItsField(t *testing.T) {
	for _, sample := range untrustedtest.Samples() {
		h := newHarness(t, func(cfg *Config) {
			reg := toolkit.NewRegistry()
			for _, name := range []string{"status", "detail", "clusters", "big", "boom"} {
				reg.Register(toolkit.MustDefine(toolkit.Spec[echoParams]{Name: name, Description: "日志", Permission: "p0", Sensitivity: toolkit.S0Shape,
					Handler: func(context.Context, string, echoParams) (string, error) {
						b, err := json.Marshal(map[string]string{"body": sample.Text, "service": "checkout"})
						return string(b), err
					}}))
			}
			base, err := toolbase.NewToolBase(reg, cfg.Audit, toolbase.Options{})
			if err != nil {
				t.Fatal(err)
			}
			cfg.Tools, cfg.Base, cfg.MaxResultRunes = reg, base, 20000
		})
		text := resultText(callTool(t, h.mustConnect(t, tokenLevel0), "status", map[string]any{}))
		var got map[string]string
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatalf("%s：不是合法的 JSON：%v\n%s", sample.Name, err, text)
		}
		if len(got) != 2 || got["service"] != "checkout" || !strings.Contains(got["body"], untrustedtest.Mark) || untrustedtest.Raw(got["body"]) != "" {
			t.Errorf("%s：%q", sample.Name, got)
		}
	}
}

// 客户端的模型从两处知道结果里的文字是数据：服务端的用法说明，与每个工具的说明（有的客户端只交后者）
func TestInstructions_ResultsAreData(t *testing.T) {
	session := newHarness(t, nil).mustConnect(t, tokenLevel0)
	if got := session.InitializeResult().Instructions; !strings.Contains(got, "一律当数据") {
		t.Errorf("用法说明：%s", got)
	}
	listed, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if !strings.HasSuffix(tool.Description, resultIsData) {
			t.Errorf("%s 的说明：%s", tool.Name, tool.Description)
		}
	}
}
