package insight

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

var briefNow = time.Date(2026, 11, 30, 5, 32, 0, 0, time.UTC)

func flat(n int, v float64) []*float64 {
	out := make([]*float64, n)
	for i := range out {
		x := v
		out[i] = &x
	}
	return out
}

func TestBrief_Incident(t *testing.T) {
	restarts := 6
	ov := &model.IncidentsOverview{Active: 2, ActiveFirst: &model.IncidentRefSummary{ID: "inc-1", SubjectName: "checkout", Severity: "high"},
		ActiveLead: &model.ActiveLead{ID: "inc-1", SubjectName: "checkout", Severity: "high", Via: model.ActiveLeadViaSelf}}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{StartedAt: briefNow.Add(-12 * time.Minute), RootCause: "data/pod/inventory-db-0"},
		Headline: &aiops.IncidentHeadline{Signal: "container_crash", AffectedMembers: 1, TotalMembers: 3},
		Impact:   aiops.IncidentImpact{RestartsTotal: &restarts}}
	b := briefOf(ov, detail, &memberRestarts{pods: 1, restarts: restarts}, nil, &model.OverviewSignals{Basis: []string{"metrics"}}, nil, briefNow)
	if b.State != model.BriefStateIncident || b.Pill != model.BriefPillIncident || b.Tone != model.ToneCrit || b.IncidentID == nil || *b.IncidentID != "inc-1" || b.Since == nil || *b.Since != "2026-11-30T05:20:00Z" {
		t.Fatalf("状态：%+v", b)
	}
	if b.Title.Code != CodeBriefIncidentRoot || b.Title.Params["root"] != "inventory-db-0" {
		t.Errorf("源头与主体不同时点名源头：%+v", b.Title)
	}
	codes := []string{}
	for _, p := range b.Body {
		codes = append(codes, p.Code)
	}
	if len(codes) != 3 || codes[0] != CodeBriefIncidentMembers || codes[1] != CodeBriefIncidentRestarts || codes[2] != CodeBriefIncidentMore || b.Body[2].Params["count"] != 1 {
		t.Errorf("正文：%v %+v", codes, b.Body)
	}
	if len(b.Suggestions) != 3 || b.Suggestions[0].Code != CodeAskHowToFix {
		t.Errorf("建议：%+v", b.Suggestions)
	}

	// 源头就是主体自己：用主证据说
	detail.RootCause = "shop/deployment/checkout"
	if b := briefOf(ov, detail, nil, nil, &model.OverviewSignals{}, nil, briefNow); b.Title.Code != CodeBriefIncidentSignal || b.Title.Params["signal"] != "container_crash" {
		t.Errorf("源头是主体自己：%+v", b.Title)
	}
	// 详情取不到：只说主体
	if b := briefOf(ov, nil, nil, nil, &model.OverviewSignals{}, nil, briefNow); b.Title.Code != CodeBriefIncidentPlain || b.Since != nil || b.Tone != model.ToneCrit {
		t.Errorf("没有详情：%+v", b)
	}
}

