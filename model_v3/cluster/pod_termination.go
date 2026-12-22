package cluster

import "time"

// LastTerminatedAt 容器上一次结束的时刻（lastState.terminated.finishedAt）；没有或写法不对时 ok 为 false
func (c *PodContainerDetail) LastTerminatedAt() (time.Time, bool) {
	if c.LastTerminationTime == "" {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, c.LastTerminationTime)
	if err != nil {
		return time.Time{}, false
	}
	return at, true
}

// LastTerminationWithin 上一次结束（有原因、结束时刻已知）是否落在 [from, to] 里。
// 上一次结束的原因会一直留在容器状态里，直到下一次结束才换掉：要把它当成某段时间里发生的事（如这次异常的原因），
// 先用它核对时刻；时刻不知道时不算
func (c *PodContainerDetail) LastTerminationWithin(from, to time.Time) bool {
	if c.LastTerminationReason == "" {
		return false
	}
	at, ok := c.LastTerminatedAt()
	return ok && !at.Before(from) && !at.After(to)
}

// RecentRestart 累计重启过、且不知道上一次重启早于 cutoff 的 Pod 才算近期重启过（上一次结束的原因与累计次数会一直留在容器状态里）。
// at 为重启过的容器里上一次结束最晚的时刻；有容器时刻不知道（或没有容器明细）时排除不了，照旧算、at 为零值
func (p *Pod) RecentRestart(cutoff time.Time) (at time.Time, ok bool) {
	if p.Status.Restarts <= 0 {
		return time.Time{}, false
	}
	known, unknown := false, false
	for i := range p.Containers {
		c := &p.Containers[i]
		if c.RestartCount <= 0 {
			continue
		}
		t, ok := c.LastTerminatedAt()
		if !ok {
			unknown = true
			continue
		}
		known = true
		if t.After(at) {
			at = t
		}
	}
	switch {
	case known && !at.Before(cutoff):
		return at, true
	case unknown || !known:
		return time.Time{}, true
	}
	return time.Time{}, false
}
