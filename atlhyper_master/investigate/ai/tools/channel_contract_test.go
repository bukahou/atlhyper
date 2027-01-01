package tools

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// onChatAndMCP 同一次调用在对话与 MCP 两条通道各跑一遍、过同一组断言：工具的结果是对外契约，两边不能不一样
func onChatAndMCP(t *testing.T, reg *toolkit.Registry, name, params string, check func(t *testing.T, got map[string]any)) {
	t.Helper()
	b, err := toolbase.NewToolBase(reg, &auditRows{}, toolbase.Options{ContentRetention: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for _, caller := range everyChannel() {
		if caller.Channel != toolbase.ChannelChat && caller.Channel != toolbase.ChannelMCP {
			continue
		}
		t.Run(string(caller.Channel), func(t *testing.T) {
			res, err := b.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", CallID: "x", Name: name, Params: params})
			if err != nil {
				t.Fatalf("%s %s：%v", name, params, err)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(res.ForModel), &got); err != nil {
				t.Fatalf("%s 的结果不是 JSON：%v：%s", name, err, res.ForModel)
			}
			check(t, got)
		})
	}
}