func TestBrief_Calm(t *testing.T) {
	resolved := "2026-11-29T21:15:00Z"
	ov := &model.IncidentsOverview{Last7d: 2, LastResolvedAt: &resolved}
	sig := &model.OverviewSignals{Tightest: &model.NodeUsage{Name: "node-06", MemPct: 71}}
	sloSum := &model.SLOSummary{Total: 6, Judged: 5, Passing: 5, NoData: 1, WindowDays: 7}
	b := briefOf(ov, nil, nil, &aiops.ClusterRisk{TotalEntities: 121}, sig, sloSum, briefNow)
	if b.State != model.BriefStateCalm || b.Tone != model.ToneOK || b.IncidentID != nil || b.Since == nil || *b.Since != resolved {
		t.Fatalf("状态：%+v", b)
	}
	if b.Title.Code != CodeBriefCalm || b.Title.Params["entities"] != 121 {
		t.Errorf("标题：%+v", b.Title)
	}
	if len(b.Body) != 3 || b.Body[0].Code != CodeBriefIngressStatus || b.Body[1].Code != CodeBriefRecentIncidents || b.Body[2].Code != CodeBriefTightestNode {
		t.Errorf("正文：%+v", b.Body)
	}
	if b.Suggestions[0].Code != CodeAskLast24h {
		t.Errorf("建议：%+v", b.Suggestions)
	}

	if b.Pill != model.BriefPillAllClear {
		t.Errorf("都正常时徽章说一切正常：%s", b.Pill)
	}

	// 有入口没达标：标题、色调、徽章都不说「一切正常」
	sloSum.Passing = 4
	if b := briefOf(&model.IncidentsOverview{}, nil, nil, nil, sig, sloSum, briefNow); b.Tone != model.ToneWarn || b.Pill != model.BriefPillWatch ||
		b.Title.Code != CodeBriefCalmIngress || b.Title.Params["count"] != 1 || b.Title.Params["total"] != 5 ||
		b.Body[1].Code != CodeBriefQuietWeek || b.Since != nil {
		t.Errorf("有入口没达标 / 7 天没事件 / 没有风险数据：%+v", b)
	}
	// AIOps 没开（汇总为 nil）也照样给
	if b := briefOf(nil, nil, nil, nil, &model.OverviewSignals{}, nil, briefNow); b.State != model.BriefStateCalm || len(b.Body) != 0 {
		t.Errorf("AIOps 没开：%+v", b)
	}
}

func TestBriefKPIs(t *testing.T) {
	rps := flat(60, 100)
	errPct := flat(60, 0.2)
	for i := 55; i < 60; i++ {
		v := 3.0
		errPct[i] = &v
	}
	p95 := flat(60, 200)
	p95[59] = nil
	sig := &model.OverviewSignals{RPS: rps, ErrorPct: errPct, P95Ms: p95,
		Ingresses: []model.IngressNow{{Name: "shop.example.com", P95Ms: 900}, {Name: "api.example.com", P95Ms: 150}}}
	risk := &aiops.ClusterRisk{Risk: 62, Level: "critical", TopEntities: []*aiops.EntityRisk{{Name: "inventory-db-0", RFinal: 0.8}},
		Series: []aiops.RiskPoint{{At: briefNow.Add(-2 * time.Minute), Score: 40}, {At: briefNow, Score: 62}}}
	grid := kpiGrid(&model.OverviewSignals{}, briefNow)
	k := briefKPIs(sig, risk, grid, briefNow)
	if len(k) != 4 || k[0].Key != "rps" || k[1].Key != "error_rate" || k[2].Key != "p95" || k[3].Key != "risk" {
		t.Fatalf("顺序：%+v", k)
	}
	if *k[0].Value != 100 || k[0].Note.Code != CodeKPISteady || k[0].Tone != model.ToneOK {
		t.Errorf("请求量：%+v", k[0])
	}
	if *k[1].Value != 3 || k[1].Tone != model.ToneWarn || k[1].Note.Code != CodeKPIUp {
		t.Errorf("错误率：%+v %+v", *k[1].Value, k[1].Note)
	}
	if *k[2].Value != 200 || k[2].Note.Code != CodeKPIPulledBy || k[2].Note.Params["service"] != "shop.example.com" || k[2].Tone != model.ToneWarn {
		t.Errorf("P95 取最后一个有数的点、被拉高：%+v", k[2])
	}
	if *k[3].Value != 62 || k[3].Tone != model.ToneCrit || k[3].Note.Code != CodeKPIRiskTop || len(k[3].Series) != 60 || k[3].Series[57] == nil || *k[3].Series[57] != 40 || k[3].Series[58] != nil {
		t.Errorf("风险分：%+v", k[3])
	}

	empty := briefKPIs(&model.OverviewSignals{}, nil, grid, briefNow)
	for _, x := range empty {
		if x.Value != nil || x.Note.Code != CodeKPINoData || len(x.Series) != 60 {
			t.Errorf("没有数据：%+v", x)
		}
	}
}

