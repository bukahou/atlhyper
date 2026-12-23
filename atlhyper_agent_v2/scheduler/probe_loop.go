// probe_loop.go 外部探测的循环。

package scheduler

import (
	"context"
	"time"
)

// runProbeLoop 外部探测：每 ProbeConfigInterval 重读目标，每 ProbeInterval 打到时间的域名。
// 一轮探测受调度器的取消约束，不另起 context
// probeRefreshTimeout 刷新探测目标（读路由、向 Master 拉配置）一次的上限
const probeRefreshTimeout = 30 * time.Second

// refreshProbeTargets 刷新探测目标，受调度器取消与 probeRefreshTimeout 约束：卡住的请求不会让探测循环停在这里
func (s *Scheduler) refreshProbeTargets() {
	ctx, cancel := context.WithTimeout(s.ctx, probeRefreshTimeout)
	defer cancel()
	s.probeSvc.RefreshTargets(ctx)
}

func (s *Scheduler) runProbeLoop() {
	defer s.wg.Done()

	probeTicker := time.NewTicker(s.config.ProbeInterval)
	defer probeTicker.Stop()
	configTicker := time.NewTicker(s.config.ProbeConfigInterval)
	defer configTicker.Stop()

	s.refreshProbeTargets()
	s.probeSvc.ProbeDue(s.ctx, time.Now())
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-configTicker.C:
			s.refreshProbeTargets()
		case now := <-probeTicker.C:
			s.probeSvc.ProbeDue(s.ctx, now)
		}
	}
}
