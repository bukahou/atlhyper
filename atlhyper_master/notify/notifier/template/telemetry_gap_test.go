package template

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
)

// 监控数据断了：断的是什么、从几点起、哪些看不到、先去看哪里；两种断法先看的不同；恢复的一条不再写看不到什么
func TestRender_TelemetryGap(t *testing.T) {
	renderer, err := NewAlertRenderer("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	render := func(kind alert.Kind, how, summary string) string {
		t.Helper()
		item := Item{Kind: kind, Alert: alert.Alert{Fingerprint: "telemetry:prod", Source: alert.SourceTelemetry, ClusterID: "prod", Severity: alert.SeverityHigh, Status: alert.StatusFiring, Kind: kind,
			Title: "监控数据断了", Summary: summary, Details: map[string]string{alert.DetailTelemetryGap: how}, StartsAt: renderNow.Add(-12 * time.Minute)}}
		message, err := renderer.Render(database.NotifyReceiverSlack, []Item{item}, renderNow)
		if err != nil {
			t.Fatal(err)
		}
		return message.Body
	}
	stopped := render(alert.KindFiring, alert.TelemetryGapNoData, "没有新的监控数据进来")
	for _, want := range []string{"[prod] 高 · 监控数据断了 · 没有新的监控数据进来", "*开始时间:* 2026-11-15 11:53:00 UTC", "*这段时间看不到:* 服务的错误率、延迟", "*先去看:* 采集器（OTel Collector）"} {
		if !strings.Contains(stopped, want) {
			t.Errorf("缺「%s」：\n%s", want, stopped)
		}
	}
	if body := render(alert.KindFiring, alert.TelemetryGapQueryFailed, "监控数据查不出来"); !strings.Contains(body, "*先去看:* 存监控数据的 ClickHouse") {
		t.Errorf("查不了时先看库：\n%s", body)
	}
	if body := render(alert.KindResolved, alert.TelemetryGapNoData, "监控数据又有了"); strings.Contains(body, "看不到") || strings.Contains(body, "先去看") {
		t.Errorf("恢复的一条不写这两项：\n%s", body)
	}
}