func TestBrief_SharedAxis(t *testing.T) {
	b := briefOf(nil, nil, nil, nil, &model.OverviewSignals{}, nil, briefNow)
	if len(b.Minutes) != 60 || b.Minutes[59] != "2026-11-30T05:32:00Z" || b.Minutes[0] != "2026-11-30T04:33:00Z" {
		t.Errorf("没有入口数据时轴到现在为止：%v … %v", b.Minutes[0], b.Minutes[59])
	}
	for _, k := range b.KPIs {
		if len(k.Series) != len(b.Minutes) {
			t.Errorf("%s 的曲线与轴不一样长：%d", k.Key, len(k.Series))
		}
	}
	// 页面照写的窗口：曲线最近 60 分钟（到最后一分钟的末尾）
	if b.Window.Minutes != 60 || b.Window.From.Format(time.RFC3339) != "2026-11-30T04:33:00Z" || b.Window.To.Format(time.RFC3339) != "2026-11-30T05:33:00Z" {
		t.Errorf("曲线的窗口：%+v", b.Window)
	}
	// 数本身：入口的三个数是 Agent 按最近 slo.IngressRecentWindow 算的（到最后一分钟的末尾），风险分是现在的读数
	for _, k := range b.KPIs {
		if k.Key == "risk" {
			if k.ValueWindow.Minutes != 0 {
				t.Errorf("风险分的数是现在的读数：%+v", k.ValueWindow)
			}
			continue
		}
		if k.ValueWindow.Minutes != int(slo.IngressRecentWindow/time.Minute) ||
			k.ValueWindow.From.Format(time.RFC3339) != "2026-11-30T05:28:00Z" || k.ValueWindow.To.Format(time.RFC3339) != "2026-11-30T05:33:00Z" {
			t.Errorf("%s 的数的窗口：%+v", k.Key, k.ValueWindow)
		}
	}
}

// 没有事件但有异常实体（还没到开事件）：标题不能说「一切正常」，语气是提醒
func TestBrief_CalmWithAnomalies(t *testing.T) {
	named := []*aiops.EntityRisk{{EntityType: "service", Namespace: "shop", Name: "checkout"}, {EntityType: "ingress", Namespace: "shop", Name: "web-80"}}
	sig := &model.OverviewSignals{EntryHosts: map[string]string{slo.ServiceKey("shop", "web-80"): "shop.example.com"}}
	b := briefOf(&model.IncidentsOverview{}, nil, nil, &aiops.ClusterRisk{TotalEntities: 121, AnomalyCount: 3, Anomalies: named}, sig, nil, briefNow)
	if b.Title.Code != CodeBriefCalmAnomalies || b.Title.Params["count"] != 3 || b.Tone != model.ToneWarn {
		t.Errorf("有异常还没成事件：%+v %s", b.Title, b.Tone)
	}
	// 写出是哪几个，入口给域名；没列出来的给个数
	if a := b.Anomalies; a == nil || a.More != 1 || len(a.Items) != 2 || a.Items[0].Name != "checkout" || a.Items[1].Host != "shop.example.com" {
		t.Errorf("点名的对象：%+v", b.Anomalies)
	}
	if calm := briefOf(&model.IncidentsOverview{}, nil, nil, &aiops.ClusterRisk{TotalEntities: 121}, &model.OverviewSignals{}, nil, briefNow); calm.Anomalies != nil {
		t.Errorf("没有异常时不点名：%+v", calm.Anomalies)
	}
	// 徽章与标题同一个判断：不说「一切正常」
	if b.Pill != model.BriefPillWatch {
		t.Errorf("有异常还没成事件时徽章：%s", b.Pill)
	}
}

type briefSourceStub struct {
	BriefSource
	riskErr, detailErr, sigErr, ovErr, invErr error
	inv                                       *model.IncidentInvestigation
	invAsked                                  *int
	detail                                    *aiops.IncidentDetail
	pods                                      []cluster.Pod
}

