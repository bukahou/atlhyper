// machine_logs.go 外面的机器的日志：单独一张表（machine.LogsTable），ServiceName 是哪台机器，来源写在属性里。

package machine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/command"
	"AtlHyper/model/log"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
)

const (
	// containerNamesSince 按编号认容器的名字，回看多久的读数：删掉了的也认得出
	containerNamesSince = 7 * 24 * time.Hour
	maxLogOrigins       = 200
	defaultMachineLogs  = 50
)

type machineLogRepository struct{ client sdk.ClickHouseClient }

// NewMachineLogRepository 外面的机器的日志
func NewMachineLogRepository(client sdk.ClickHouseClient) repository.MachineLogRepository {
	return &machineLogRepository{client: client}
}

const (
	logSourceExpr = "LogAttributes['" + machine.AttrLogSource + "']"
	logOriginExpr = "LogAttributes['" + machine.AttrLogOrigin + "']"
)

// where 时间、级别、关键词；bySource 为真时再加来源
func (r *machineLogRepository) where(p command.QueryMachineLogsParams, names map[string]string, bySource bool) (string, []any, time.Duration, error) {
	conditions, args := []string{"ServiceName = ?"}, []any{machine.HostID(p.Machine)}
	span := p.SinceOr(log.DefaultWindow)
	if p.StartTime != "" {
		from, err := time.Parse(time.RFC3339Nano, p.StartTime)
		if err != nil {
			return "", nil, 0, fmt.Errorf("start_time 不是 RFC 3339 时间: %w", err)
		}
		to, err := time.Parse(time.RFC3339Nano, p.EndTime)
		if err != nil {
			return "", nil, 0, fmt.Errorf("end_time 不是 RFC 3339 时间: %w", err)
		}
		conditions, args = append(conditions, "Timestamp >= ?", "Timestamp <= ?"), append(args, from, to)
		span = to.Sub(from)
	} else {
		conditions = append(conditions, fmt.Sprintf("Timestamp >= now() - INTERVAL %d SECOND", int64(span.Seconds())))
	}
	if p.Query != "" {
		conditions, args = append(conditions, "Body LIKE ?"), append(args, "%"+p.Query+"%")
	}
	if p.Level != "" {
		op, severities := "IN", log.SeveritiesOf(p.Level)
		if p.Level == log.LevelOther {
			op, severities = "NOT IN", log.ClassifiedSeverities()
		}
		conditions, args = append(conditions, "SeverityText "+op+" ("+sqlpart.Placeholders(len(severities))+")"), appendAll(args, severities)
	}
	if bySource && p.Source != "" {
		conditions, args = append(conditions, logSourceExpr+" = ?"), append(args, p.Source)
		if p.Origin != "" {
			origins := []string{p.Origin}
			if p.Source == machine.LogSourceContainer { // 同一个名字先后可以有好几个编号
				for id, name := range names {
					if name == p.Origin {
						origins = append(origins, id)
					}
				}
				slices.Sort(origins)
			}
			conditions, args = append(conditions, logOriginExpr+" IN ("+sqlpart.Placeholders(len(origins))+")"), appendAll(args, origins)
		}
	}
	return "WHERE " + strings.Join(conditions, " AND "), args, span, nil
}

func appendAll(args []any, values []string) []any {
	for _, v := range values {
		args = append(args, v)
	}
	return args
}

// QueryMachineLogs 见 repository.MachineLogRepository
func (r *machineLogRepository) QueryMachineLogs(ctx context.Context, p command.QueryMachineLogsParams) (*command.MachineLogs, error) {
	names, err := r.containerNames(ctx, p.Machine)
	if err != nil {
		return nil, err
	}
	where, args, span, err := r.where(p, names, true)
	if err != nil {
		return nil, err
	}
	out := &command.MachineLogs{Points: []log.HistogramPoint{}, Origins: []machine.LogOrigin{}}
	if out.Logs, err = r.entries(ctx, where, args, p, names); err != nil {
		return nil, err
	}
	if !p.Overview {
		return out, r.client.QueryRow(ctx, "SELECT count() FROM "+machine.LogsTable+" "+where, args...).Scan(&out.Total)
	}
	if err := r.histogram(ctx, out, where, args, span); err != nil {
		return nil, err
	}
	all, args, _, err := r.where(p, names, false)
	if err != nil {
		return nil, err
	}
	out.Origins, err = r.origins(ctx, all, args, names)
	return out, err
}

