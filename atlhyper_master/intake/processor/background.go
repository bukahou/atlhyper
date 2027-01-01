// atlhyper_master_v2/processor/background.go
// 收下的快照在后台处理：每个集群一次处理一份，来不及时只留最新的一份
package processor

import (
	"context"
	"runtime/debug"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"AtlHyper/model_v3/cluster"
)

// MeterName 本包在 OpenTelemetry 里的名字
const MeterName = "AtlHyper/atlhyper_master_v2/processor"

// 指标名（都带属性 cluster）
const (
	// SnapshotDurationMetric 处理一份快照用了多久：从存进 DataHub 到回调（事件落库、检测、变更比对）全部做完
	SnapshotDurationMetric = "atlhyper.processor.snapshot.duration"
	// SnapshotsSupersededMetric 收下了、还没轮到处理就被更新的一份换掉的快照份数
	SnapshotsSupersededMetric = "atlhyper.processor.snapshots.superseded"
)

// stopTimeout 停机时等收下的快照处理完的上限（正在处理的一份加上排着的一份）
const stopTimeout = 10 * time.Second

// arrival 收下了、还没轮到处理的一份快照
type arrival struct {
	ctx      context.Context // 带着请求的链路标识（日志用），不随请求结束而取消
	snapshot *cluster.ClusterSnapshot
}

// workers 正在处理的集群数。每个有活的集群一个协程，处理完就退出，所以最多就是集群数
type workers struct {
	mu      sync.Mutex
	active  int
	idle    chan struct{} // active 回到 0 时关闭
	stopped bool
}

// begin 起一个协程之前登记；已停机时返回 false
func (w *workers) begin() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return false
	}
	if w.active == 0 {
		w.idle = make(chan struct{})
	}
	w.active++
	return true
}

func (w *workers) end() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.active--; w.active == 0 {
		close(w.idle)
	}
}

// done 此刻在处理的都做完时关闭的通道；没有在处理的为 nil
func (w *workers) done() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.active == 0 {
		return nil
	}
	return w.idle
}

// WaitIdle 等收下的快照都处理完
func (p *processorImpl) WaitIdle() {
	if done := p.workers.done(); done != nil {
		<-done
	}
}

// Stop 不再收新的，等收下的都处理完（最多 stopTimeout）；须在引擎、事件持久化停止之前调
func (p *processorImpl) Stop() {
	p.workers.mu.Lock()
	p.workers.stopped = true
	p.workers.mu.Unlock()
	done := p.workers.done()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(stopTimeout):
		log.Warn("停机时还有快照没处理完，不再等", "waited", stopTimeout.String())
	}
}

// enqueue 把收下的一份排上（拿着 ingest.mu 调）：没有协程在处理这个集群就起一个；已经排着一份没轮到的，换成这一份。
// 换掉的那份只经 enricher 记一遍（Agent 有的内容只带一次，如接入体检的完整结果），不进 DataHub、不做检测
func (p *processorImpl) enqueue(ctx context.Context, clusterID string, ingest *clusterIngest, next *cluster.ClusterSnapshot) error {
	if !ingest.running {
		if !p.workers.begin() {
			return errStopping
		}
		ingest.running = true
		go p.work(clusterID, ingest)
	}
	if replaced := ingest.pending; replaced != nil {
		if p.enricher != nil {
			p.enricher.EnrichSnapshot(clusterID, replaced.snapshot)
		}
		if ingest.superseded++; ingest.superseded == 1 {
			log.WarnContext(ctx, "上一份快照还没处理完，中间收下的只留最新的一份", "cluster", clusterID)
		}
		if p.metrics.superseded != nil {
			p.metrics.superseded.Add(ctx, 1, clusterAttribute(clusterID))
		}
	}
	ingest.pending = &arrival{ctx: context.WithoutCancel(ctx), snapshot: next}
	return nil
}