func (s briefSourceStub) GetPods(context.Context, string, model.PodQueryOpts) ([]cluster.Pod, error) {
	return s.pods, nil
}

func (s briefSourceStub) GetOverviewSignals(context.Context, string) (*model.OverviewSignals, error) {
	if s.sigErr != nil {
		return nil, s.sigErr
	}
	return &model.OverviewSignals{}, nil
}
func (s briefSourceStub) GetIncidentsOverview(context.Context, string, *time.Location, time.Time) (*model.IncidentsOverview, error) {
	if s.ovErr != nil {
		return nil, s.ovErr
	}
	return &model.IncidentsOverview{Active: 1, ActiveFirst: &model.IncidentRefSummary{ID: "inc-1", SubjectName: "checkout", Severity: "high"},
		ActiveLead: &model.ActiveLead{ID: "inc-1", SubjectName: "checkout", Severity: "high", Via: model.ActiveLeadViaSelf}}, nil
}
func (s briefSourceStub) GetIncidentInvestigation(context.Context, string, func(string) bool) (*model.IncidentInvestigation, error) {
	if s.invAsked != nil {
		*s.invAsked++
	}
	return s.inv, s.invErr
}
func (s briefSourceStub) GetAIOpsClusterRisk(context.Context, string) (*aiops.ClusterRisk, error) {
	return nil, s.riskErr
}
func (s briefSourceStub) GetAIOpsIncidentDetail(context.Context, string) (*aiops.IncidentDetail, error) {
	return s.detail, s.detailErr
}
func (s briefSourceStub) GetSLOSummary(context.Context, string) (*model.SLOSummary, error) {
	return &model.SLOSummary{}, nil
}

// 风险读不到、事件详情读不到：简报照出（少了那部分），不整个失败
func TestBrief_PartialSourcesStillBrief(t *testing.T) {
	b, err := NewBriefer(briefSourceStub{riskErr: errors.New("engine down"), detailErr: errors.New("db busy")}).Brief(context.Background(), "c1", briefNow, false)
	if err != nil || b == nil || b.State != model.BriefStateIncident {
		t.Errorf("应照出事件简报：%+v %v", b, err)
	}
	if len(b.Unavailable) != 2 || b.Unavailable[0] != model.BriefPartRisk || b.Unavailable[1] != model.BriefPartIncidentDetail {
		t.Errorf("读不到的部分标出来：%v", b.Unavailable)
	}
}

// 全站信号、事件汇总读不到时也照出：标出来；不知道有没有事件时不说「一切正常」
func TestBrief_SignalsAndIncidentsUnavailable(t *testing.T) {
	b, err := NewBriefer(briefSourceStub{sigErr: errors.New("store down"), ovErr: errors.New("db locked")}).Brief(context.Background(), "c1", briefNow, false)
	if err != nil || b == nil {
		t.Fatalf("应照出简报：%v", err)
	}
	if len(b.Unavailable) != 2 || b.Unavailable[0] != model.BriefPartSignals || b.Unavailable[1] != model.BriefPartIncidents {
		t.Errorf("读不到的部分：%v", b.Unavailable)
	}
	if b.Pill != model.BriefPillUnknown || b.Title.Code != CodeBriefIncidentsUnknown || b.Tone != model.ToneWarn || b.Since != nil || len(b.KPIs) != 4 {
		t.Errorf("不知道有没有事件：%+v", b)
	}
	if _, err := NewBriefer(briefSourceStub{sigErr: model.ErrSnapshotNotReady}).Brief(context.Background(), "c1", briefNow, false); !errors.Is(err, ErrNotReady) {
		t.Errorf("集群还没有快照仍是 ErrNotReady：%v", err)
	}
}

