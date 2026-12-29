// machine_containers.go 外面的机器上在跑的 Docker 容器。采集器一次看完全部容器、写的是同一个时刻：每台取最近的那一次。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

const (
	// containersSince 回看多久：采集一分钟一次
	containersSince = 10 * time.Minute
	// containersPerMachine 一台最多看多少个
	containersPerMachine = 200
)

type machineContainerRepository struct{ client sdk.ClickHouseClient }

// NewMachineContainerRepository 外面的机器上的容器
func NewMachineContainerRepository(client sdk.ClickHouseClient) repository.MachineContainerRepository {
	return &machineContainerRepository{client: client}
}

// 百分比与开了多久是瞬时值，内存与重启次数是累计值，在两张表里
var machineContainersQuery = fmt.Sprintf(`
		SELECT host, id, t, any(name), any(image), any(project), any(oneoff),
		       maxIf(value, metric = '%[1]s') AS cpu, countIf(metric = '%[1]s') AS cpus,
		       maxIf(value, metric = '%[2]s') AS memory, maxIf(value, metric = '%[3]s') AS restarts, maxIf(value, metric = '%[4]s') AS uptime
		FROM (
			SELECT ResourceAttributes['net.host.name'] AS host, Attributes['container.id'] AS id, TimeUnix AS t, MetricName AS metric, Value AS value,
			       Attributes['container.name'] AS name, Attributes['container.image.name'] AS image, Attributes['%[5]s'] AS project, Attributes['%[6]s'] AS oneoff%[7]s
			UNION ALL
			SELECT ResourceAttributes['net.host.name'], Attributes['container.id'], TimeUnix, MetricName, Value,
			       Attributes['container.name'], Attributes['container.image.name'], Attributes['%[5]s'], Attributes['%[6]s']%[8]s
		)
		WHERE id != '' AND (host, t) IN (
			SELECT ResourceAttributes['net.host.name'] AS host, max(TimeUnix)%[9]s
			GROUP BY host
		)
		GROUP BY host, id, t
		ORDER BY host, any(name), id
		LIMIT %[10]d BY host
	`, metrics.MetricContainerCPU, metrics.MetricContainerMemory, metrics.MetricContainerRestarts, metrics.MetricContainerUptime,
	metrics.LabelComposeProject, metrics.LabelComposeOneOff,
	machineSamples(containersSince, metrics.MetricContainerCPU, metrics.MetricContainerUptime),
	machineSamplesIn("otel_metrics_sum", containersSince, metrics.MetricContainerMemory, metrics.MetricContainerRestarts),
	machineSamples(containersSince, metrics.MetricContainerUptime), containersPerMachine)

// ListMachineContainers 见 repository.MachineContainerRepository
func (r *machineContainerRepository) ListMachineContainers(ctx context.Context) ([]machine.Containers, error) {
	rows, err := r.client.Query(ctx, machineContainersQuery)
	if err != nil {
		return nil, fmt.Errorf("query containers of machines: %w", err)
	}
	defer rows.Close()
	out := []machine.Containers{}
	for rows.Next() {
		var host, oneOff string
		var c machine.Container
		var at time.Time
		var cpu, memory, restarts, uptime float64
		var cpus uint64
		if err := rows.Scan(&host, &c.ID, &at, &c.Name, &c.Image, &c.Project, &oneOff, &cpu, &cpus, &memory, &restarts, &uptime); err != nil {
			return nil, err
		}
		name, ok := machine.NameOfHost(host)
		if !ok || !machine.ValidItemName(c.Name) {
			continue
		}
		c.OneOff, c.MemoryBytes, c.Restarts, c.UptimeSeconds = oneOff == "True", int64(memory), int64(restarts), int64(uptime)
		if cpus > 0 {
			c.CPUPct = &cpu
		}
		if n := len(out); n == 0 || out[n-1].Machine != name {
			out = append(out, machine.Containers{Machine: name, At: at})
		}
		last := &out[len(out)-1]
		last.List = append(last.List, c)
	}
	return out, rows.Err()
}
