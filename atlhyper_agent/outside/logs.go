package outside

import (
	"context"
	"os/exec"
	"time"

	"AtlHyper/model_v3/machine"
)

// lookAtJournal 系统日志读不读得了：真的读一条试试
func lookAtJournal(ctx context.Context) machine.ReadState {
	if _, err := exec.LookPath("journalctl"); err != nil {
		return machine.ReadMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "journalctl", "--quiet", "--lines=1").Run() != nil {
		return machine.ReadDenied
	}
	return machine.ReadOK
}