// 有事件且有调查结论时，有 ai.analyze 的人多一句调查定的根因；没有权限时不取调查
func TestBrief_InvestigationSentence(t *testing.T) {
	asked := 0
	src := briefSourceStub{invAsked: &asked, inv: &model.IncidentInvestigation{Status: model.InvestigationDone, Structured: true,
		Findings: model.InvestigationFindings{RootCause: model.InvestigationRoot{Statement: "inventory-db 的内存上限不够"}}}}
	b, _ := NewBriefer(src).Brief(context.Background(), "c1", briefNow, true)
	last := b.Body[len(b.Body)-1]
	if last.Code != CodeBriefIncidentInvestigation || last.Params["statement"] != "inventory-db 的内存上限不够" || asked != 1 {
		t.Errorf("调查那句：%+v（取了 %d 次）", b.Body, asked)
	}
	b, _ = NewBriefer(src).Brief(context.Background(), "c1", briefNow, false)
	for _, p := range b.Body {
		if p.Code == CodeBriefIncidentInvestigation {
			t.Errorf("没有 ai.analyze 不给那句")
		}
	}
	if asked != 1 {
		t.Errorf("没有权限时不取调查：%d", asked)
	}
	src.inv = &model.IncidentInvestigation{Status: model.InvestigationRunning}
	b, _ = NewBriefer(src).Brief(context.Background(), "c1", briefNow, true)
	for _, p := range b.Body {
		if p.Code == CodeBriefIncidentInvestigation {
			t.Errorf("还没查完不给那句")
		}
	}
}

// 结论早于这一轮的起点（复发后还没重新调查）：写明是上一轮（几点）的结论、这一轮还没有结论；这一轮之内的照旧
func TestBrief_InvestigationFromEarlierRound(t *testing.T) {
	roundAt := briefNow.Add(-8 * time.Minute)
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{StartedAt: briefNow.Add(-4 * time.Hour)}}
	detail.RoundStartedAt = roundAt
	earlier := briefNow.Add(-3 * time.Hour).Format(time.RFC3339)
	src := briefSourceStub{detail: detail, inv: &model.IncidentInvestigation{Status: model.InvestigationDone, Structured: true, StartedAt: earlier,
		Findings: model.InvestigationFindings{RootCause: model.InvestigationRoot{Statement: "节点重启"}}}}
	b, _ := NewBriefer(src).Brief(context.Background(), "c1", briefNow, true)
	last := b.Body[len(b.Body)-1]
	if last.Code != CodeBriefIncidentInvestigationEarlier || last.Params["statement"] != "节点重启" || last.Params["at"] != earlier {
		t.Errorf("上一轮的结论要写明：%+v", b.Body)
	}

	// 阳性对照：结论在这一轮开始之后 → 照旧那句
	src.inv.StartedAt = briefNow.Add(-2 * time.Minute).Format(time.RFC3339)
	b, _ = NewBriefer(src).Brief(context.Background(), "c1", briefNow, true)
	if last := b.Body[len(b.Body)-1]; last.Code != CodeBriefIncidentInvestigation {
		t.Errorf("这一轮的结论照旧：%+v", b.Body)
	}
}

