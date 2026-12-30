// machine_loop.go 不在 K8s 里的机器送到 Master 的数据：取来交给自己的采集器，再回一声。

package scheduler

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/service"
)

const (
	// machineReadyInterval 采集器没有收的地方（没装遥测、正在重启）时，隔多久再看
	machineReadyInterval = 10 * time.Second
	// machineUnsupportedInterval Master 是旧版时，隔多久再问：它升级之后最多晚这么久接上
	machineUnsupportedInterval = 5 * time.Minute
)

// SetMachineIntake 接上不在 K8s 里的机器（须在 Start 之前调用）
func (s *Scheduler) SetMachineIntake(gw gateway.MachineBatchGateway, svc service.MachineIntakeService) {
	s.machineGw, s.machineSvc = gw, svc
}

// runMachineLoop 一直挂着等：有就取来交出去，马上再取
func (s *Scheduler) runMachineLoop() {
	defer s.wg.Done()
	retry := newPollRetry(s.config.CommandPollInterval)
	for s.ctx.Err() == nil {
		if !s.machineSvc.Ready(s.ctx) {
			s.pause(machineReadyInterval)
			continue
		}
		took, err := s.takeMachineBatches()
		switch {
		case errors.Is(err, gateway.ErrMachinesUnsupported):
			s.pause(machineUnsupportedInterval)
		case took:
			retry.reset()
		default:
			retry.wait(s.ctx, "machines", err)
		}
	}
}

// takeMachineBatches 取一次、交出去、回一声。回执没送到不要紧：机器会再送一遍，那时认得出是收下过的
func (s *Scheduler) takeMachineBatches() (took bool, err error) {
	pollCtx, cancel := context.WithTimeout(s.ctx, s.config.CommandPollTimeout)
	defer cancel()
	batches, err := s.machineGw.TakeMachineBatches(pollCtx)
	if err != nil || len(batches) == 0 {
		return false, err
	}
	receipts := s.machineSvc.Forward(s.ctx, batches)
	settleCtx, cancelSettle := context.WithTimeout(s.ctx, durationOr(s.config.CommandReportTimeout, defaultCommandReportTimeout))
	defer cancelSettle()
	return true, s.machineGw.SettleMachineBatches(settleCtx, receipts)
}

func (s *Scheduler) pause(d time.Duration) {
	select {
	case <-s.ctx.Done():
	case <-time.After(d):
	}
}
