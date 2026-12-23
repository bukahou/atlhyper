package enricher

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakePlatform struct{ asked []string }

func (f *fakePlatform) PlatformHealth(_ context.Context, clusterID string) model.PlatformHealth {
	f.asked = append(f.asked, clusterID)
	return model.PlatformHealth{FromNode: "node-1", Tone: model.ToneCrit, Rows: []model.PlatformRow{
		{Key: model.PlatformRowNodeNetwork, Tone: model.ToneCrit, Text: model.NewPhrase(model.PlatformNetworkBroken, map[string]any{"node": "node-2", "from": "node-1"})},
		{Key: model.PlatformRowDNS, Tone: model.ToneUnknown, Text: model.NewPhrase(model.PlatformDNSNoDomain, nil)},
	}}
}

// 入口事件：后台分析、深度分析的上下文多一节「集群底层现在怎样」，不知道的照实写；别的事件不带、也不去问
func TestContextHasPlatform(t *testing.T) {
	build := func(repo *mockIncidentRepo) (*prompts.IncidentPromptContext, *fakePlatform) {
		e, f := NewEnricher(repo, &historyReportRepo{}, newMockAIService("")), &fakePlatform{}
		e.SetPlatformHealth(f)
		ev, err := e.assembleIncidentContext(context.Background(), "inc-1")
		if err != nil {
			t.Fatal(err)
		}
		return ev.promptContext(0), f
	}
	pc, f := build(detectorIncident(string(model.DetectorProbeUnreachable), "shop.example.com"))
	for name, text := range map[string]string{"后台分析": prompts.BuildBackgroundPrompt(pc).User, "深度分析": prompts.BuildAnalysisUserPrompt(pc)} {
		for _, want := range []string{"## 集群底层现在怎样", "不一定是事件开始时的样子", "- 节点之间：出事，从 node-1 连不上 node-2 上的 Pod，节点本身是通的", "- 集群 DNS：不知道，认不出集群域名"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s里应有「%s」：\n%s", name, want, pc.Platform)
			}
		}
	}
	if len(f.asked) != 1 || f.asked[0] != "c1" {
		t.Errorf("问的集群：%v", f.asked)
	}
	plain := detectorIncident("", "")
	plain.incident.Subject, plain.incident.Source = "shop/deployment/checkout", "detected"
	if pc, f := build(plain); pc.Platform != "" || len(f.asked) != 0 {
		t.Errorf("工作负载的事件不带这一节：%q %v", pc.Platform, f.asked)
	}
}

// 底层出事带出的一组：写节点那一起出的是什么问题，不写成「不就绪或重启」
func TestDescribeCoGroup_Platform(t *testing.T) {
	rows := nodeGroupRows(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 2)
	got := describeCoGroup(rows[0], rows, "Pod 网络不通（节点本身是通的，上面的 Pod 连不上）")
	if !strings.Contains(got, "节点 node-a 出了事（Pod 网络不通（节点本身是通的，上面的 Pod 连不上））：下面 3 起") || strings.Contains(got, "重启") || !strings.Contains(got, "这一起是代表") {
		t.Errorf("%s", got)
	}
	if member := describeCoGroup(rows[1], rows, "etcd 不正常"); !strings.Contains(member, "代表是 inc-node") {
		t.Errorf("%s", member)
	}
}
