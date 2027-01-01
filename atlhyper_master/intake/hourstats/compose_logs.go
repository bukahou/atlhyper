// compose_logs.go 由各小时合出日志的柱图与旁边的分布。条数都是准确的。

package hourstats

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// histogramOf 柱图、各级别条数，与同一段时间、同样筛选条件下按服务、命名空间、环境的条数
func histogramOf(g *gathered, step int64, p command.QueryLogsParams) *logmodel.HistogramResult {
	type cell struct {
		bucket   int64
		severity string
	}
	type serviceEnv struct{ service, env string }
	type nsEnv struct{ ns, env string }
	cells, services, namespaces := map[cell]int64{}, map[serviceEnv]int64{}, map[nsEnv]int64{}
	var containers int64 // 只要应用日志时，没算进来的容器日志（没有服务名的）
	for _, h := range g.logs {
		for i := range h.Levels {
			l := &h.Levels[i]
			if !wantLog(p, l) {
				continue
			}
			if p.Kind == command.LogKindApp && l.Service == "" {
				containers += l.Count
				continue
			}
			if p.Kind == command.LogKindContainer && l.Service != "" {
				continue
			}
			cells[cell{bucketOf(l.Hour, step), l.Severity}] += l.Count
			services[serviceEnv{l.Service, l.Environment}] += l.Count
			namespaces[nsEnv{l.Namespace, l.Environment}] += l.Count
		}
	}
	out := &logmodel.HistogramResult{IntervalMs: step * 1000, Buckets: make([]logmodel.HistogramBucket, 0, len(cells)), Services: make([]logmodel.ServiceEnvCount, 0, len(services))}
	if p.Kind == command.LogKindApp {
		out.ContainerLogs = &containers
	}
	for c, n := range cells {
		out.Buckets = append(out.Buckets, logmodel.HistogramBucket{Timestamp: time.Unix(c.bucket, 0).UTC(), Severity: c.severity, Count: n})
	}
	slices.SortFunc(out.Buckets, func(a, b logmodel.HistogramBucket) int {
		return cmp.Or(a.Timestamp.Compare(b.Timestamp), strings.Compare(a.Severity, b.Severity))
	})
	out.Points, out.Total, out.Levels = logmodel.HistogramPoints(out.Buckets)
	for s, n := range services {
		out.Services = append(out.Services, logmodel.ServiceEnvCount{Service: s.service, Environment: s.env, Count: n})
	}
	slices.SortFunc(out.Services, func(a, b logmodel.ServiceEnvCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Service, b.Service), strings.Compare(a.Environment, b.Environment))
	})
	out.Services = out.Services[:min(len(out.Services), logmodel.MaxHistogramServices)]
	rows := make([]logmodel.NamespaceEnvCount, 0, len(namespaces))
	for k, n := range namespaces {
		rows = append(rows, logmodel.NamespaceEnvCount{Namespace: k.ns, Environment: k.env, Count: n})
	}
	slices.SortFunc(rows, func(a, b logmodel.NamespaceEnvCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Environment, b.Environment))
	})
	out.Namespaces, out.Environments = logmodel.FoldNamespaceEnvRows(rows[:min(len(rows), logmodel.MaxHistogramNsEnvRows)])
	return out
}

// wantLog 这一行在不在筛选条件里（与 Agent 现查时的 WHERE 同一个意思）
func wantLog(p command.QueryLogsParams, l *logmodel.HourLogs) bool {
	switch {
	case p.Service != "" && l.Service != p.Service,
		p.Namespace != "" && l.Namespace != p.Namespace,
		p.Env != nil && l.Environment != *p.Env,
		slices.Contains(p.HiddenNamespaces, l.Namespace):
		return false
	case p.Level == "":
		return true
	case strings.EqualFold(p.Level, logmodel.LevelOther):
		return !slices.Contains(logmodel.ClassifiedSeverities(), l.Severity)
	}
	return slices.Contains(logmodel.SeveritiesOf(p.Level), l.Severity)
}
