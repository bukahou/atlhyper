// atlhyper_master_v2/notifier/pipeline/maintenance.go
// 维护时段：集群失联、监控数据断了、K8s 事件这三种不经过事件的告警，在时段里才出的不通知；时段结束时还在的按新告警发
// （与静默到期同一条路，见 refreshHolds）
package pipeline

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/maintenance"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// MaintenanceWindowReader 全部维护时段（database.MaintenanceWindowRepository 满足）
type MaintenanceWindowReader interface {
	List(ctx context.Context) ([]*database.MaintenanceWindow, error)
}

// loadWindows 读维护时段。读不出来时当没有（宁可多发），⛔ 不让它挡住别的通知
func (p *AlertPipeline) loadWindows(ctx context.Context) []*database.MaintenanceWindow {
	if p.repos.Windows == nil {
		return nil
	}
	windows, err := p.repos.Windows.List(ctx)
	if err != nil {
		p.warnWindows("读维护时段失败，这一轮当没有时段", err)
		return nil
	}
	return windows
}

// inMaintenance 这条告警是不是维护时段里才出的：只看不经过事件的三种来源。时段开始前就在持续的不算，照常通知
func (p *AlertPipeline) inMaintenance(a *alert.Alert, current *settings, now time.Time) bool {
	if a.Source != alert.SourceHeartbeat && a.Source != alert.SourceTelemetry && a.Source != alert.SourceK8sEvent {
		return false
	}
	target := maintenance.Target{ClusterID: a.ClusterID, Namespace: a.Label(alert.LabelNamespace), Subject: a.Label(alert.LabelSubject)}
	match, err := maintenance.Covering(current.windows, target, a.StartsAt, now)
	if err != nil {
		p.warnWindows("维护时段算不出来，这条告警照常通知", err)
	}
	return match != nil
}

func (p *AlertPipeline) warnWindows(message string, err error) {
	if allowed, dropped := p.windowWarnings.allow(message); allowed {
		log.Warn(message, "err", err, "droppedSinceLastLog", dropped, "logInterval", noReceiverWarnWindow.String())
	}
}
