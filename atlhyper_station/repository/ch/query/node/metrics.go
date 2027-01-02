// metrics.go 节点指标仓库的对外入口。一台节点的当前值在 metrics_node.go 组装，各项的查询在 metrics_<哪一项>.go。

package node

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
)

// metricsRepository Metrics 查询仓库
type metricsRepository struct {
	client   sdk.ClickHouseClient
	nodeRepo repository.NodeRepository

	// IP → NodeName 缓存
	ipMapMu   sync.RWMutex
	ipMap     map[string]string
	ipMapTime time.Time
	ipMapTTL  time.Duration

	// ClickHouse 里近期有数据的主机标识（net.host.name）缓存；全节点采集每轮都会刷新它
	hostIDsMu   sync.RWMutex
	hostIDs     []string
	hostIDsTime time.Time

	// 各网卡断过几次（nic_carrier.go），所有节点共用一次查询
	carriers nicCarriers

	// 最近被终止的进程（oom_kills.go），所有节点共用一次查询
	kills oomKills

	// 各盘的刷写（metrics_disk_flush.go），所有节点共用一次查询
	flushes diskFlushes

	// 盘的健康、软 RAID、ZFS、内存纠错（metrics_host_health.go），所有节点共用一次查询
	healths hostHealths
}

// hostIDsTTL 主机标识缓存的有效期。标识只随 Collector 配置变化，全节点采集每轮也会刷新。
const hostIDsTTL = time.Minute

// NewMetricsQueryRepository 创建 Metrics 查询仓库
//
// nodeRepo 用于 IP→NodeName 映射（K8s Node 的 InternalIP → Node.Name）
func NewMetricsQueryRepository(client sdk.ClickHouseClient, nodeRepo repository.NodeRepository) repository.MetricsQueryRepository {
	return &metricsRepository{
		client:   client,
		nodeRepo: nodeRepo,
		ipMapTTL: 5 * time.Minute,
	}
}

// ListAllNodeMetrics 获取所有节点的指标快照
func (r *metricsRepository) ListAllNodeMetrics(ctx context.Context) ([]metrics.NodeMetrics, error) {
	ipMap, err := r.getIPMap(ctx)
	if err != nil {
		return nil, fmt.Errorf("get IP map: %w", err)
	}

	// 获取所有有数据的节点的主机标识
	ids, err := r.listActiveHostIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active nodes: %w", err)
	}
	r.rememberHostIDs(ids)

	ipByName := nodeIPByName(ipMap)
	names := map[string]string{} // 主机标识 → 节点名
	for _, id := range ids {
		if _, outside := machine.NameOfHost(id); !outside {
			names[id] = NodeNameOfHost(id, ipMap)
		}
	}
	result := r.metricsOfHosts(ctx, names)
	for i := range result {
		// host 标识是主机名，真实 IP 从 K8s 节点信息反查；查不到留空
		//（空可在前端隐藏，错值会误导）
		result[i].NodeIP = ipByName[result[i].NodeName]
	}
	return result, nil
}

// metricsOfHosts 几台（主机标识 → 名字）各自的指标快照，按名字排；查不出来的不在里面
func (r *metricsRepository) metricsOfHosts(ctx context.Context, names map[string]string) []metrics.NodeMetrics {
	// 节点间并行采集（限并发 4）。
	// 旧实现串行迭代且共享一个 context 超时：ClickHouse 一慢，
	// 排在后面的节点全部被 deadline 取消（2026-08-29 压测实况：
	// 7 节点里前 2 个有数据、后 5 个全零）。并行后所有节点公平
	// 分享同一个时间窗，慢也是一起慢，不再有位置歧视。
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	result := make([]metrics.NodeMetrics, 0, len(names))
	for id, name := range names {
		wg.Add(1)
		go func(id, name string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			nm, err := r.buildNodeMetrics(ctx, id, name)
			if err != nil || nm == nil {
				return
			}
			mu.Lock()
			result = append(result, *nm)
			mu.Unlock()
		}(id, name)
	}
	wg.Wait()
	// 并发完成顺序不定，按节点名排序保证输出稳定
	sort.Slice(result, func(i, j int) bool { return result[i].NodeName < result[j].NodeName })
	return result
}

// GetNodeMetrics 获取单节点指标快照
func (r *metricsRepository) GetNodeMetrics(ctx context.Context, nodeName string) (*metrics.NodeMetrics, error) {
	return r.buildNodeMetrics(ctx, r.resolveHostID(ctx, nodeName), nodeName)
}

// GetNodeMetricsSeries 获取单指标时序数据
func (r *metricsRepository) GetNodeMetricsSeries(ctx context.Context, nodeName string, metric string, since time.Duration) ([]metrics.Point, error) {
	hostID := r.resolveHostID(ctx, nodeName)
	sec := sqlpart.SinceSeconds(since)

	// 根据指标类型判断查询方式
	switch {
	case isCounterMetric(metric):
		return r.queryCounterSeries(ctx, hostID, metric, sec)
	default:
		return r.queryGaugeSeries(ctx, hostID, metric, sec)
	}
}

// GetMetricsSummary 获取集群节点指标概览
//
// ⚠️ 这是一次完整的全节点扫描（8 节点 × 17 条 SQL）。快照路径已改为从同周期的
// ListAllNodeMetrics 结果直接派生（metrics.SummarizeNodes），本方法只留给
// Command 按需查询；⛔ 不要在同一周期里既调它又调 ListAllNodeMetrics。
func (r *metricsRepository) GetMetricsSummary(ctx context.Context) (*metrics.Summary, error) {
	all, err := r.ListAllNodeMetrics(ctx)
	if err != nil {
		return nil, err
	}
	return metrics.SummarizeNodes(all), nil
}
