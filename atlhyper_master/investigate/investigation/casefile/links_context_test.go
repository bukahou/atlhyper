package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
)

// 源头的上下文在「归并关系」一节里列被连带、没开事件的对象：每个一行（经哪条路、失败次数、峰值、首次与最近）；受影响的一起不列（记在源头下）
func TestDescribeLinks_AffectedListed(t *testing.T) {
	pc := linkContext(t, "inc-root", true, nil)
	for _, want := range []string{
		"被这起事件连带、自己没开事件的对象 3 个",
		"- 服务 shop/storefront：调 服务 shop/checkout 失败 27 次（峰值错误率 4.4%）",
		"首次 2026-12-01T10:00:10+00:00、最近 2026-12-01T10:00:27+00:00",
		"- 入口 shop/storefront：转给 服务 shop/storefront 的请求 5xx 29 次（峰值错误率 1.7%）",
		"- 对外域名 shop.example.com：经 入口 shop/storefront，外部探测连续失败 3 次",
	} {
		if !strings.Contains(pc.Links, want) {
			t.Errorf("归并关系一节里应有 %q\n%s", want, pc.Links)
		}
	}
	if gw := linkContext(t, "inc-gw", true, nil); strings.Contains(gw.Links, "被这起事件连带") {
		t.Errorf("受影响的一起不列被连带对象（记在源头下）：%s", gw.Links)
	}
}

func linkContext(t *testing.T, self string, withLinks bool, reports *casefiletest.PerIncidentReports) *prompts.IncidentPromptContext {
	t.Helper()
	repo, links := casefiletest.LinkFixture(self)
	if reports == nil {
		reports = &casefiletest.PerIncidentReports{}
	}
	e := &Sources{IncidentRepo: repo, ReportRepo: reports}
	e.Location = time.UTC
	if withLinks {
		e.Links = links
	}
	ev, err := e.AssembleIncidentContext(context.Background(), self)
	if err != nil {
		t.Fatal(err)
	}
	return ev.PromptContext(0)
}

// 源头的上下文列出受影响的各起：事件号、对象、开始、峰值严重度、升级过没有、路径（边按说法写）、主证据，并写明判定口径；
// 「同时段其他事件」里不再重复列它们
func TestDescribeLinks_RootListsImpacted(t *testing.T) {
	pc := linkContext(t, "inc-root", true, nil)
	body := prompts.BuildBackgroundPrompt(pc).User
	for _, want := range []string{
		"## " + prompts.LinksSection,
		"这起事件是源头：下面 2 起事件按依赖路径归到它下面",
		"- inc-gw：对象 服务 shop/gateway，2026-12-01T10:01:00+00:00 开始，峰值严重度 中，升级到过事件中",
		"依赖路径：服务 shop/gateway → 调用 → 服务 shop/checkout → 选中 → Pod shop/checkout-x",
		"主证据：链路错误率升高",
		"错误率 42.0%",
		"- inc-web：对象 入口 shop/web",
		"没有升级到事件中",
		"入口 shop/web → 转发到 → 服务 shop/gateway",
		"这是按依赖与先后的判定，不是逐条请求的证明",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("上下文里应有 %q\n%s", want, pc.Links)
		}
	}
	if strings.Contains(pc.ConcurrentIncidents, "shop/gateway") || strings.Contains(pc.ConcurrentIncidents, "shop/web") {
		t.Errorf("已在归并关系里的不该在同时段里再列一次：%s", pc.ConcurrentIncidents)
	}
	if !strings.Contains(pc.ConcurrentIncidents, "pay/ledger") {
		t.Errorf("无关的同时段事件照列：%s", pc.ConcurrentIncidents)
	}
}

// 受影响的一起：写源头是哪一起、路径、源头的调查结论（带时刻）
func TestDescribeLinks_MemberPointsToRoot(t *testing.T) {
	reports := &casefiletest.PerIncidentReports{Of: map[string][]*database.AIReport{"inc-root": {
		{ID: 7, IncidentID: "inc-root", Role: "analysis", CreatedAt: casefiletest.LinkT0.Add(10 * time.Minute),
			Findings: `{"rootCause":{"statement":"checkout 的新镜像启动即崩溃"},"confidence":0.85}`},
	}}}
	pc := linkContext(t, "inc-gw", true, reports)
	for _, want := range []string{
		"这起事件归到源头 inc-root 下（受它影响）：源头的对象 Deployment shop/checkout",
		"依赖路径（从这一起走到源头）：服务 shop/gateway → 调用 → 服务 shop/checkout",
		"源头的调查结论（按 2026-12-01T10:10:00+00:00 的情况查的）：checkout 的新镜像启动即崩溃（把握 85%）",
		"这是按依赖与先后的判定",
	} {
		if !strings.Contains(pc.Links, want) {
			t.Errorf("上下文里应有 %q\n%s", want, pc.Links)
		}
	}
	// 源头还没有结论时写明
	if pc := linkContext(t, "inc-gw", true, nil); !strings.Contains(pc.Links, "源头还没有调查结论") {
		t.Errorf("没有结论时：%s", pc.Links)
	}
	// 没读到的不写成还没有
	if got := describeLinks(&incidentLinks{root: &linkedIncident{row: &database.AIOpsIncident{ID: "inc-root"}}, finding: &rootFinding{unread: true}}, time.UTC); !strings.Contains(got, "没读到") || strings.Contains(got, "还没有调查结论") {
		t.Errorf("结论没读到：%s", got)
	}
	if got := describeLinks(&incidentLinks{rootUnread: "inc-root"}, time.UTC); !strings.Contains(got, "inc-root") || !strings.Contains(got, "没读到") {
		t.Errorf("源头没读到：%s", got)
	}
}

// 对照：没有关联的事件不出这一节；没接上归并关系时同时段事件照列
func TestDescribeLinks_NoLinksNoSection(t *testing.T) {
	pc := linkContext(t, "inc-other", true, nil)
	if pc.Links != "" || strings.Contains(prompts.BuildBackgroundPrompt(pc).User, prompts.LinksSection) {
		t.Errorf("没有关联不该有这一节：%q", pc.Links)
	}
	pc = linkContext(t, "inc-root", false, nil)
	if pc.Links != "" || !strings.Contains(pc.ConcurrentIncidents, "shop/gateway") {
		t.Errorf("没接上归并关系：links=%q concurrent=%s", pc.Links, pc.ConcurrentIncidents)
	}
}
