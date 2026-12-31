package diskhealth

import (
	"context"
	"time"

	"AtlHyper/common/logger"
)

func disks() realDisks { return realDisks{log: logger.Module("DiskHealth").Slog()} }

// Run 外面的机器上：读一遍，写下来，退出。由 systemd 的定时器每小时起一次
func Run() error { return newRound(OnMachine, disks()).once(time.Now()) }

// KeepOnNode 集群的节点上：每小时读一遍，直到叫停
func KeepOnNode(ctx context.Context) error {
	ticker := time.NewTicker(Every)
	defer ticker.Stop()
	r := newRound(OnNode, disks())
	for {
		if err := r.once(time.Now()); err != nil {
			return err // 写不下去的，由 kubelet 重起，看得见
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
