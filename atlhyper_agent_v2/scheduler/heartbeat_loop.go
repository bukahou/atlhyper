// heartbeat_loop.go 心跳循环。

package scheduler

import (
	"context"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
)

// =============================================================================
// 心跳循环
// =============================================================================

// runHeartbeatLoop 心跳循环
//
// 定时向 Master 发送心跳，让 Master 知道 Agent 存活
func (s *Scheduler) runHeartbeatLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(s.config.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(s.ctx, s.config.HeartbeatTimeout)
			if err := s.masterGw.Heartbeat(ctx); err != nil && !gateway.IsProtocolRejection(err) {
				log.Warn(masterFailureMessage("心跳发送失败", err), "err", err)
			}
			cancel()
		}
	}
}
