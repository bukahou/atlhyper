package investigation

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// linksRepo 按事件号给记录与信号的仓库（其余同 mockIncidentRepo，「这一起」是 incident）
type linksRepo struct {
	*mockIncidentRepo
	byID      map[string]*database.AIOpsIncident
	signalsOf map[string][]*database.AIOpsIncidentSignal
}

func (r *linksRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	if inc, ok := r.byID[id]; ok {
		return inc, nil
	}
	return r.mockIncidentRepo.GetByID(ctx, id)
}

func (r *linksRepo) GetSignals(ctx context.Context, id string) ([]*database.AIOpsIncidentSignal, error) {
	if s, ok := r.signalsOf[id]; ok {
		return s, nil
	}
	return r.mockIncidentRepo.GetSignals(ctx, id)
}

// fakeLinks 固定的归并关系：事件号 → 源头 / 受影响的各起；active 是现在归在哪个源头下
type fakeLinks struct {
	root     map[string]*aiops.IncidentLinkRef
	impacted map[string][]aiops.IncidentLinkRef
	active   map[string]string
	affected map[string][]aiops.IncidentAffected
}

func (f fakeLinks) LinkedRoot(incidentID string) string { return f.active[incidentID] }

func (f fakeLinks) IncidentImpacts(_ context.Context, incidentID string) []aiops.IncidentAffected {
	return f.affected[incidentID]
}

func (f fakeLinks) IncidentLinks(_ context.Context, _, incidentID string) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	return f.root[incidentID], f.impacted[incidentID]
}

// perIncidentReports 按事件号给调查记录
type perIncidentReports struct {
	historyReportRepo
	of map[string][]*database.AIReport
}

func (p *perIncidentReports) ListByIncident(_ context.Context, id string) ([]*database.AIReport, error) {
	return p.of[id], nil
}

var linkT0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// linkFixture 源头 inc-root（Deployment shop/checkout）与两起受影响的：网关服务 inc-gw（升级过）、入口 inc-web；
// 另有一起无关的同时段事件 inc-other。gw、web 也在同时段的列表里
func linkFixture(self string) (*linksRepo, fakeLinks) {
	esc := linkT0.Add(3 * time.Minute)
	rows := map[string]*database.AIOpsIncident{
		"inc-root":  {ID: "inc-root", ClusterID: "c1", State: "incident", Severity: "high", Subject: "shop/deployment/checkout", RootCause: "shop/pod/checkout-x", StartedAt: linkT0, EscalatedAt: &esc, CreatedAt: linkT0},
		"inc-gw":    {ID: "inc-gw", ClusterID: "c1", State: "incident", Severity: "medium", Subject: "shop/service/gateway", RootCause: "shop/service/gateway", StartedAt: linkT0.Add(time.Minute), EscalatedAt: &esc, CreatedAt: linkT0.Add(time.Minute)},
		"inc-web":   {ID: "inc-web", ClusterID: "c1", State: "recovery", Severity: "low", Subject: "shop/ingress/web", RootCause: "shop/ingress/web", StartedAt: linkT0.Add(2 * time.Minute), CreatedAt: linkT0.Add(2 * time.Minute)},
		"inc-other": {ID: "inc-other", ClusterID: "c1", State: "warning", Severity: "low", Subject: "pay/service/ledger", RootCause: "pay/service/ledger", StartedAt: linkT0, CreatedAt: linkT0},
	}
	repo := &linksRepo{
		mockIncidentRepo: &mockIncidentRepo{incident: rows[self], listed: []*database.AIOpsIncident{rows["inc-gw"], rows["inc-web"], rows["inc-other"], rows["inc-root"]}},
		byID:             rows,
		signalsOf: map[string][]*database.AIOpsIncidentSignal{
			"inc-gw": {{IncidentID: "inc-gw", EntityKey: "shop/service/gateway", Metric: "apm_high_error_rate", Detail: "错误率 42.0%", MaxScore: 0.9, FirstSeen: linkT0, LastSeen: linkT0}},
		},
	}
	gwPath := []aiops.LinkPathStep{{EntityKey: "shop/service/gateway"}, {EntityKey: "shop/service/checkout", Edge: "calls"}, {EntityKey: "shop/pod/checkout-x", Edge: "selects"}}
	webPath := []aiops.LinkPathStep{{EntityKey: "shop/ingress/web"}, {EntityKey: "shop/service/gateway", Edge: "routes_to"}, {EntityKey: "shop/service/checkout", Edge: "calls"}}
	ref := func(id string, path []aiops.LinkPathStep) aiops.IncidentLinkRef {
		at := linkT0.Add(4 * time.Minute)
		return aiops.IncidentLinkRef{IncidentID: id, Subject: rows[id].Subject, Path: path, LinkedAt: &at}
	}
	rootFromGW := ref("inc-root", gwPath)
	links := fakeLinks{
		root:     map[string]*aiops.IncidentLinkRef{"inc-gw": &rootFromGW},
		impacted: map[string][]aiops.IncidentLinkRef{"inc-root": {ref("inc-gw", gwPath), ref("inc-web", webPath)}},
		affected: map[string][]aiops.IncidentAffected{"inc-root": affectedFixture()},
	}
	return repo, links
}

