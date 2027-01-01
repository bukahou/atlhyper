// atlhyper_master_v2/processor/processor.go
// Processor 数据处理层
// 负责接收 AgentSDK 传来的数据，进行校验，写入 DataHub
package processor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/metric"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("Processor")

// errStopping 主控正在停止，不再收快照
var errStopping = errors.New("processor is stopping")

// Processor 数据处理器接口（Agent 入口用的两项）
type Processor interface {
	// ProcessSnapshot 收下 Agent 上报的快照：校验、判定收不收，排上就返回。返回 nil = 收下了（或按次序不用再处理），
	// 不等于处理完：存进 DataHub、事件落库、检测、变更比对都在后台，同一个集群一份一份来；来不及时只留最新的一份
	ProcessSnapshot(ctx context.Context, clusterID string, snapshot *cluster.ClusterSnapshot) error

	// ProcessHeartbeat 处理心跳
	ProcessHeartbeat(clusterID, version string) error
}

// SnapshotProcessor 处理器加上收尾（主控装配时持有）
type SnapshotProcessor interface {
	Processor
	// WaitIdle 等收下的快照都处理完
	WaitIdle()
	// Stop 不再收新的，等收下的处理完（有上限）
	Stop()
}

// SnapshotEnricher 快照写入 DataHub 之前补上 Agent 没带全的信息（serviceworkload.Memory：Master 记下的链路服务名对应）。
// 实现方自己负责持久化，Processor 不碰数据库
type SnapshotEnricher interface {
	EnrichSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot)
}

// ChainEnrichers 几个补快照的按顺序依次补（nil 的跳过）
func ChainEnrichers(enrichers ...SnapshotEnricher) SnapshotEnricher {
	return enricherChain(enrichers)
}

type enricherChain []SnapshotEnricher

func (c enricherChain) EnrichSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) {
	for _, e := range c {
		if e != nil {
			e.EnrichSnapshot(clusterID, snapshot)
		}
	}
}

// processorImpl Processor 实现
type processorImpl struct {
	store              datahub.Store
	enricher           SnapshotEnricher       // nil 时不补
	onSnapshotReceived func(clusterID string) // 快照存进 DataHub 之后的回调（触发 Event/Metrics/SLO 持久化）
	now                func() time.Time

	// 各集群的接收顺序（见 admission.go）与后台处理（见 background.go）
	ingestMu sync.Mutex
	ingests  map[string]*clusterIngest
	workers  workers
	metrics  processorMetrics

	// 状态追踪（用于变化检测）
	mu         sync.RWMutex
	lastCounts map[string]snapshotCounts
	lastStale  map[string]string // 集群 → 上一份快照里没采到的资源类别（变化时才记日志）
}

type snapshotCounts struct {
	pods   int
	nodes  int
	events int
}

// Config Processor 配置
type Config struct {
	Store datahub.Store
	// Enricher 写入之前补快照；nil 时不补。收下而没轮到处理就被换掉的也经它一遍
	Enricher SnapshotEnricher
	// OnSnapshotReceived 快照存进 DataHub 之后在后台调；同一个集群一次一份，返回之前不会存进更新的一份
	OnSnapshotReceived func(clusterID string)
	// Meter 处理时长与没轮到处理的份数发到这里；nil = 只记日志
	Meter metric.Meter
	// Now 判断上一个进程停报多久用的时钟；nil 用 time.Now（测试换成固定时钟）
	Now func() time.Time
}

// NewProcessor 创建 Processor
func NewProcessor(cfg Config) SnapshotProcessor {
	return &processorImpl{
		store:              cfg.Store,
		enricher:           cfg.Enricher,
		onSnapshotReceived: cfg.OnSnapshotReceived,
		now:                cfg.Now,
		ingests:            make(map[string]*clusterIngest),
		metrics:            newProcessorMetrics(cfg.Meter),
		lastCounts:         make(map[string]snapshotCounts),
		lastStale:          make(map[string]string),
	}
}