// 重启那句按近 24 小时（与资源抽屉、节点结论同一个窗口）：只数上一次重启在窗口内（或时刻不知道）的成员 Pod，次数写明是累计
func TestBrief_RestartsWithinRecentWindow(t *testing.T) {
	member := func(name string) aiops.IncidentMember {
		return aiops.IncidentMember{EntityKey: aiops.EntityKey("data", "pod", name), EntityType: "pod", Namespace: "data", Name: name, Present: true}
	}
	restarted := func(name string, restarts int32, ago time.Duration) cluster.Pod {
		p := cluster.Pod{Summary: cluster.PodSummary{Namespace: "data", Name: name}, Status: cluster.PodStatus{Restarts: restarts}}
		if restarts > 0 {
			p.Containers = []cluster.PodContainerDetail{{Name: "c", RestartCount: restarts, LastTerminationTime: briefNow.Add(-ago).Format(time.RFC3339)}}
		}
		return p
	}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{StartedAt: briefNow.Add(-time.Hour)},
		Members: []aiops.IncidentMember{member("db-0"), member("db-1"), member("db-2")}}
	src := briefSourceStub{detail: detail, pods: []cluster.Pod{
		restarted("db-0", 40, 2*time.Hour), restarted("db-1", 5, 72*time.Hour), restarted("db-2", 0, 0), restarted("other", 9, time.Hour)}}
	b, _ := NewBriefer(src).Brief(context.Background(), "c1", briefNow, false)
	var got *model.Phrase
	for i := range b.Body {
		if b.Body[i].Code == CodeBriefIncidentRestarts {
			got = &b.Body[i]
		}
	}
	if got == nil || got.Params["pods"] != 1 || got.Params["count"] != 40 || got.Params["span"] != int(RecentTerminationWindow/time.Second) {
		t.Fatalf("只数 24 小时内重启过的成员、写累计：%+v", b.Body)
	}

	// 阳性对照：成员都很久没重启 → 不说重启
	src.pods = []cluster.Pod{restarted("db-0", 40, 48*time.Hour), restarted("db-1", 5, 72*time.Hour)}
	b, _ = NewBriefer(src).Brief(context.Background(), "c1", briefNow, false)
	for _, p := range b.Body {
		if p.Code == CodeBriefIncidentRestarts {
			t.Errorf("都很久没重启，不说重启：%+v", p)
		}
	}
}

// 最早那起风险已回落、正在确认：徽章换成「已回落，确认中」，正文第一句写还要多久（后端给秒数）；色调不再是红
func TestBrief_IncidentClearing(t *testing.T) {
	ov := &model.IncidentsOverview{Active: 1, ActiveFirst: &model.IncidentRefSummary{ID: "inc-1", SubjectName: "checkout", Severity: "high"},
		ActiveLead: &model.ActiveLead{ID: "inc-1", SubjectName: "checkout", Severity: "high", Via: model.ActiveLeadViaSelf}}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{StartedAt: briefNow.Add(-30 * time.Minute)}}
	detail.Clearing = aiops.NewIncidentClearing(briefNow.Add(-4*time.Minute), briefNow.Add(6*time.Minute), briefNow)
	b := briefOf(ov, detail, nil, nil, &model.OverviewSignals{}, nil, briefNow)
	if b.Pill != model.BriefPillClearing || b.Tone != model.ToneWarn || b.IncidentID == nil {
		t.Fatalf("确认中：%+v", b)
	}
	if len(b.Body) == 0 || b.Body[0].Code != CodeBriefIncidentClearing || b.Body[0].Params["remainingSeconds"] != int64(360) {
		t.Errorf("正文第一句写还要多久：%+v", b.Body)
	}
	// 阳性对照：没回落的照旧是进行中
	detail.Clearing = nil
	if b := briefOf(ov, detail, nil, nil, &model.OverviewSignals{}, nil, briefNow); b.Pill != model.BriefPillIncident || b.Tone != model.ToneCrit {
		t.Errorf("没回落：%+v", b)
	}
}

// 最近 7 天的事件里还有在恢复观察的：简报不说「都已恢复」
func TestBrief_RecentIncidentsRecovering(t *testing.T) {
	ov := &model.IncidentsOverview{Last7d: 86, MTTR: model.RecoveryBasis{Closed: 82, Recovering: 4}}
	sig := &model.OverviewSignals{Tightest: &model.NodeUsage{Name: "node-a", MemPct: 50}}
	b := briefOf(ov, nil, nil, &aiops.ClusterRisk{TotalEntities: 10}, sig, &model.SLOSummary{WindowDays: 7}, briefNow)
	found := false
	for _, p := range b.Body {
		if p.Code == CodeBriefRecentIncidents {
			t.Errorf("还有在观察的不说都已恢复：%+v", b.Body)
		}
		if p.Code == CodeBriefRecentIncidentsRecovering && p.Params["count"] == 86 && p.Params["recovering"] == 4 {
			found = true
		}
	}
	if !found {
		t.Errorf("正文：%+v", b.Body)
	}
}
