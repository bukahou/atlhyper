package sustained

import (
	"maps"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

// slow_operation_usual.go 一个接口平时的样子：取哪几个小时、怎么比与整个服务相同（usual.go）。读过的小时按接口留着，
// 过了一个整点只读新用到的那几个，不必把整个集群的统计一直留在内存里

// usualOfOperation 一个接口读过的各小时
type usualOfOperation struct {
	hours map[int64]*hourOf // 整点 → 它那一小时；那一小时没有它的请求为 nil
	calm  episode           // 没在变慢时平时的样子（同 clusterTrack.usual）
}

// usualSpeed 一个接口平时的样子；一次都还没读完时为 nil。在变慢的只用变慢之前的
func (c *clusterTrack) usualSpeed(tr *track, op *slowOperation, e *episode, now time.Time) *usual {
	before, of := now, kindOfService{tr.key, KindLatency, op.name}
	if e == nil {
		e = &op.calm
	} else {
		before = e.since
	}
	slot := now.Unix() / 900
	if e.usual != nil && e.usualFor == slot {
		return e.usual
	}
	waiting := false
	u := usualFrom(func(h time.Time) (*hourOf, bool) {
		if waiting {
			return nil, false
		}
		one, known, wait := c.operationHour(tr.key, op, h, now)
		waiting = wait
		return one, known
	}, now, before, c.bad[of]...)
	if waiting { // 又过了一刻钟、新的几个小时还没读完：先用着上一次算的
		return e.usual
	}
	oldest := now.Add(-(CompareDays*24 + 3) * time.Hour).Unix()
	maps.DeleteFunc(op.hours, func(h int64, _ *hourOf) bool { return h < oldest })
	e.usual, e.usualFor = u, slot
	return u
}

// operationHour 一个接口的一个整点小时；known 为假 = 这个小时没有存着，waiting = 这一份快照的读数用完了，下一份再问
func (c *clusterTrack) operationHour(key string, op *slowOperation, hour, now time.Time) (one *hourOf, known, waiting bool) {
	if one, known = op.hours[hour.Unix()]; known {
		return one, true, false
	}
	rows, known, waiting := c.hours.operationsAt(hour, key, now, &c.hours.operations.ownLeft)
	if !known {
		return nil, false, waiting
	}
	for i := range rows {
		if row := &rows[i]; row.Operation == op.name {
			one = hourOfOperation(row)
		}
	}
	if op.hours == nil {
		op.hours = map[int64]*hourOf{}
	}
	op.hours[hour.Unix()] = one
	return one, true, false
}

func hourOfOperation(row *apm.HourOperation) *hourOf {
	one := &hourOf{at: row.Hour, stats: row.RequestStats}
	var c apm.LatencyCounts
	if err := c.Add(row.Latency, row.MinNs, row.MaxNs); err == nil {
		one.p95, one.p99 = c.QuantileMs(0.95), c.QuantileMs(0.99)
	}
	return one
}

// resumeOperation 重启前说的（或认下的）只是一个接口慢：放回那个接口上。重新读到它现在的快慢之前，只说得出是哪个接口
func (t *track) resumeOperation(was *aiops.WorseOperation, e *episode) {
	name := was.Name
	e.last.usual = aiops.WorseThanUsual{OnlyOperation: true, Operation: was}
	if t.slow == nil {
		t.slow = map[string]*slowOperation{}
	}
	op := t.slow[name]
	if op == nil {
		op = &slowOperation{name: name, lately: e.since, at: e.since}
		t.slow[op.name] = op
	}
	e.put(&op.episode)
}
