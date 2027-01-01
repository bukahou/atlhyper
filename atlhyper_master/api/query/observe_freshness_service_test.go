package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

func logsItem(t *testing.T, usual loggap.Baseline) model.SignalFreshnessItem {
	t.Helper()
	resp := freshnessOf(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{
		MetricsAt: freshnessNow.Add(-10 * time.Second), TracesAt: freshnessNow.Add(-20 * time.Second), LogsAt: freshnessNow.Add(-30 * time.Second),
	}}}, freshnessNow, usual)
	return findSignal(t, resp, "logs")
}

// 一个服务断了、别的服务还在打日志：日志整体是 live，按服务判出这一个
func TestFreshness_OneServiceSilentWhileOthersLog(t *testing.T) {
	usual := loggap.Baseline{Learned: true, MaxGap: 2 * time.Minute, Services: []loggap.ServiceBaseline{
		{Service: "shop/checkout", LastAt: freshnessNow.Add(-40 * time.Minute), Learned: true, MaxGap: 3 * time.Minute},
		{Service: "shop/gateway", LastAt: freshnessNow.Add(-30 * time.Second), Learned: true, MaxGap: time.Minute},
		// 本来就少：每 60 分钟一条，现在 40 分钟没来 ⇒ 不判
		{Service: "shop/report", LastAt: freshnessNow.Add(-40 * time.Minute), Learned: true, MaxGap: 60 * time.Minute},
		// 刚认识、没学满 ⇒ 不判
		{Service: "shop/new", LastAt: freshnessNow.Add(-40 * time.Minute), Learned: false},
	}}
	item := logsItem(t, usual)
	if item.Status != model.FreshnessLive {
		t.Fatalf("日志整体还在来：%s", item.Status)
	}
	if len(item.SilentServices) != 1 || item.SilentServices[0].Service != "shop/checkout" || item.SilentServices[0].UsualGapSeconds != 180 ||
		item.SilentServices[0].LastDataAt != freshnessNow.Add(-40*time.Minute).UTC().Format(time.RFC3339) {
		t.Errorf("只判出停了的那一个：%+v", item.SilentServices)
	}
}

// 对照：没学满（主控刚启动）时不按服务判；没超过 15 分钟的不判
func TestFreshness_ServiceSilentNeedsLearnedAndQuiet(t *testing.T) {
	svc := []loggap.ServiceBaseline{{Service: "shop/checkout", LastAt: freshnessNow.Add(-40 * time.Minute), Learned: true, MaxGap: time.Minute}}
	if item := logsItem(t, loggap.Baseline{Learned: false, Services: svc}); len(item.SilentServices) != 0 {
		t.Errorf("集群没学满：%+v", item.SilentServices)
	}
	svc[0].LastAt = freshnessNow.Add(-10 * time.Minute)
	if item := logsItem(t, loggap.Baseline{Learned: true, Services: svc}); len(item.SilentServices) != 0 {
		t.Errorf("10 分钟没来还不到 15 分钟：%+v", item.SilentServices)
	}
}
