package middlewarehealth

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/middleware"
)

func f(v float64) *float64 { return &v }
func n(v int64) *int64     { return &v }

func judged(i middleware.Instance, storage *middleware.TiDBStorage) string {
	if i.Pod, i.State = "cache-0", firstOf(i.State, middleware.StateOK); i.Redis != nil && i.Redis.Primary == nil {
		i.Redis.Primary = new(bool)
	}
	got := Judge(&middleware.System{Instances: []middleware.Instance{i}, Storage: storage})
	var out []string
	for _, one := range got.Findings {
		out = append(out, fmt.Sprintf("%s:%s", one.Tone, one.Code))
	}
	return fmt.Sprintf("%s:%s %s", got.Status.Tone, got.Status.Code, strings.Join(out, " "))
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func redis(r middleware.RedisReading, used float64) middleware.Instance {
	r.MaxMemoryBytes, r.MaxConnections = f(100), f(100)
	return middleware.Instance{MemoryBytes: f(used), Connections: f(10), Redis: &r}
}

func TestJudge(t *testing.T) {
	connections := func(used float64) middleware.Instance {
		i := redis(middleware.RedisReading{}, 1)
		i.Connections = f(used)
		return i
	}
	evicting := func(now, usual float64, hours int) middleware.Instance {
		return redis(middleware.RedisReading{EvictionPolicy: "allkeys-lru", EvictedPerMinute: f(now), EvictedUsual: &middleware.Usual{PerMinute: usual, Hours: hours}}, 99)
	}
	replica := func(r middleware.Replication) middleware.Instance {
		return redis(middleware.RedisReading{Replication: &r}, 1)
	}
	full := func(policy string, used float64) middleware.Instance {
		return redis(middleware.RedisReading{EvictionPolicy: policy}, used)
	}
	noLimit := full("noeviction", 99)
	noLimit.Redis.MaxMemoryBytes = f(0)
	database := func(used float64, rep *middleware.Replication) middleware.Instance {
		return middleware.Instance{Pod: "p", Role: middleware.RolePostgreSQL, State: middleware.StateOK, Connections: f(used), Database: &middleware.DatabaseReading{MaxConnections: f(100), Replication: rep}}
	}
	account := func(state string) middleware.Instance {
		return middleware.Instance{Pod: "p", Role: middleware.RolePostgreSQL, State: state}
	}
	worked := account(middleware.StateAccountRejected)
	worked.LastSeenAt = new(time.Time)
	behind := func(lag, lasted int64) middleware.Instance {
		return database(1, &middleware.Replication{LinkUp: true, LagSeconds: n(lag), BehindFor: n(lasted)})
	}
	for name, c := range map[string]struct {
		one     middleware.Instance
		storage *middleware.TiDBStorage
		want    string
	}{
		"数据库的连接占 79%":   {database(79, nil), nil, "ok:ok "},
		"数据库的连接占 96%":   {database(96, nil), nil, "crit:connections_full crit:connections_full"},
		"数据库说连接满了":      {account(middleware.StateFull), nil, "crit:connections_full crit:connections_full"},
		"数据库的复制断了":      {database(1, &middleware.Replication{}), nil, "crit:link_down crit:link_down"},
		"账号不对不是连不上":     {account(middleware.StateAccountRejected), nil, "unknown:account_rejected "},
		"原来收得到的账号不对了":   {worked, nil, "warn:account_stopped warn:account_stopped"},
		"落后很多、不到十分钟":    {behind(5000, 599), nil, "ok:ok "},
		"落后了十分钟":        {behind(60, 600), nil, "warn:behind warn:behind"},
		"落后不多":          {database(1, &middleware.Replication{LinkUp: true, LagSeconds: n(59)}), nil, "ok:ok "},
		"不会淘汰，占 79%":    {full("noeviction", 79), nil, "ok:ok "},
		"不会淘汰，占 80%":    {full("noeviction", 80), nil, "warn:memory_full warn:memory_full"},
		"不会淘汰，占 95%":    {full("noeviction", 95), nil, "crit:memory_full crit:memory_full"},
		"会淘汰的占得满不算事":    {full("allkeys-lru", 99), nil, "ok:ok "},
		"没有问到淘汰策略":      {full("", 99), nil, "ok:ok "},
		"没有设上限":         {noLimit, nil, "ok:ok "},
		"淘汰得比平时多很多":     {evicting(300, 100, 100), nil, "warn:evicting warn:evicting"},
		"淘汰得不到平时的三倍":    {evicting(299, 100, 100), nil, "ok:ok "},
		"平时一个都不淘汰，这点不算": {evicting(99, 0, 100), nil, "ok:ok "},
		"看过的不到一天，不判":    {evicting(9000, 0, 23), nil, "ok:ok "},
		"连接占 80%":       {connections(80), nil, "warn:connections_full warn:connections_full"},
		"连接占 95%":       {connections(95), nil, "crit:connections_full crit:connections_full"},
		"拒绝过连接":         {redis(middleware.RedisReading{RejectedConnections: f(1)}, 1), nil, "warn:connections_rejected warn:connections_rejected"},
		"与主之间断了":        {replica(middleware.Replication{LagBytes: n(1 << 40)}), nil, "crit:link_down crit:link_down"},
		"落后 64 MiB":     {replica(middleware.Replication{LinkUp: true, LagBytes: n(64 << 20)}), nil, "warn:lagging warn:lagging"},
		"落后一点":          {replica(middleware.Replication{LinkUp: true, LagBytes: n(1 << 20), SilentSeconds: n(9)}), nil, "ok:ok "},
		"半分钟没有收到主的话":    {replica(middleware.Replication{LinkUp: true, SilentSeconds: n(30)}), nil, "warn:lagging warn:lagging"},
		"原来连得上，现在连不上":   {middleware.Instance{State: middleware.StateUnreachable, LastSeenAt: new(time.Time)}, nil, "warn:unreachable warn:unreachable"},
		"从来没有连上过":       {middleware.Instance{State: middleware.StateUnreachable}, nil, "unknown:unreachable "},
		"要密码不算事":        {middleware.Instance{State: middleware.StateNeedsPassword}, nil, "unknown:needs_password "},
		"存储节点没了，要紧的在前":  {connections(80), &middleware.TiDBStorage{StoresDown: 1, RegionsMissingPeer: 9}, "crit:stores_down crit:stores_down warn:connections_full warn:replicas_missing"},
		"存储节点十分钟没有声音":   {full("", 1), &middleware.TiDBStorage{StoresUnhealthy: 1, StoresLowSpace: 1}, "warn:stores_disconnected warn:stores_disconnected warn:low_space"},
	} {
		if got := judged(c.one, c.storage); got != c.want {
			t.Errorf("%s：%q，要 %q", name, got, c.want)
		}
	}
}