// affectedFixture 源头那一起记下的被连带对象：调它失败的服务、5xx 的入口、探测失败的域名
func affectedFixture() []aiops.IncidentAffected {
	t0 := time.Date(2026, 12, 1, 10, 0, 10, 0, time.UTC)
	pct := func(v float64) *float64 { return &v }
	return []aiops.IncidentAffected{
		{EntityKey: "shop/service/storefront", Kind: "service", Via: "shop/service/checkout", Edge: "calls", Source: aiops.ImpactSourceCallerEdge,
			FirstSeen: t0, LastSeen: t0.Add(17 * time.Second), FailedCalls: 27, PeakErrorPct: pct(4.4)},
		{EntityKey: "shop/ingress/storefront", Kind: "ingress", Via: "shop/service/storefront", Edge: "routes_to", Source: aiops.ImpactSourceIngressSLO,
			FirstSeen: t0, LastSeen: t0.Add(17 * time.Second), FailedCalls: 29, PeakErrorPct: pct(1.7)},
		{EntityKey: "_cluster/host/shop.example.com", Kind: "external", Via: "shop/ingress/storefront", Edge: "serves", Source: aiops.ImpactSourceProbe,
			FirstSeen: t0, LastSeen: t0.Add(20 * time.Second), FailedCalls: 3},
	}
}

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

func linkContext(t *testing.T, self string, withLinks bool, reports *perIncidentReports) *prompts.IncidentPromptContext {
	t.Helper()
	repo, links := linkFixture(self)
	if reports == nil {
		reports = &perIncidentReports{}
	}
	e := NewEnricher(repo, reports, newMockAIService(""))
	e.SetTimeZone(time.UTC)
	if withLinks {
		e.SetLinks(links)
	}
	ev, err := e.sources.assembleIncidentContext(context.Background(), self)
	if err != nil {
		t.Fatal(err)
	}
	return ev.promptContext(0)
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
	reports := &perIncidentReports{of: map[string][]*database.AIReport{"inc-root": {
		{ID: 7, IncidentID: "inc-root", Role: "analysis", CreatedAt: linkT0.Add(10 * time.Minute),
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

// 复盘：系统提示词两起事件之间逐字相同（每起不同的归并关系只在消息里），且带「归并关系里的受影响事件算进影响」那一条
func TestDraftPostmortem_LinksRuleInStableSystemPrompt(t *testing.T) {
	draft := func(self string) (system, user string) {
		repo, links := linkFixture(self)
		aiSvc := &recordingPostmortemAI{mockAIService: newMockAIService("")}
		e := NewEnricher(repo, &perIncidentReports{}, aiSvc)
		e.SetLinks(links)
		if _, err := e.DraftPostmortem(context.Background(), self, model.PostmortemTimes{}, nil); err != nil {
			t.Fatal(err)
		}
		return aiSvc.req.System(nil), aiSvc.req.UserPrompt
	}
	sysRoot, userRoot := draft("inc-root")
	sysOther, userOther := draft("inc-other")
	if sysRoot != sysOther {
		t.Error("两起事件的复盘系统提示词不同")
	}
	if !strings.Contains(sysRoot, "「归并关系」一节里列为受影响的事件：写影响时算进来，并写明是 AtlHyper 按依赖路径判定的；不要写成只是同时发生") {
		t.Error("复盘系统提示词里没有归并关系那一条")
	}
	if !strings.Contains(userRoot, prompts.LinksSection) || strings.Contains(userOther, prompts.LinksSection) {
		t.Error("归并关系应只在有关联的那一起的消息里")
	}
}
