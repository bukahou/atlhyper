package middleware

import (
	"time"

	"AtlHyper/model_v3/middleware"
)

// total 分成几条的加起来；一条都没有是 nil
func (v values) total(metric string, of func(metric, label string) *float64) (out *float64) {
	for _, s := range v.samples {
		if s.Metric != metric {
			continue
		}
		if n := of(metric, s.Label); n != nil {
			sum := *n
			if out != nil {
				sum += *out
			}
			out = &sum
		}
	}
	return out
}

func (v values) perSecond(metric, label string) *float64 { return v.per(time.Second, metric, label) }

func (v values) grownBy(metric, label string) *float64 {
	if s := v.grown(metric, label); s != nil {
		return &s.Grown
	}
	return nil
}

// readDatabase PostgreSQL 的数一个库一条，合起来；最多接几个连接、缓冲池多大、复制怎样是登录进去问的
func (one *found) readDatabase(v values) {
	r := middleware.DatabaseReading{}
	if one.Role == middleware.RolePostgreSQL {
		one.Connections = v.total(middleware.MetricPostgresBackends, v.last)
		r.SizeBytes = v.total(middleware.MetricPostgresSize, v.last)
		r.CommitsPerSecond, r.RollbacksPerSecond = v.total(middleware.MetricPostgresCommits, v.perSecond), v.total(middleware.MetricPostgresRollbacks, v.perSecond)
		r.Deadlocks = v.total(middleware.MetricPostgresDeadlocks, v.grownBy)
		hit, read := v.total(middleware.MetricPostgresBlocksHit, v.grownBy), v.total(middleware.MetricPostgresBlocksRead, v.grownBy)
		if hit != nil && read != nil && *hit+*read > 0 {
			pct := 100 * *hit / (*hit + *read)
			r.HitPct = &pct
		}
	} else {
		one.Connections = v.last(middleware.MetricMySQLThreads, middleware.ThreadsConnected)
		r.QueriesPerSecond, r.SlowPerMinute = v.perSecond(middleware.MetricMySQLQueries, ""), v.per(time.Minute, middleware.MetricMySQLSlow, "")
		r.BufferUsedBytes = v.total(middleware.MetricMySQLBufferUsed, v.last)
		if s := latest(v.samples, middleware.MetricMySQLUptime, ""); s != nil && v.last(s.Metric, "") != nil {
			at := s.At.Add(-time.Duration(s.Last) * time.Second)
			one.StartedAt = &at
		}
	}
	if a := one.said; a != nil && a.State == middleware.StateOK {
		one.Version, r.Primary, r.Replication = a.Version, a.Primary, a.Replication
		if a.StartedAt != nil {
			one.StartedAt = a.StartedAt
		}
		if a.MaxConnections > 0 {
			most := float64(a.MaxConnections)
			r.MaxConnections = &most
		}
		if a.BufferBytes > 0 {
			pool := float64(a.BufferBytes)
			r.BufferBytes = &pool
		}
	}
	if r != (middleware.DatabaseReading{}) {
		one.Database = &r
	}
}
