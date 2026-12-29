package items

import (
	"sync"
	"time"
)

// Clock 各台机器的一类东西最近一次是什么时候看到的。数据里的时刻是机器的时钟，新不新鲜按主控的时钟看它多久没往前走
type Clock struct {
	now   func() time.Time
	fresh time.Duration

	mu   *sync.Mutex
	last map[string]readAt
}

type readAt struct {
	at    time.Time // 数据里的时刻
	size  int       // 那一份有多大
	moved time.Time // 它最近一次往前走是什么时候（主控的时钟）
}

// NewClock 多久没往前走就不算新鲜了
func NewClock(now func() time.Time, fresh time.Duration) Clock {
	return Clock{now: now, fresh: fresh, mu: &sync.Mutex{}, last: map[string]readAt{}}
}

// Advance 又看到了 at 的一份；与上一次是同一份、或更旧的返回假。时刻没变、多了东西（size 变大）的算新的一份
func (c Clock) Advance(machineID string, at time.Time, size int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	last := c.last[machineID]
	switch {
	case at.After(last.at):
		c.last[machineID] = readAt{at: at, size: size, moved: c.now()}
	case at.Equal(last.at) && size > last.size:
		last.size = size
		c.last[machineID] = last
	default:
		return false
	}
	return true
}

// Latest 最近一次的时刻；太久没往前走了的 fresh 为假
func (c Clock) Latest(machineID string) (at time.Time, fresh bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.last[machineID]
	return r.at, ok && c.now().Sub(r.moved) <= c.fresh
}

// Forget 吊销了的机器
func (c Clock) Forget(machineID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.last, machineID)
}
