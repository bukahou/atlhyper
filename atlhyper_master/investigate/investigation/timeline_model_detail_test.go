package investigation

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 交给模型的时间线：检测记录用给模型的原文（K8s 原因名原样、自己的码带说法）；旧记录没有时退回给人的原文
func TestTimelineText_AnomalyUsesModelDetail(t *testing.T) {
	at := time.Date(2026, 12, 11, 13, 25, 4, 0, time.UTC)
	row := &database.AIOpsIncidentTimeline{Timestamp: at, EventType: aiops.TimelineAnomalyDetected, EntityKey: "ns-a/pod/web-1",
		Detail: "容器异常: 容器 web: 刚崩溃过，已重启", ModelDetail: "容器异常: 容器 web: 刚崩溃过，已重启（RecentCrash）"}
	if got := timelineText(row); got != "发现异常：容器异常: 容器 web: 刚崩溃过，已重启（RecentCrash）" {
		t.Errorf("有给模型的原文：%q", got)
	}
	old := &database.AIOpsIncidentTimeline{Timestamp: at, EventType: aiops.TimelineAnomalyDetected, EntityKey: "ns-a/pod/web-1",
		Detail: "容器异常: 容器 web: OOMKilled"}
	if got := timelineText(old); got != "发现异常：容器异常: 容器 web: OOMKilled" {
		t.Errorf("旧记录退回原文：%q", got)
	}
	ctx := buildTimeline([]*database.AIOpsIncidentTimeline{row}, 1)
	if want := "容器 web: 刚崩溃过，已重启（RecentCrash）"; !strings.Contains(ctx, want) {
		t.Errorf("上下文的时间线一节：%q", ctx)
	}
}
