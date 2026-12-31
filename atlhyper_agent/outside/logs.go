package outside

import (
	"context"
	"os/exec"
	"time"

	"AtlHyper/atlhyper_agent/nodemetrics"
	"AtlHyper/model_v3/machine"
)

// lookAtLogs 系统日志现在读不读得了
func (a *Agent) lookAtLogs(ctx context.Context) {
	switch {
	case a.plan.Logs == machine.LogsOff, a.journal == machine.ReadOK:
	case a.system.ownOnly:
		a.journal = machine.ReadUnsupported
	default:
		a.journal = lookAtJournal(ctx)
	}
}

// timers systemd 的定时器读不读得了；还没有问到的为空
func (a *Agent) timers() machine.ReadState {
	if a.system.ownOnly {
		return machine.ReadUnsupported
	}
	switch nodemetrics.Timers() {
	case nodemetrics.TimersReadOK:
		return machine.ReadOK
	case nodemetrics.TimersUnreadable:
		return machine.ReadDenied
	}
	return ""
}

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
