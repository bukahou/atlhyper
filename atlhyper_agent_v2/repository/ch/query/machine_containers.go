// machine_containers.go 外面的机器上的 Docker 容器。在跑的由 docker_stats 报，停着的只有目录还在（file_stats 报有哪些目录、
// 一共几个，一个都没有时也报）。两样各自一次看完全部、写的是同一个时刻：每台各取最近的那一次。

package query

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

const (
	// containersSince 回看多久：采集一分钟一次
	containersSince = 10 * time.Minute
	// containersPerMachine 一台最多看多少个在跑的、多少个停着的
	containersPerMachine = 200
	// stillRunning 在跑的那一份比最近一次报的早这么久，说明现在一个在跑的都没有，或 Docker 答不上来
	stillRunning = 150 * time.Second
)

// containerDir 容器的目录名就是它的编号
var containerDir = regexp.MustCompile(`^[0-9a-f]{64}$`)

type machineContainerRepository struct{ client sdk.ClickHouseClient }

// NewMachineContainerRepository 外面的机器上的容器
func NewMachineContainerRepository(client sdk.ClickHouseClient) repository.MachineContainerRepository {
	return &machineContainerRepository{client: client}
}

// 百分比与开了多久是瞬时值，内存与重启次数是累计值，在两张表里
var runningContainersQuery = fmt.Sprintf(`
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

// containerDirsQuery 每台先是一共几个目录（dir 为空），再是一个个目录，最近变过的在前
var containerDirsQuery = fmt.Sprintf(`
		SELECT host, dir, t, any(value) AS value
		FROM (
			SELECT ResourceAttributes['net.host.name'] AS host, '' AS dir, TimeUnix AS t, Value AS value%[1]s
			UNION ALL
			SELECT ResourceAttributes['net.host.name'], Attributes['%[2]s'], TimeUnix, Value%[3]s AND Attributes['%[2]s'] != ''
		)
		WHERE (host, t) IN (
			SELECT ResourceAttributes['net.host.name'] AS host, max(TimeUnix)%[1]s
			GROUP BY host
		)
		GROUP BY host, dir, t
		ORDER BY host, dir != '', value DESC, dir
		LIMIT %[4]d BY host
	`, machineSamples(containersSince, metrics.MetricFileCount), metrics.AttrFileName,
	machineSamplesIn("otel_metrics_sum", containersSince, metrics.MetricFileChanged), 2*containersPerMachine+1)

// ListMachineContainers 见 repository.MachineContainerRepository
func (r *machineContainerRepository) ListMachineContainers(ctx context.Context) ([]machine.Containers, error) {
	out, err := r.dirs(ctx)
	if err != nil || len(out) == 0 {
		return out, err
	}
	running, err := r.running(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if seen := running[out[i].Machine]; seen != nil {
			addRunning(&out[i], *seen)
		}
	}
	return out, nil
}

// addRunning 把在跑的那一份并进来：太旧的不算，在跑的不再列在停着的里
func addRunning(c *machine.Containers, seen machine.Containers) {
	if c.At.Sub(seen.SeenAt) > stillRunning {
		return
	}
	c.SeenAt, c.List = seen.SeenAt, seen.List
	if seen.SeenAt.After(c.At) {
		c.At = seen.SeenAt
	}
	up := map[string]bool{}
	for _, one := range seen.List {
		up[one.ID] = true
	}
	stopped := []machine.StoppedContainer{}
	for _, one := range c.Stopped {
		if !up[one.ID] {
			stopped = append(stopped, one)
		}
	}
	c.Stopped = stopped
}

func (r *machineContainerRepository) dirs(ctx context.Context) ([]machine.Containers, error) {
	rows, err := r.client.Query(ctx, containerDirsQuery)
	if err != nil {
		return nil, fmt.Errorf("query stopped containers of machines: %w", err)
	}
	defer rows.Close()
	out := []machine.Containers{}
	for rows.Next() {
		var host, dir string
		var at time.Time
		var value float64
		if err := rows.Scan(&host, &dir, &at, &value); err != nil {
			return nil, err
		}
		name, ok := machine.NameOfHost(host)
		if !ok {
			continue
		}
		if dir == "" {
			out = append(out, machine.Containers{Machine: name, At: at, List: []machine.Container{}, Stopped: []machine.StoppedContainer{}, Partial: value > 2*containersPerMachine})
			continue
		}
		changed, ok := momentOf(value)
		if n := len(out); ok && n > 0 && out[n-1].Machine == name && containerDir.MatchString(dir) {
			out[n-1].Stopped = append(out[n-1].Stopped, machine.StoppedContainer{ID: dir, ChangedAt: changed})
		}
	}
	return out, rows.Err()
}

func (r *machineContainerRepository) running(ctx context.Context) (map[string]*machine.Containers, error) {
	rows, err := r.client.Query(ctx, runningContainersQuery)
	if err != nil {
		return nil, fmt.Errorf("query containers of machines: %w", err)
	}
	defer rows.Close()
	out := map[string]*machine.Containers{}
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
		if out[name] == nil {
			out[name] = &machine.Containers{SeenAt: at}
		}
		out[name].List = append(out[name].List, c)
	}
	return out, rows.Err()
}
