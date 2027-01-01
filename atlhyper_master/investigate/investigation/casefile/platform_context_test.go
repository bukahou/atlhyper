package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakePlatform struct {
	asked []string
	drops *model.PlatformDrops
}

func (f *fakePlatform) PlatformHealth(_ context.Context, clusterID string) model.PlatformHealth {
	f.asked = append(f.asked, clusterID)
	return model.PlatformHealth{FromNode: "node-1", Tone: model.ToneCrit, Rows: []model.PlatformRow{
		{Key: model.PlatformRowNodeNetwork, Tone: model.ToneCrit, Text: model.NewPhrase(model.PlatformNetworkBroken, map[string]any{"node": "node-2", "from": "node-1"})},
		{Key: model.PlatformRowDNS, Tone: model.ToneUnknown, Text: model.NewPhrase(model.PlatformDNSNoDomain, nil)},
	}, Drops: f.drops}
}

// 入口事件：后台分析、深度分析的上下文多一节「集群底层现在怎样」，不知道的照实写；别的事件不带、也不去问
func TestContextHasPlatform(t *testing.T) {
	build := func(repo *casefiletest.MockIncidentRepo) (*prompts.IncidentPromptContext, *fakePlatform) {
		e, f := &Sources{IncidentRepo: repo, ReportRepo: &casefiletest.HistoryReportRepo{}}, &fakePlatform{}
		e.Platform = f
		ev, err := e.AssembleIncidentContext(context.Background(), "inc-1")
		if err != nil {
			t.Fatal(err)
		}
		return ev.PromptContext(0), f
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
	plain.Incident.Subject, plain.Incident.Source = "shop/deployment/checkout", "detected"
	if pc, f := build(plain); pc.Platform != "" || len(f.asked) != 0 {
		t.Errorf("工作负载的事件不带这一节：%q %v", pc.Platform, f.asked)
	}
}

// 丢包：比平时多的写哪台、为什么、什么协议，并说清它答不了「谁到谁」；没有采集时一句都不写
func TestContextHasPacketDrops(t *testing.T) {
	describe := func(drops *model.PlatformDrops) string {
		view := (&fakePlatform{drops: drops}).PlatformHealth(t.Context(), "c1")
		return platformEvidence{view: &view}.describe(time.UTC)
	}
	usual := int64(0)
	more := model.NewPhrase(model.PlatformDropsNew, map[string]any{"node": "node-2", "reason": "policy_denied", "minutes": 10, "count": 57})
	got := describe(&model.PlatformDrops{Tone: model.ToneWarn, Lines: []model.Phrase{more}, Items: []model.PlatformDropItem{{Node: "node-2", Reason: "policy_denied", Protocols: []string{"TCP"}, Count: 57, Usual: &usual, More: true}}})
	for _, want := range []string{"- 丢包：留意，node-2 开始丢包：被网络策略拒绝，最近 10 分钟 57 个，平时几乎没有（TCP）", "说不出是谁发给谁"} {
		if !strings.Contains(got, want) {
			t.Errorf("应有「%s」：\n%s", want, got)
		}
	}
	if fine := describe(&model.PlatformDrops{Tone: model.ToneOK, Lines: []model.Phrase{model.NewPhrase(model.PlatformDropsOK, nil)}}); !strings.HasSuffix(fine, "\n- 丢包：正常，各台丢的包和平时差不多") {
		t.Errorf("%s", fine)
	}
	if none := describe(nil); strings.Contains(none, "丢包") {
		t.Errorf("%s", none)
	}
}

// 底层出事带出的一组：写节点那一起出的是什么问题，不写成「不就绪或重启」
func TestDescribeCoGroup_Platform(t *testing.T) {
	rows := casefiletest.NodeGroupRows(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 2)
	got := describeCoGroup(rows[0], rows, "Pod 网络不通（节点本身是通的，上面的 Pod 连不上）")
	if !strings.Contains(got, "节点 node-a 出了事（Pod 网络不通（节点本身是通的，上面的 Pod 连不上））：下面 3 起") || strings.Contains(got, "重启") || !strings.Contains(got, "这一起是代表") {
		t.Errorf("%s", got)
	}
	if member := describeCoGroup(rows[1], rows, "etcd 不正常"); !strings.Contains(member, "代表是 inc-node") {
		t.Errorf("%s", member)
	}
}
