package insight

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
)

func spanOf(t *testing.T, name string, x *model.Insight, err error) any {
	t.Helper()
	if err != nil {
		t.Fatalf("%s：%v", name, err)
	}
	return x.Headline.Params["span"]
}

// 结论句说的那段时间由后端给（span，秒）：按窗口现查时是页面的时间窗，用快照时是快照覆盖的时间
func TestInsight_SpanFollowsWindow(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	week := Request{ClusterID: "c1", From: now.Add(-7 * 24 * time.Hour), To: now}
	weekSec := int64(7 * 24 * 3600)

	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{LogsSummary: &log.Summary{TotalEntries: 5}}}
	x, err := buildLogs(ctx, snapSource{snap}, Request{ClusterID: "c1"})
	if got := spanOf(t, "日志快照", x, err); got != int64(log.SummaryWindow.Seconds()) {
		t.Errorf("日志用快照时 span = %v，want %d", got, int64(log.SummaryWindow.Seconds()))
	}
	r := week
	r.Logs = &model.LogsWindow{Total: 39436}
	x, err = buildLogs(ctx, snapSource{snap}, r)
	if got := spanOf(t, "日志按窗口", x, err); got != weekSec {
		t.Errorf("日志按 7 天现查时 span = %v，want %d", got, weekSec)
	}

	empty := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	x, err = buildTraces(ctx, snapSource{empty}, Request{ClusterID: "c1"})
	if got := spanOf(t, "链路快照", x, err); got != int64(apm.SnapshotWindow.Seconds()) {
		t.Errorf("链路用快照时 span = %v", got)
	}
	r = week
	r.APM = &model.APMWindow{Services: []apm.APMService{{Name: "api", Namespace: "shop", SpanCount: 20669, SuccessRate: 0.997, P95Ms: 80}}, Topology: &apm.Topology{}}
	x, err = buildTraces(ctx, snapSource{empty}, r)
	if got := spanOf(t, "链路按窗口", x, err); got != weekSec {
		t.Errorf("链路按 7 天现查时 span = %v", got)
	}
}
