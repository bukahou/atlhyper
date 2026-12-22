// atlhyper_master_v2/aiops/incident/write_metrics.go
// 事件写入队列与复发日志的指标：积压看得见（最老一步等了多久、最终丢了几步、重启补写了几次）
package incident

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// MeterName 本包在 OpenTelemetry 里的名字
const MeterName = "AtlHyper/atlhyper_master_v2/aiops/incident"

// 指标名（经 Master 已有的指标导出）
const (
	// WriteBacklogAgeMetric 写入队列里最老一步已经等了多久（秒）；没有积压为 0
	WriteBacklogAgeMetric = "atlhyper.aiops.incident.write_backlog.age"
	// WritesDroppedMetric 最终没写成、丢掉的写入步数（属性 reason：overflow 超上限挤掉 / exit 停机时还没写成 / rejected 重试也不会成）
	WritesDroppedMetric = "atlhyper.aiops.incident.writes.dropped"
	// RecurrenceReplaysMetric 启动时重放复发日志的行数（属性 result：applied 补写 / already_recorded 已写过 / abandoned 没补）
	RecurrenceReplaysMetric = "atlhyper.aiops.incident.recurrence_replays"
)

// 丢掉写入的原因（指标属性 reason）
const (
	dropOverflow = "overflow"
	dropExit     = "exit"
	dropRejected = "rejected"
)

// writeMetrics 没调 ExportMetrics 时两个计数器为 nil，只记日志
type writeMetrics struct {
	dropped metric.Int64Counter
	replays metric.Int64Counter
}

// ExportMetrics 在 meter 上建这几项指标（主控装配时调一次；不调则只记日志）。
// 建不起来的那一项只少了指标，写入与补写照常
func (s *Store) ExportMetrics(m metric.Meter) {
	dropped, err := m.Int64Counter(WritesDroppedMetric,
		metric.WithDescription("事件写入最终没写成、丢掉的步数"), metric.WithUnit("{write}"))
	if err != nil {
		log.Warn("事件写入丢弃的计数器建立失败", "err", err)
	}
	replays, err := m.Int64Counter(RecurrenceReplaysMetric,
		metric.WithDescription("启动时重放复发日志的行数"), metric.WithUnit("{recurrence}"))
	if err != nil {
		log.Warn("复发补写的计数器建立失败", "err", err)
	}
	s.writeMu.Lock()
	s.metrics = writeMetrics{dropped: dropped, replays: replays}
	s.writeMu.Unlock()

	_, err = m.Float64ObservableGauge(WriteBacklogAgeMetric,
		metric.WithDescription("事件写入队列里最老一步已经等了多久；没有积压为 0"), metric.WithUnit("s"),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			o.Observe(s.BacklogAge().Seconds())
			return nil
		}))
	if err != nil {
		log.Warn("事件写入积压的指标建立失败", "err", err)
	}
}

func (m writeMetrics) countDropped(ctx context.Context, reason string, n int) {
	if m.dropped != nil && n > 0 {
		m.dropped.Add(ctx, int64(n), metric.WithAttributes(attribute.String("reason", reason)))
	}
}

func (m writeMetrics) countReplays(ctx context.Context, r RecurrenceReplay) {
	if m.replays == nil {
		return
	}
	for result, n := range map[string]int{replayApplied: r.Applied, replayAlreadyRecorded: r.AlreadyRecorded, replayAbandoned: r.Abandoned} {
		if n > 0 {
			m.replays.Add(ctx, int64(n), metric.WithAttributes(attribute.String("result", result)))
		}
	}
}
