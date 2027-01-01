// metrics_machines.go 不在 K8s 里的机器：指标与节点的在同一张表、同一种写法，只有主机标识不一样（machine.HostID），
// 所以按一台查的那些查询原样能用；按全部节点算的要把它们排除在外（clusterNodesOnly）。

package query

import (
	"context"
	"fmt"
	"strings"

	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// ClusterNodesOnly 不按哪一台筛、只要集群里的节点时加的条件
const ClusterNodesOnly = "NOT startsWith(ResourceAttributes['net.host.name'], '" + machine.HostPrefix + "')"

// ListMachineMetrics 各台机器现在的指标，NodeName 是它登记的名字；一台都没有时不多查
func (r *metricsRepository) ListMachineMetrics(ctx context.Context) ([]metrics.NodeMetrics, error) {
	ids, err := r.listActiveHostIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active machines: %w", err)
	}
	names := map[string]string{}
	for _, id := range ids {
		if name, ok := machine.NameOfHost(id); ok {
			names[id] = name
		}
	}
	if len(names) == 0 {
		return []metrics.NodeMetrics{}, nil
	}
	systems, err := r.machineSystems(ctx)
	if err != nil {
		return nil, fmt.Errorf("list systems of machines: %w", err)
	}
	result := r.metricsOfHosts(ctx, names)
	for i := range result {
		result[i].NodeIP = ""
		result[i].OS = systems[machine.HostID(result[i].NodeName)]
	}
	return result, nil
}

// machineSystemsQuery 各台机器是哪个系统（/etc/os-release 里给人看的那个名字）
const machineSystemsQuery = `
		SELECT ResourceAttributes['net.host.name'] AS host, argMax(Attributes['pretty_name'], TimeUnix) AS system
		FROM otel_metrics_gauge
		WHERE MetricName = '` + metrics.MetricOSInfo + `'
		  AND TimeUnix >= now() - INTERVAL 15 MINUTE
		  AND startsWith(ResourceAttributes['net.host.name'], '` + machine.HostPrefix + `')
		GROUP BY host
	`

func (r *metricsRepository) machineSystems(ctx context.Context) (map[string]string, error) {
	rows, err := r.client.Query(ctx, machineSystemsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var host, system string
		if err := rows.Scan(&host, &system); err != nil {
			return nil, err
		}
		out[host] = strings.TrimSpace(system)
	}
	return out, rows.Err()
}
