package insight

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"context"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
)

type snapSource struct{ snap *cluster.ClusterSnapshot }

func (s snapSource) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}

func (s snapSource) GetAIOpsIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}

func TestLogsInsight(t *testing.T) {
	logs := func(sum *log.Summary) *model.Insight {
		out, err := buildLogs(context.Background(), snapSource{&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{LogsSummary: sum}}}, Request{ClusterID: "c1"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := logs(&log.Summary{TotalEntries: 0}); got.Headline.Code != CodeLogsNone {
		t.Errorf("没有日志：%+v", got)
	}
	if got := logs(&log.Summary{TotalEntries: 500, SeverityCounts: map[string]int64{"INFO": 500}}); got.Headline.Code != CodeLogsOK || got.Tone != model.ToneOK {
		t.Errorf("没有错误：%+v", got)
	}
	got := logs(&log.Summary{TotalEntries: 500, SeverityCounts: map[string]int64{"ERROR": 45}, ServiceErrors: []log.ServiceErrorCount{{Service: "checkout", Count: 42}}})
	if got.Headline.Code != CodeLogsErrors || got.Headline.Params["count"] != int64(45) || len(got.Detail) != 1 || got.Detail[0].Params["service"] != "checkout" {
		t.Errorf("有错误：%+v", got)
	}
	if _, err := buildLogs(context.Background(), snapSource{&cluster.ClusterSnapshot{}}, Request{}); err != model.ErrSnapshotNotReady {
		t.Errorf("没有摘要时数据没就绪：%v", err)
	}
}

func TestTracesInsight(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 412, SuccessRate: 0.66, P95Ms: 1820}, {Name: "gateway", Namespace: "shop", SpanCount: 900, SuccessRate: 1, P95Ms: 120}},
		APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{{Id: "db", Name: "inventory-db", Type: "database"}}, Edges: []apm.TopologyEdge{{Source: "shop/checkout", Target: "db", TimeSharePct: 92}}},
	}}
	bad, _ := tracesInsight(snap, "checkout", nil)
	if bad.Headline.Code != CodeTracesErrors || bad.Tone != model.ToneWarn || len(bad.Detail) != 1 || bad.Detail[0].Code != CodeServiceTimeIn {
		t.Errorf("出错的服务：%+v", bad)
	}
	ok, _ := tracesInsight(snap, "", nil)
	if ok.Headline.Code != CodeTracesOK || ok.Headline.Params["service"] != "gateway" {
		t.Errorf("不指定服务时取请求最多的：%+v", ok)
	}
	if _, err := tracesInsight(snap, "nope", nil); err != ErrNotFound {
		t.Errorf("没有这个服务：%v", err)
	}
	if none, _ := tracesInsight(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}, "", nil); none.Headline.Code != CodeTracesNone {
		t.Errorf("没有链路：%+v", none)
	}
}

// 顶栏选了别的时间窗：结论按网关现查的那份说（日志不点名服务；链路覆盖快照的统计）
func TestSignalsInsight_Window(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{LogsSummary: &log.Summary{TotalEntries: 5}}}
	got, err := buildLogs(context.Background(), snapSource{snap}, Request{ClusterID: "c1", Logs: &model.LogsWindow{Total: 9000, Errors: 30}})
	if err != nil || got.Headline.Code != CodeLogsErrors || got.Headline.Params["count"] != int64(30) || got.Headline.Params["total"] != int64(9000) || len(got.Detail) != 0 {
		t.Errorf("日志按窗口：%+v %v", got, err)
	}
	win := &model.APMWindow{Services: []apm.APMService{{Name: "api", Namespace: "shop", SpanCount: 100, SuccessRate: 1, P95Ms: 80}}, Topology: &apm.Topology{}}
	got, err = buildTraces(context.Background(), snapSource{&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}}, Request{ClusterID: "c1", APM: win})
	if err != nil || got.Headline.Code != CodeTracesOK || got.Headline.Params["service"] != "api" {
		t.Errorf("链路按窗口：%+v %v", got, err)
	}
}
