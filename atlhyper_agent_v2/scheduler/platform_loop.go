// platform_loop.go 集群底层检查的循环。

package scheduler

import "time"

// platformFirstWait 还没有第一份快照（不知道查谁）时，隔多久再看一次
const platformFirstWait = 2 * time.Second

// runPlatformLoop 集群底层的检查：每 PlatformCheckInterval 一轮，一轮没查完不叠下一轮。
// 与快照采集各走各的：查得慢不拖住快照，结果由下一份快照带走
func (s *Scheduler) runPlatformLoop() {
	defer s.wg.Done()
	for {
		begin := time.Now()
		s.platformSvc.CheckOnce(s.ctx)
		wait := max(s.config.PlatformCheckInterval-time.Since(begin), 0)
		if s.platformSvc.Latest().CheckedAt.IsZero() {
			wait = min(wait, platformFirstWait)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