// ProcessSnapshot 见 Processor
func (p *processorImpl) ProcessSnapshot(ctx context.Context, clusterID string, snapshot *cluster.ClusterSnapshot) error {
	// 1. 校验
	if err := p.validateSnapshot(clusterID, snapshot); err != nil {
		return fmt.Errorf("validate snapshot: %w", err)
	}

	// 2. 判定收不收：同一 Agent 进程重复送到的、比已收下的更早采集的不再处理。
	// 锁只管判定与排队，不等正在处理的那一份
	ingest := p.ingestFor(clusterID)
	ingest.mu.Lock()
	defer ingest.mu.Unlock()
	prev, err := p.lastAccepted(clusterID, ingest)
	if err != nil {
		return fmt.Errorf("get snapshot: %w", err)
	}
	now := p.clock()
	if verdict := ingest.decide(prev, snapshot, now); verdict != admitted {
		logIgnored(ingest, clusterID, verdict, prev, snapshot)
		return nil
	}

	// 3. 清洗：整份清单副本类注解、环境变量上写着的 AtlHyper 自己的凭据不进入存储（不依赖上报方已经清理过）
	snapshot.DropManifestCopyAnnotations()
	snapshot.HideOwnCredentials()

	// 4. 排上，后台处理
	if err := p.enqueue(ctx, clusterID, ingest, snapshot); err != nil {
		return err
	}
	if replaced := ingest.accepted(prev, snapshot, now); replaced != "" {
		log.InfoContext(ctx, "集群的 Station 换了进程，之后只收新进程的快照", "cluster", clusterID, "之前", replaced, "现在", snapshot.AgentRunID)
	}
	return nil
}

// lastAccepted 这个集群最近收下的一份：排着的，没有排着的就是存储里的（正在处理的那一份已经在存储里）
func (p *processorImpl) lastAccepted(clusterID string, ingest *clusterIngest) (*cluster.ClusterSnapshot, error) {
	if ingest.pending != nil {
		return ingest.pending.snapshot, nil
	}
	return p.store.GetSnapshot(clusterID)
}

// logProcessed 存进 DataHub 之后留日志：资源数量、没采到的类别，变化时才用 INFO / WARN
func (p *processorImpl) logProcessed(ctx context.Context, clusterID string, snapshot *cluster.ClusterSnapshot) {
	// 检测资源数量变化，决定日志级别
	current := snapshotCounts{
		pods:   len(snapshot.Pods),
		nodes:  len(snapshot.Nodes),
		events: len(snapshot.Events),
	}

	p.mu.RLock()
	last, exists := p.lastCounts[clusterID]
	p.mu.RUnlock()

	if !exists || current != last {
		// 首次或资源数量变化，输出 INFO 日志
		log.InfoContext(ctx, "快照处理完成",
			"cluster", clusterID,
			"pods", current.pods,
			"nodes", current.nodes,
			"events", current.events,
		)
		p.mu.Lock()
		p.lastCounts[clusterID] = current
		p.mu.Unlock()
	} else {
		// 无变化，输出 DEBUG 日志
		log.DebugContext(ctx, "快照处理完成",
			"cluster", clusterID,
			"pods", current.pods,
			"nodes", current.nodes,
			"events", current.events,
		)
	}

	// Agent 有资源类别没采到（沿用旧数据或已留空）：变化时记一条，不在每份快照里重复
	p.logStaleKindsChange(ctx, clusterID, snapshot.StaleKinds)
}

// ProcessHeartbeat 处理心跳
func (p *processorImpl) ProcessHeartbeat(clusterID, version string) error {
	if clusterID == "" {
		return fmt.Errorf("cluster_id required")
	}
	return p.store.UpdateHeartbeat(clusterID, version)
}

// validateSnapshot 校验快照
func (p *processorImpl) validateSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	if clusterID == "" {
		return fmt.Errorf("cluster_id required")
	}
	if snapshot == nil {
		return fmt.Errorf("snapshot required")
	}
	if snapshot.ClusterID != "" && snapshot.ClusterID != clusterID {
		return fmt.Errorf("cluster_id mismatch: path=%s, body=%s", clusterID, snapshot.ClusterID)
	}
	return validateVersion(snapshot)
}

// staleKindsKey 把没采到的类别写成可比较的字符串：deployments（沿用）/ ingresses（留空）
func staleKindsKey(kinds []cluster.StaleKind) string {
	parts := make([]string, 0, len(kinds))
	for _, k := range kinds {
		state := "沿用"
		if k.Unavailable {
			state = "留空"
		}
		parts = append(parts, k.Kind+"（"+state+"）")
	}
	return strings.Join(parts, " / ")
}

func (p *processorImpl) logStaleKindsChange(ctx context.Context, clusterID string, kinds []cluster.StaleKind) {
	key := staleKindsKey(kinds)
	p.mu.Lock()
	previous, seen := p.lastStale[clusterID]
	p.lastStale[clusterID] = key
	p.mu.Unlock()
	if previous == key || (!seen && key == "") {
		return
	}
	if key == "" {
		log.InfoContext(ctx, "集群的资源类别已全部采到", "cluster", clusterID, "之前", previous)
		return
	}
	log.WarnContext(ctx, "集群有资源类别本轮没采到", "cluster", clusterID, "类别", key)
}