func (r *machineLogRepository) entries(ctx context.Context, where string, args []any, p command.QueryMachineLogsParams, names map[string]string) ([]machine.LogEntry, error) {
	limit := p.Limit
	if limit == 0 {
		limit = defaultMachineLogs
	}
	rows, err := r.client.Query(ctx, fmt.Sprintf(`
		SELECT Timestamp, SeverityText, Body, %s, %s, LogAttributes['%s'], LogAttributes['%s']
		FROM %s
		%s
		ORDER BY Timestamp DESC
		LIMIT %d OFFSET %d`, logSourceExpr, logOriginExpr, machine.AttrLogIdentifier, machine.AttrLogStream, machine.LogsTable, where, limit, p.Offset), args...)
	if err != nil {
		return nil, fmt.Errorf("query logs of machine: %w", err)
	}
	defer rows.Close()
	out := []machine.LogEntry{}
	for rows.Next() {
		var e machine.LogEntry
		if err := rows.Scan(&e.Timestamp, &e.Severity, &e.Body, &e.Source, &e.Origin, &e.Identifier, &e.Stream); err != nil {
			return nil, err
		}
		e.Level, e.Origin = log.LevelOf(e.Severity), originName(e.Source, e.Origin, names)
		out = append(out, e)
	}
	return out, rows.Err()
}

// originName 容器的写名字，不知道名字的写编号的前 12 位（docker ps 的写法）
func originName(source, origin string, names map[string]string) string {
	if source != machine.LogSourceContainer {
		return origin
	}
	if name := names[origin]; name != "" {
		return name
	}
	return origin[:min(len(origin), 12)]
}

func (r *machineLogRepository) histogram(ctx context.Context, out *command.MachineLogs, where string, args []any, span time.Duration) error {
	step := log.HistogramStep(max(int64(span.Seconds()), 1))
	rows, err := r.client.Query(ctx, fmt.Sprintf(`
		SELECT toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket, SeverityText AS severity, count()
		FROM %s
		%s
		GROUP BY bucket, severity
		ORDER BY bucket ASC`, step, machine.LogsTable, where), args...)
	if err != nil {
		return fmt.Errorf("query log histogram of machine: %w", err)
	}
	defer rows.Close()
	var buckets []log.HistogramBucket
	for rows.Next() {
		var b log.HistogramBucket
		if err := rows.Scan(&b.Timestamp, &b.Severity, &b.Count); err != nil {
			return err
		}
		buckets = append(buckets, b)
	}
	out.IntervalMs = step * 1000
	out.Points, out.Total, out.Levels = log.HistogramPoints(buckets)
	return rows.Err()
}

func (r *machineLogRepository) origins(ctx context.Context, where string, args []any, names map[string]string) ([]machine.LogOrigin, error) {
	errors := log.SeveritiesOf(log.LevelError)
	rows, err := r.client.Query(ctx, fmt.Sprintf(`
		SELECT %s AS source, %s AS origin, count() AS n, countIf(SeverityText IN ('%s'))
		FROM %s
		%s
		GROUP BY source, origin
		ORDER BY n DESC, source, origin
		LIMIT %d`, logSourceExpr, logOriginExpr, strings.Join(errors, "', '"), machine.LogsTable, where, maxLogOrigins), args...)
	if err != nil {
		return nil, fmt.Errorf("query log origins of machine: %w", err)
	}
	defer rows.Close()
	out := []machine.LogOrigin{}
	for rows.Next() {
		var o machine.LogOrigin
		if err := rows.Scan(&o.Source, &o.Origin, &o.Count, &o.Errors); err != nil {
			return nil, err
		}
		o.Origin = originName(o.Source, o.Origin, names)
		// 重建过的同名容器合成一个
		if i := slices.IndexFunc(out, func(x machine.LogOrigin) bool { return x.Source == o.Source && x.Origin == o.Origin }); i >= 0 {
			out[i].Count, out[i].Errors = out[i].Count+o.Count, out[i].Errors+o.Errors
			continue
		}
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b machine.LogOrigin) int { return int(b.Count - a.Count) })
	return out, rows.Err()
}

// containerNames 那台机器上的容器：编号 → 名字
func (r *machineLogRepository) containerNames(ctx context.Context, name string) (map[string]string, error) {
	rows, err := r.client.Query(ctx, `
		SELECT Attributes['container.id'] AS id, argMax(Attributes['container.name'], TimeUnix)`+
		machineSamples(containerNamesSince, metrics.MetricContainerUptime)+`
			  AND ResourceAttributes['net.host.name'] = ?
		GROUP BY id`, machine.HostID(name))
	if err != nil {
		return nil, fmt.Errorf("query container names of machine: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, container string
		if err := rows.Scan(&id, &container); err != nil {
			return nil, err
		}
		out[id] = container
	}
	return out, rows.Err()
}
