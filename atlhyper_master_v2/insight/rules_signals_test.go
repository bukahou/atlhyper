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

// snapSource 固定的快照与进行中的事件；按 expected 筛
type snapSource struct {
	snap      *cluster.ClusterSnapshot
	incidents []*aiops.Incident
}

func (s snapSource) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}

func (s snapSource) GetAIOpsIncidents(_ context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	var out []*aiops.Incident
	for _, inc := range s.incidents {
		if opts.Expected != aiops.ExpectedExclude || !inc.IsExpected() {
			out = append(out, inc)
		}
	}
	return out, len(out), nil
}

func TestLogsInsight(t *testing.T) {
	logs := func(sum *log.Summary) *model.Insight {
		out, err := buildLogs(context.Background(), snapSource{snap: &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{LogsSummary: sum}}}, Request{ClusterID: "c1"})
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
	// 摘要按（命名空间，服务名，环境）分行；句子不分环境：同一服务几个环境加起来再比（checkout 两个环境 30 + 25 > gateway 40）
	got = logs(&log.Summary{TotalEntries: 500, SeverityCounts: map[string]int64{"ERROR": 95}, ServiceErrors: []log.ServiceErrorCount{
		{Namespace: "shop", Service: "gateway", Environment: "prod", Count: 40}, {Namespace: "shop", Service: "checkout", Environment: "prod", Count: 30}, {Namespace: "shop", Service: "checkout", Environment: "dev", Count: 25}}})
	if len(got.Detail) != 1 || got.Detail[0].Params["service"] != "checkout" || got.Detail[0].Params["count"] != int64(55) {
		t.Errorf("错误最多的服务按全部环境算：%+v", got.Detail)
	}
	// 阳性对照：不报环境（旧版 Agent）时与以前一样取第一行
	got = logs(&log.Summary{TotalEntries: 500, SeverityCounts: map[string]int64{"ERROR": 70}, ServiceErrors: []log.ServiceErrorCount{{Namespace: "shop", Service: "gateway", Count: 40}, {Namespace: "shop", Service: "checkout", Count: 30}}})
	if len(got.Detail) != 1 || got.Detail[0].Params["service"] != "gateway" || got.Detail[0].Params["count"] != int64(40) {
		t.Errorf("不分环境的摘要：%+v", got.Detail)
	}
	if _, err := buildLogs(context.Background(), snapSource{snap: &cluster.ClusterSnapshot{}}, Request{}); err != model.ErrSnapshotNotReady {
		t.Errorf("没有摘要时数据没就绪：%v", err)
	}
}

func TestTracesInsight(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 412, SuccessRate: 0.66, P95Ms: 1820}, {Name: "gateway", Namespace: "shop", SpanCount: 900, SuccessRate: 1, P95Ms: 120}},
		APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{{Id: "db", Name: "inventory-db", Type: "database"}}, Edges: []apm.TopologyEdge{{Source: "shop/checkout", Target: "db", TimeSharePct: 92}}},
	}}
	bad, _ := tracesInsight(snap, "checkout", apm.ServiceScope{})
	if bad.Headline.Code != CodeTracesErrors || bad.Tone != model.ToneWarn || len(bad.Detail) != 1 || bad.Detail[0].Code != CodeServiceTimeIn {
		t.Errorf("出错的服务：%+v", bad)
	}
	ok, _ := tracesInsight(snap, "", apm.ServiceScope{})
	if ok.Headline.Code != CodeTracesOK || ok.Headline.Params["service"] != "gateway" {
		t.Errorf("不指定服务时取请求最多的：%+v", ok)
	}
	if _, err := tracesInsight(snap, "nope", apm.ServiceScope{}); err != ErrNotFound {
		t.Errorf("没有这个服务：%v", err)
	}
	if none, _ := tracesInsight(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}, "", apm.ServiceScope{}); none.Headline.Code != CodeTracesNone {
		t.Errorf("没有链路：%+v", none)
	}
}

// 顶栏选了别的时间窗：结论按网关现查的那份说（日志不点名服务；链路覆盖快照的统计）
func TestSignalsInsight_Window(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{LogsSummary: &log.Summary{TotalEntries: 5}}}
	got, err := buildLogs(context.Background(), snapSource{snap: snap}, Request{ClusterID: "c1", Logs: &model.LogsWindow{Total: 9000, Errors: 30}})
	if err != nil || got.Headline.Code != CodeLogsErrors || got.Headline.Params["count"] != int64(30) || got.Headline.Params["total"] != int64(9000) || len(got.Detail) != 0 {
		t.Errorf("日志按窗口：%+v %v", got, err)
	}
	win := &model.APMWindow{Services: []apm.APMService{{Name: "api", Namespace: "shop", SpanCount: 100, SuccessRate: 1, P95Ms: 80}}, Topology: &apm.Topology{}}
	got, err = buildTraces(context.Background(), snapSource{snap: &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}}, Request{ClusterID: "c1", APM: win})
	if err != nil || got.Headline.Code != CodeTracesOK || got.Headline.Params["service"] != "api" {
		t.Errorf("链路按窗口：%+v %v", got, err)
	}
}
