package insight

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// briefSLOStub 平静的集群：快照里另有一份入口达标数（与 SLO 页口径不同），SLO 汇总是 SLO 页那一份
type briefSLOStub struct {
	BriefSource
	sig *model.OverviewSignals
	slo *model.SLOSummary
}

func (s briefSLOStub) GetOverviewSignals(context.Context, string) (*model.OverviewSignals, error) {
	return s.sig, nil
}
func (s briefSLOStub) GetIncidentsOverview(context.Context, string, *time.Location, time.Time) (*model.IncidentsOverview, error) {
	return &model.IncidentsOverview{}, nil
}
func (s briefSLOStub) GetAIOpsClusterRisk(context.Context, string) (*aiops.ClusterRisk, error) {
	return nil, nil
}
func (s briefSLOStub) GetSLOSummary(context.Context, string) (*model.SLOSummary, error) {
	return s.slo, nil
}

// 总览的「N 个入口里 N 个达标」与 SLO 页的汇总同一份：判得出的（目标窗口里有请求）里几个达标，并带上目标窗口
func TestBrief_IngressStatusFromSLOSummary(t *testing.T) {
	src := briefSLOStub{
		sig: &model.OverviewSignals{},
		slo: &model.SLOSummary{Total: 16, Judged: 14, Passing: 13, NoData: 2, WindowDays: 7},
	}
	b, err := NewBriefer(src).Brief(context.Background(), "c1", briefNow, false)
	if err != nil {
		t.Fatal(err)
	}
	if b.Title.Code != CodeBriefCalmIngress || b.Title.Params["count"] != 1 || b.Title.Params["total"] != 14 {
		t.Errorf("标题按 SLO 页的汇总说几个没达标：%+v", b.Title)
	}
	var status *model.Phrase
	for i := range b.Body {
		if b.Body[i].Code == CodeBriefIngressStatus {
			status = &b.Body[i]
		}
	}
	if status == nil {
		t.Fatalf("正文里没有入口达标的那句：%+v", b.Body)
	}
	if status.Params["healthy"] != 13 || status.Params["total"] != 14 || status.Params[ParamSpan] != int64(7*24*3600) {
		t.Errorf("入口达标那句：%+v，want 14 个里 13 个、窗口 7 天", status.Params)
	}
}
