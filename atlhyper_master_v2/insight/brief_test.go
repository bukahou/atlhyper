package insight

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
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
	b := briefOf(ov, detail, &memberRestarts{pods: 1, restarts: restarts}, &model.OverviewSignals{Basis: []string{"metrics"}}, briefNow)
	if b.State != model.BriefStateIncident || b.Pill != model.BriefPillIncident || b.Tone != model.ToneCrit || b.IncidentID == nil || *b.IncidentID != "inc-1" || b.Since == nil || *b.Since != "2026-11-30T05:20:00Z" {
		t.Fatalf("状态：%+v", b)
	}
	if len(b.Body) != 1 || b.Body[0].Code != phrases.CodeBriefIncidentRestarts {
		t.Errorf("正文：%+v", b.Body)
	}
	if len(b.Suggestions) != 3 || b.Suggestions[0].Code != phrases.CodeAskHowToFix {
		t.Errorf("建议：%+v", b.Suggestions)
	}

	// 详情取不到：只说主体
	if b := briefOf(ov, nil, nil, &model.OverviewSignals{}, briefNow); b.Title.Code != phrases.CodeBriefIncidentPlain || b.Since != nil || b.Tone != model.ToneCrit {
		t.Errorf("没有详情：%+v", b)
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
func (s briefSourceStub) GetAIOpsIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}
func (s briefSourceStub) GetIncidentCauses(context.Context, string, []string) (map[string]*model.IncidentCause, error) {
	return nil, nil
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
	b, err := NewBriefer(&calmStub{sigErr: errors.New("store down"), ovErr: errors.New("db locked"), fresh: freshness(model.FreshnessLive, model.FreshnessLive)}).Brief(context.Background(), "c1", briefNow, false)
	if err != nil || b == nil {
		t.Fatalf("应照出简报：%v", err)
	}
	if len(b.Unavailable) != 2 || b.Unavailable[0] != model.BriefPartSignals || b.Unavailable[1] != model.BriefPartIncidents {
		t.Errorf("读不到的部分：%v", b.Unavailable)
	}
	if b.Pill != model.BriefPillUnknown || b.Title.Code != phrases.CodeBriefIncidentsUnknown || b.Tone != model.ToneWarn || b.Since != nil || len(b.Calm.KPIs) != 3 {
		t.Errorf("不知道有没有事件：%+v", b)
	}
	if _, err := NewBriefer(briefSourceStub{sigErr: model.ErrSnapshotNotReady}).Brief(context.Background(), "c1", briefNow, false); !errors.Is(err, ErrNotReady) {
		t.Errorf("集群还没有快照仍是 ErrNotReady：%v", err)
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
		if b.Body[i].Code == phrases.CodeBriefIncidentRestarts {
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
		if p.Code == phrases.CodeBriefIncidentRestarts {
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
	b := briefOf(ov, detail, nil, &model.OverviewSignals{}, briefNow)
	if b.Pill != model.BriefPillClearing || b.Tone != model.ToneWarn || b.IncidentID == nil {
		t.Fatalf("确认中：%+v", b)
	}
	if len(b.Body) == 0 || b.Body[0].Code != phrases.CodeBriefIncidentClearing || b.Body[0].Params["remainingSeconds"] != int64(360) {
		t.Errorf("正文第一句写还要多久：%+v", b.Body)
	}
	// 阳性对照：没回落的照旧是进行中
	detail.Clearing = nil
	if b := briefOf(ov, detail, nil, &model.OverviewSignals{}, briefNow); b.Pill != model.BriefPillIncident || b.Tone != model.ToneCrit {
		t.Errorf("没回落：%+v", b)
	}
}
