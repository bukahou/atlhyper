package scripts

import (
	"sync"
	"time"
)

// readingClock 各台机器的脚本最近一次是什么时候看到的。数据里的时刻是机器的时钟，新不新鲜按主控的时钟看它多久没往前走
type readingClock struct {
	now func() time.Time

	mu   *sync.Mutex
	last map[string]readAt
}

type readAt struct {
	at    time.Time // 数据里的时刻
	size  int       // 那一份里一共几次：隔一阵会带上早先的，时刻没变
	moved time.Time // 它最近一次往前走是什么时候（主控的时钟）
}

func newReadingClock(now func() time.Time) readingClock {
	return readingClock{now: now, mu: &sync.Mutex{}, last: map[string]readAt{}}
}

// advance 又看到了 at 的一份，里面一共 size 次；与上一次是同一份、或更旧的返回假
func (c readingClock) advance(machineID string, at time.Time, size int) bool {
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

// latest 最近一次的时刻；多久没往前走了的 fresh 为假
func (c readingClock) latest(machineID string) (at time.Time, fresh bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.last[machineID]
	return r.at, ok && c.now().Sub(r.moved) <= readingFresh
}

func (c readingClock) forget(machineID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.last, machineID)
}
