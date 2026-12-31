// program_usage.go 一台机器一段时间里每个程序用了多少（Agent 送的见 model_v3/metrics/program_usage.go）。
//
// Agent 只送用得多的几个，与整台的合计：一格里的平均 = 这一格里它的数加起来，除以整台的读过几次；没有送它的那几次当 0。

package query

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/metrics"
)

const (
	programPoints  = 120 // 一条曲线大约几格
	programRows    = 8   // 整段里平均用得最多的几个
	programPeaks   = 3   // 另加：任何一格里排在前几名的
	maxProgramRows = 12
)

// programSteps 一格可以多宽（秒）
var programSteps = []int{15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200}

// programStep 一格多宽：大约 programPoints 格，不比读的间隔密
func programStep(window, every time.Duration) int {
	for _, step := range programSteps {
		if step >= int(every.Seconds()) && window.Seconds()/float64(step) <= programPoints {
			return step
		}
	}
	return programSteps[len(programSteps)-1]
}

// programUsageQuery 各行每格的和、读过几次；读写换成每秒。间隔要是常量：两种宽度各写一遍，不写成 toIntervalSecond(if(…))
func programUsageQuery(cpuStep, restStep int) string {
	from := func(table, value string, names ...string) string {
		return fmt.Sprintf(`
			SELECT MetricName AS metric, Attributes AS a, TimeUnix AS t, %s AS value
			FROM %s
			WHERE MetricName IN ('%s') AND ResourceAttributes['net.host.name'] = ? AND TimeUnix >= ? AND TimeUnix < ?`, value, table, strings.Join(names, "', '"))
	}
	return fmt.Sprintf(`
		SELECT metric, a['%s'] AS direction, a['%s'] AS kind, a['%s'] AS unit, a['%s'] AS program, a['%s'] AS container,
		       if(metric = '%s', toStartOfInterval(t, toIntervalSecond(%d)), toStartOfInterval(t, toIntervalSecond(%d))) AS ts, sum(value) AS value, count() AS times
		FROM (%s
			UNION ALL%s
		)
		GROUP BY metric, direction, kind, unit, program, container, ts
		ORDER BY ts
		LIMIT 200000`,
		metrics.AttrDiskDirection, metrics.AttrProgramKind, metrics.AttrProgramUnit, metrics.AttrProgramName, metrics.AttrContainerID,
		metrics.MetricProgramCPU, cpuStep, restStep,
		from("otel_metrics_gauge", "Value", metrics.MetricProgramCPU, metrics.MetricProgramsOff),
		from("otel_metrics_sum", "if(MetricName = '"+metrics.MetricProgramDiskIO+"', Value / greatest(dateDiff('millisecond', StartTimeUnix, TimeUnix) / 1000, 1), Value)",
			metrics.MetricProgramMemory, metrics.MetricProgramDiskIO))
}