// work 一个集群的处理协程：一份一份处理，没有排着的就退出
func (p *processorImpl) work(clusterID string, ingest *clusterIngest) {
	defer p.workers.end()
	for p.processNext(clusterID, ingest) {
	}
}

// processNext 处理排着的那一份；没有时返回 false。处理时崩了只丢这一份：留下日志，接着处理后面的
func (p *processorImpl) processNext(clusterID string, ingest *clusterIngest) (more bool) {
	defer func() {
		if cause := recover(); cause != nil {
			log.Error("处理快照时崩了，这一份没做完，接着处理下一份", "cluster", clusterID, "panic", cause, "stack", string(debug.Stack()))
			more = true
		}
	}()
	started := time.Now()
	next := p.takePending(clusterID, ingest)
	if next == nil {
		return false
	}
	p.logProcessed(next.ctx, clusterID, next.snapshot)
	// 触发回调（Event / SLO / 检测 / 变更）：到它返回之前这个集群不会存进更新的一份，回调里几处读到的都是这一份
	if p.onSnapshotReceived != nil {
		p.onSnapshotReceived(clusterID)
	}
	if p.metrics.duration != nil {
		p.metrics.duration.Record(next.ctx, time.Since(started).Seconds(), clusterAttribute(clusterID))
	}
	return true
}

// takePending 取出排着的那一份，补全、存进 DataHub；没有时返回 nil，并记下这个集群没有协程在处理了
func (p *processorImpl) takePending(clusterID string, ingest *clusterIngest) *arrival {
	ingest.mu.Lock()
	defer ingest.mu.Unlock()
	next := ingest.pending
	if next == nil {
		ingest.running = false
		return nil
	}
	ingest.pending = nil
	if ingest.superseded > 0 {
		log.InfoContext(next.ctx, "接着处理最新的一份快照", "cluster", clusterID, "中间没处理的", ingest.superseded)
		ingest.superseded = 0
	}
	// 与上一次处理的是同一批请求的服务统计标出来（下游照样显示、不当新读数）：和上一次处理的比，中间没处理的不算
	if next.snapshot.OTel != nil {
		next.snapshot.OTel.UnpackMinutes()
		ingest.apm.mark(next.snapshot.OTel.APMServices)
	}
	// 补上 Master 记下的（链路服务名对应等），之后读快照的各处看到同一份
	if p.enricher != nil {
		p.enricher.EnrichSnapshot(clusterID, next.snapshot)
	}
	if err := p.store.SetSnapshot(clusterID, next.snapshot); err != nil {
		log.ErrorContext(next.ctx, "快照没存进 DataHub，这一份不处理", "cluster", clusterID, "err", err)
		ingest.running = false // 排着的已经取走：下一份来时另起协程
		return nil
	}
	return next
}

func clusterAttribute(clusterID string) metric.MeasurementOption {
	return metric.WithAttributes(attribute.String("cluster", clusterID))
}

// processorMetrics 没给 Meter 时各项为 nil，只记日志
type processorMetrics struct {
	duration   metric.Float64Histogram
	superseded metric.Int64Counter
}

// newProcessorMetrics 建不起来的那一项只少了指标，处理照常
func newProcessorMetrics(m metric.Meter) processorMetrics {
	if m == nil {
		return processorMetrics{}
	}
	duration, err := m.Float64Histogram(SnapshotDurationMetric, metric.WithDescription("处理一份快照用了多久"), metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60))
	if err != nil {
		log.Warn("快照处理时长的指标建立失败", "err", err)
	}
	superseded, err := m.Int64Counter(SnapshotsSupersededMetric,
		metric.WithDescription("收下后没轮到处理就被更新的一份换掉的快照份数"), metric.WithUnit("{snapshot}"))
	if err != nil {
		log.Warn("没处理的快照份数的计数器建立失败", "err", err)
	}
	return processorMetrics{duration: duration, superseded: superseded}
}
