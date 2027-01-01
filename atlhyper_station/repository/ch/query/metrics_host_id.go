// metrics_host_id.go 节点名、节点 IP 与 ClickHouse 里主机标识的对应。

package query

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_station/model"
	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger"
)

// =============================================================================
// IP → NodeName 映射
// =============================================================================

// NodeNamesByIP 节点 IP → 节点名（带缓存），给要把主机标识对回节点名的别的查询用
func NodeNamesByIP(client sdk.ClickHouseClient, nodeRepo repository.NodeRepository) func(context.Context) (map[string]string, error) {
	return (&metricsRepository{client: client, nodeRepo: nodeRepo, ipMapTTL: 5 * time.Minute}).getIPMap
}

// getIPMap 获取 IP→NodeName 映射（带缓存）
func (r *metricsRepository) getIPMap(ctx context.Context) (map[string]string, error) {
	r.ipMapMu.RLock()
	if r.ipMap != nil && time.Since(r.ipMapTime) < r.ipMapTTL {
		m := r.ipMap
		r.ipMapMu.RUnlock()
		return m, nil
	}
	r.ipMapMu.RUnlock()

	r.ipMapMu.Lock()
	defer r.ipMapMu.Unlock()

	// Double-check
	if r.ipMap != nil && time.Since(r.ipMapTime) < r.ipMapTTL {
		return r.ipMap, nil
	}

	nodes, err := r.nodeRepo.List(ctx, model.ListOptions{})
	if err != nil {
		return nil, err
	}

	m := make(map[string]string, len(nodes))
	for _, n := range nodes {
		if n.Addresses.InternalIP != "" {
			m[n.Addresses.InternalIP] = n.GetName()
		}
	}

	r.ipMap = m
	r.ipMapTime = time.Now()
	return m, nil
}

// =============================================================================
// 主机标识：节点在 ClickHouse 里的 ResourceAttributes['net.host.name']
// =============================================================================
//
// 标识由 Collector 给 node-exporter 打的 instance 标签决定（当前是 K8s 节点名，早期是节点 IP），
// 不受本项目控制。按节点查询必须用 ClickHouse 里实际出现的写法，否则 SQL 成功、返回 0 行。

// resolveHostID 返回节点在 ClickHouse 里的主机标识。
// 节点 IP 只用于识别「标识是 IP」的写法；K8s 节点列表取不到时按节点名查。
func (r *metricsRepository) resolveHostID(ctx context.Context, nodeName string) string {
	var nodeIP string
	if ipMap, err := r.getIPMap(ctx); err == nil {
		nodeIP = nodeIPByName(ipMap)[nodeName]
	}
	return pickHostID(nodeName, nodeIP, r.activeHostIDs(ctx))
}

// pickHostID 在近期出现过的主机标识里找这个节点：先认节点名，再认节点 IP；都没有时用节点名
// （当前 Collector 的写法）。
func pickHostID(nodeName, nodeIP string, activeIDs []string) string {
	if slices.Contains(activeIDs, nodeName) {
		return nodeName
	}
	if nodeIP != "" && slices.Contains(activeIDs, nodeIP) {
		return nodeIP
	}
	return nodeName
}

// activeHostIDs 近期有数据的主机标识（带缓存）。查询失败时返回 nil，由 pickHostID 按节点名处理。
func (r *metricsRepository) activeHostIDs(ctx context.Context) []string {
	r.hostIDsMu.RLock()
	if r.hostIDs != nil && time.Since(r.hostIDsTime) < hostIDsTTL {
		ids := r.hostIDs
		r.hostIDsMu.RUnlock()
		return ids
	}
	r.hostIDsMu.RUnlock()

	ids, err := r.listActiveHostIDs(ctx)
	if err != nil {
		logger.Warn("近期主机标识查询失败，按节点名查询", "err", err)
		return nil
	}
	r.rememberHostIDs(ids)
	return ids
}

func (r *metricsRepository) rememberHostIDs(ids []string) {
	r.hostIDsMu.Lock()
	r.hostIDs = ids
	r.hostIDsTime = time.Now()
	r.hostIDsMu.Unlock()
}

// nodeIPByName 把 getIPMap 的 IP→节点名 反转为 节点名→IP。
// 指标的 host 标识是主机名（net.host.name），NodeIP 需从 K8s 节点信息反查；
// 直接拿主机名凑数会让前端把同一个主机名显示两遍。
func nodeIPByName(ipToName map[string]string) map[string]string {
	m := make(map[string]string, len(ipToName))
	for ip, name := range ipToName {
		m[name] = ip
	}
	return m
}

// listActiveHostIDs 从 ClickHouse 获取最近有数据的节点的主机标识
func (r *metricsRepository) listActiveHostIDs(ctx context.Context) ([]string, error) {
	return QueryActiveHostIDs(ctx, r.client)
}

// QueryActiveHostIDs 最近 5 分钟上报过 node_load1 的主机标识（每个节点一个）。
func QueryActiveHostIDs(ctx context.Context, client sdk.ClickHouseClient) ([]string, error) {
	query := `
		SELECT DISTINCT ResourceAttributes['net.host.name'] AS ip
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_load1'
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
	`
	rows, err := client.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// nodeNameOfHost 主机标识 → 节点名：标识是节点 IP 时按节点列表换成名字，否则标识就是节点名
func nodeNameOfHost(host string, ipToName map[string]string) string {
	if name := ipToName[host]; name != "" {
		return name
	}
	return host
}
