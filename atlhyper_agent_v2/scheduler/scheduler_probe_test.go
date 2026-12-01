package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
)

type fakeProbeService struct {
	refreshed, probed, closed atomic.Int32
}

func (f *fakeProbeService) RefreshTargets(context.Context)      { f.refreshed.Add(1) }
func (f *fakeProbeService) ProbeDue(context.Context, time.Time) { f.probed.Add(1) }
func (f *fakeProbeService) Close(context.Context) error         { f.closed.Add(1); return nil }

// 接上探测时：启动即读一次目标、打一轮；停止时关掉导出连接
func TestScheduler_ProbeLoop(t *testing.T) {
	s := newTestScheduler(&mock.SnapshotService{}, &mock.CommandService{}, &mock.MasterGateway{})
	s.config.ProbeInterval, s.config.ProbeConfigInterval = 10*time.Millisecond, 25*time.Millisecond
	probes := &fakeProbeService{}
	s.SetProbeService(probes)
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for probes.probed.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if probes.refreshed.Load() < 1 || probes.probed.Load() < 3 || probes.closed.Load() != 1 {
		t.Errorf("读目标 %d 次、探测 %d 轮、关闭 %d 次", probes.refreshed.Load(), probes.probed.Load(), probes.closed.Load())
	}
}

// 没接探测时不起这个循环（ProbeInterval 为 0 也不会建 ticker）
func TestScheduler_NoProbe(t *testing.T) {
	s := newTestScheduler(&mock.SnapshotService{}, &mock.CommandService{}, &mock.MasterGateway{})
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
}
