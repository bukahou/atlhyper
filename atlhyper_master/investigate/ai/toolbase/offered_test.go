package toolbase

import (
	"context"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// mentionTools 三个工具：overview 引用 nodes（要 metrics.read）与 risk（要 aiops.read）；risk 引用 overview；nodes 在结果里引用 overview
func mentionTools(t *testing.T, seen *[]*toolkit.Invocation) *toolkit.Registry {
	t.Helper()
	reg := toolkit.NewRegistry()
	reg.Register(
		toolkit.MustDefine(toolkit.Spec[struct{}]{
			Name: "overview", Description: "概览。", Permission: "cluster.read", Sensitivity: toolkit.S0Shape,
			Mentions: []toolkit.Mention{
				{Tools: []string{"risk"}, Text: "最可疑的用 %s。"},
				{Tools: []string{"nodes"}, Text: "节点用 %s。", Otherwise: "节点的读数这里没有。"},
			},
			Handler: func(context.Context, string, struct{}) (string, error) { return "ok", nil },
		}),
		toolkit.MustDefine(toolkit.Spec[struct{}]{
			Name: "nodes", Description: "节点。", Permission: "metrics.read", Sensitivity: toolkit.S0Shape,
			Handler: func(ctx context.Context, _ string, _ struct{}) (string, error) {
				inv, _ := toolkit.InvocationFrom(ctx)
				*seen = append(*seen, inv)
				return "节点" + toolkit.MentionIn(ctx, toolkit.Mention{Tools: []string{"overview"}, Text: "，整体用 %s"}), nil
			},
		}),
		toolkit.MustDefine(toolkit.Spec[struct{}]{
			Name: "risk", Description: "风险。", Permission: "aiops.read", Sensitivity: toolkit.S0Shape,
			Mentions: []toolkit.Mention{{Tools: []string{"overview"}, Text: "整体用 %s。"}},
			Handler:  func(context.Context, string, struct{}) (string, error) { return "ok", nil },
		}),
	)
	return reg
}

func grants(perms ...string) toolkit.PermissionCheck {
	return func(p string) bool { return slices.Contains(perms, p) }
}

func describe(defs []llm.ToolDefinition) map[string]string {
	out := map[string]string{}
	for _, d := range defs {
		out[d.Name] = d.Description
	}
	return out
}

// 说明里点名别的工具按这个调用方的清单：看不到的不点名（换成不点名的说法或不说）；同一个调用方每次逐字相同
func TestDefinitionsMentionOnlyOfferedTools(t *testing.T) {
	b, err := NewToolBase(mentionTools(t, &[]*toolkit.Invocation{}), &memAudit{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	full := describe(b.Definitions(Caller{Channel: ChannelChat, Allow: grants("cluster.read", "metrics.read", "aiops.read")}))
	if full["overview"] != "概览。最可疑的用 risk。节点用 nodes。" || full["risk"] != "风险。整体用 overview。" {
		t.Errorf("全都看得到：%v", full)
	}
	narrow := Caller{Channel: ChannelMCP, Allow: grants("cluster.read", "aiops.read")}
	got := describe(b.Definitions(narrow))
	if got["overview"] != "概览。最可疑的用 risk。节点的读数这里没有。" {
		t.Errorf("看不到 nodes：%q", got["overview"])
	}
	again := describe(b.Definitions(narrow))
	if got["overview"] != again["overview"] || got["risk"] != again["risk"] {
		t.Error("同一个调用方两次渲染不一样")
	}
}

// Only 是调用方的允许名单（MCP 的开放名单）：清单只在名单里取，说明按名单之后的清单点名；名单外的工具按没注册拒绝
func TestCallerOnlyLimitsListMentionsAndInvoke(t *testing.T) {
	seen := []*toolkit.Invocation{}
	b, err := NewToolBase(mentionTools(t, &seen), &memAudit{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := Caller{Channel: ChannelMCP, Allow: grants("cluster.read", "metrics.read", "aiops.read"), Only: []string{"overview", "nodes"}}
	defs := describe(b.Definitions(c))
	if len(defs) != 2 || defs["overview"] != "概览。节点用 nodes。" {
		t.Errorf("名单里的两个、不点名 risk：%v", defs)
	}
	if _, err := b.Invoke(context.Background(), c, Call{ClusterID: "c1", Name: "risk", Params: `{}`}); !errors.Is(err, toolkit.ErrUnknownTool) {
		t.Errorf("名单外的工具：%v", err)
	}
	res, err := b.Invoke(context.Background(), c, Call{ClusterID: "c1", Name: "nodes", Params: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	if res.ForModel != "节点，整体用 overview" {
		t.Errorf("结果里按清单点名：%q", res.ForModel)
	}
	c.Only = []string{"nodes"}
	res, err = b.Invoke(context.Background(), c, Call{ClusterID: "c1", Name: "nodes", Params: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	if res.ForModel != "节点" {
		t.Errorf("清单上没有 overview 时结果里不点名：%q", res.ForModel)
	}
	if len(seen) != 2 || seen[1].Offered == nil || seen[1].Offered("overview") || !seen[1].Offered("nodes") {
		t.Error("处理函数拿到的清单不对")
	}
}

// 只给对话用的工具：别的通道的清单里没有，调用按没注册拒绝
func TestChatOnlyTools(t *testing.T) {
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[struct{}]{Name: "say", Description: "说。", Permission: toolkit.PermNone, Sensitivity: toolkit.S0Shape, ChatOnly: true,
		Handler: func(context.Context, string, struct{}) (string, error) { return "ok", nil }}))
	b, err := NewToolBase(reg, &memAudit{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for ch, want := range map[Channel]bool{ChannelChat: true, ChannelAnalysis: false, ChannelPostmortem: false, ChannelMCP: false, "new": false} {
		c := Caller{Channel: ch, Allow: grants(), Via: "x"}
		_, err := b.Invoke(context.Background(), c, Call{ClusterID: "c1", Name: "say", Params: "{}"})
		if listed := len(b.Definitions(c)) == 1; listed != want || errors.Is(err, toolkit.ErrUnknownTool) == want {
			t.Errorf("%s：清单里 %v，调用 %v", ch, listed, err)
		}
	}
}