// containerNamesQuery 这几个容器叫什么：Docker 的由收容器用量的那一份报，Podman 的没有
var containerNamesQuery = fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS id, argMax(Attributes['%[2]s'], TimeUnix)
		FROM otel_metrics_gauge
		WHERE MetricName = '%[3]s' AND ResourceAttributes['net.host.name'] = ? AND TimeUnix >= ? AND TimeUnix < ? AND id IN ?
		GROUP BY id`, metrics.AttrContainerID, metrics.AttrContainerName, metrics.MetricContainerCPU)

const hostAliveQuery = `SELECT count() FROM otel_metrics_gauge WHERE MetricName = 'node_load1' AND ResourceAttributes['net.host.name'] = ? AND TimeUnix >= ? AND TimeUnix < ?`

// programCell 一行的一格
type programCell struct {
	metric, direction, kind, unit, program, container string
	at                                                time.Time
	value                                             float64
	times                                             uint64
}

// ProgramUsage 见 repository.MetricsQueryRepository
func (r *metricsRepository) ProgramUsage(ctx context.Context, nodeName string, from, to time.Time) (*metrics.ProgramUsage, error) {
	host := r.resolveHostID(ctx, nodeName)
	cpuStep, restStep := programStep(to.Sub(from), metrics.ProgramCPUEvery), programStep(to.Sub(from), metrics.ProgramRestEvery)
	window := []any{host, from, to}
	rows, err := r.client.Query(ctx, programUsageQuery(cpuStep, restStep), slices.Concat(window, window)...)
	if err != nil {
		return nil, fmt.Errorf("查每个程序的用量: %w", err)
	}
	defer rows.Close()
	var cells []programCell
	var containers []string
	for rows.Next() {
		var c programCell
		if err := rows.Scan(&c.metric, &c.direction, &c.kind, &c.unit, &c.program, &c.container, &c.at, &c.value, &c.times); err != nil {
			return nil, err
		}
		if c.container != "" && !slices.Contains(containers, c.container) {
			containers = append(containers, c.container)
		}
		cells = append(cells, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	names := map[string]string{}
	if len(containers) > 0 {
		if names, err = r.containerNames(ctx, append(window, containers)); err != nil {
			return nil, err
		}
	}
	out := programUsageOf(cells, names, cpuStep, restStep)
	if out.Alive = out.Reported || out.Off; !out.Alive {
		var count uint64
		if err := r.client.QueryRow(ctx, hostAliveQuery, window...).Scan(&count); err != nil {
			return nil, fmt.Errorf("查这台机器有没有报: %w", err)
		}
		out.Alive = count > 0
	}
	return out, nil
}

func (r *metricsRepository) containerNames(ctx context.Context, args []any) (map[string]string, error) {
	rows, err := r.client.Query(ctx, containerNamesQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("查容器的名字: %w", err)
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}
	return names, rows.Err()
}

// programTable 一样东西：每格整台的，与各行的
type programTable struct {
	times map[time.Time]uint64 // 整台的读过几次
	total map[time.Time]float64
	rows  map[metrics.ProgramKey]*programLine
}

type programLine struct {
	kind   metrics.ProgramKind
	values map[time.Time]float64
}

func newProgramTable() *programTable {
	return &programTable{times: map[time.Time]uint64{}, total: map[time.Time]float64{}, rows: map[metrics.ProgramKey]*programLine{}}
}

func programUsageOf(cells []programCell, containerNames map[string]string, cpuStep, restStep int) *metrics.ProgramUsage {
	tables := map[metrics.ProgramResource]*programTable{}
	off := false
	for _, c := range cells {
		off = off || c.metric == metrics.MetricProgramsOff
		for _, resource := range resourcesOf(c.metric, c.direction) {
			if tables[resource] == nil {
				tables[resource] = newProgramTable()
			}
			tables[resource].add(c, containerNames, resource == metrics.ProgramDisk && c.direction == metrics.DiskWrite)
		}
	}
	out := &metrics.ProgramUsage{Off: off, Lists: []metrics.ProgramList{}}
	for _, resource := range metrics.ProgramResources {
		if t := tables[resource]; t != nil && len(t.times) > 0 {
			step := restStep
			if resource == metrics.ProgramCPU {
				step = cpuStep
			}
			out.Lists = append(out.Lists, t.list(resource, step))
		}
	}
	out.Reported = len(out.Lists) > 0
	return out
}

func resourcesOf(metric, direction string) []metrics.ProgramResource {
	switch {
	case metric == metrics.MetricProgramCPU:
		return []metrics.ProgramResource{metrics.ProgramCPU}
	case metric == metrics.MetricProgramMemory:
		return []metrics.ProgramResource{metrics.ProgramMemory}
	case direction == metrics.DiskRead:
		return []metrics.ProgramResource{metrics.ProgramDisk, metrics.ProgramRead}
	case direction == metrics.DiskWrite:
		return []metrics.ProgramResource{metrics.ProgramDisk, metrics.ProgramWrite}
	}
	return nil
}

// add 名字是机器上来的，认不出的不要（算在「其他」里）。second 是同一格的另一半（读与写合起来时的写），次数只数一遍
func (t *programTable) add(c programCell, containerNames map[string]string, second bool) {
	if c.metric == metrics.MetricProgramCPU {
		c.value *= 100
	}
	if c.kind == string(metrics.ProgramTotal) {
		t.total[c.at] += c.value
		if !second || t.times[c.at] == 0 {
			t.times[c.at] = c.times
		}
		return
	}
	kind := metrics.ProgramKind(c.kind)
	key := metrics.ProgramKey{Unit: strings.TrimSuffix(strings.TrimSuffix(c.unit, ".service"), ".scope"), Program: c.program, Pods: kind == metrics.ProgramPods}
	if c.container != "" {
		if key.Container = strings.TrimPrefix(containerNames[c.container], "/"); key.Container == "" {
			key.Container = c.container[:min(12, len(c.container))]
		}
	}
	if kind == metrics.ProgramPlain {
		if key.Unit+key.Container != "" || !metrics.ValidPlainProgramName(key.Program) {
			return
		}
		t.line(key, kind).values[c.at] += c.value
		return
	}
	for _, name := range []string{key.Unit, key.Program, key.Container} {
		if name != "" && !metrics.ValidProgramName(name) {
			return
		}
	}
	if !metrics.ValidProgramKind(kind) || (kind != metrics.ProgramPods && kind != metrics.ProgramSession && key.Unit+key.Container == "") {
		return
	}
	t.line(key, kind).values[c.at] += c.value
}

func (t *programTable) line(key metrics.ProgramKey, kind metrics.ProgramKind) *programLine {
	line := t.rows[key]
	if line == nil {
		line = &programLine{values: map[time.Time]float64{}}
		t.rows[key] = line
	}
	line.kind = kind // 一格一格按先后来的：以最近的为准
	return line
}

func (t *programTable) list(resource metrics.ProgramResource, step int) metrics.ProgramList {
	out := metrics.ProgramList{Resource: resource, StepSeconds: step, Rows: []metrics.ProgramRow{}}
	for at := range t.times {
		out.Times = append(out.Times, at)
	}
	slices.SortFunc(out.Times, time.Time.Compare)
	for _, at := range out.Times {
		out.Total = append(out.Total, t.total[at]/float64(t.times[at]))
	}
	type ranked struct {
		metrics.ProgramRow
		sum    float64
		peaked bool
	}
	var all []*ranked
	for key, line := range t.rows {
		one := &ranked{ProgramRow: metrics.ProgramRow{Kind: line.kind, Unit: key.Unit, Program: key.Program, Container: key.Container}}
		for _, at := range out.Times {
			value := line.values[at] / float64(t.times[at])
			one.Values, one.sum = append(one.Values, value), one.sum+value
		}
		all = append(all, one)
	}
	name := func(r *ranked) string { return string(r.Kind) + " " + r.Unit + r.Container + " " + r.Program }
	sortBy := func(value func(*ranked) float64) {
		slices.SortFunc(all, func(a, b *ranked) int {
			if x, y := value(a), value(b); x != y {
				if x > y {
					return -1
				}
				return 1
			}
			return strings.Compare(name(a), name(b))
		})
	}
	for i := range out.Times {
		sortBy(func(r *ranked) float64 { return r.Values[i] })
		for _, r := range all[:min(programPeaks, len(all))] {
			r.peaked = r.peaked || r.Values[i] > 0
		}
	}
	sortBy(func(r *ranked) float64 { return r.sum })
	for i, r := range all {
		if r.sum > 0 && len(out.Rows) < maxProgramRows && (i < programRows || r.peaked) {
			out.Rows = append(out.Rows, r.ProgramRow)
		}
	}
	return out
}
