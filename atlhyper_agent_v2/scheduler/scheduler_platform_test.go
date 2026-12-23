package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/cluster"
)

// slowPlatformCheck 一轮要 takes；第 readyAt 轮起才查得成
type slowPlatformCheck struct {
	takes           time.Duration
	readyAt         int32
	rounds, running atomic.Int32
	overlapped      atomic.Bool
}

func (f *slowPlatformCheck) UpdateTargets(*cluster.ClusterSnapshot) {}

func (f *slowPlatformCheck) CheckOnce(ctx context.Context) {
	if f.running.Add(1) > 1 {
		f.overlapped.Store(true)
	}
	defer f.running.Add(-1)
	f.rounds.Add(1)
	select {
	case <-ctx.Done():
	case <-time.After(f.takes):
	}
}

func (f *slowPlatformCheck) Latest() *cluster.PlatformChecks {
	if f.rounds.Load() < f.readyAt {
		return &cluster.PlatformChecks{}
	}
	return &cluster.PlatformChecks{CheckedAt: time.Now()}
}

func startPlatform(t *testing.T, check *slowPlatformCheck) *Scheduler {
	t.Helper()
	s := newTestScheduler(&mock.SnapshotService{}, &mock.CommandService{}, &mock.MasterGateway{})
	s.config.PlatformCheckInterval = 30 * time.Second
	s.SetPlatformCheckService(check)
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

// 每 30 秒一轮（查用掉的时间算在里面）；还不知道查谁时隔 2 秒就再看
func TestScheduler_PlatformLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		check := &slowPlatformCheck{takes: time.Second, readyAt: 3}
		s := startPlatform(t, check)
		time.Sleep(6500 * time.Millisecond) // 第 0、2、4 秒各看一次，第三次查成
		if got := check.rounds.Load(); got != 3 {
			t.Errorf("前 6.5 秒查了 %d 轮", got)
		}
		time.Sleep(60 * time.Second) // 之后第 34、64 秒各一轮
		if got := check.rounds.Load(); got != 5 {
			t.Errorf("再过一分钟共 %d 轮", got)
		}
		if err := s.Stop(); err != nil {
			t.Fatal(err)
		}
	})
}

// 一轮查得比间隔还久：不叠着查；停机时正在查的那一轮马上收住
func TestScheduler_PlatformLoopNeverOverlapsAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		check := &slowPlatformCheck{takes: 45 * time.Second}
		s := startPlatform(t, check)
		time.Sleep(100 * time.Second)
		if got := check.rounds.Load(); got != 3 || check.overlapped.Load() {
			t.Errorf("100 秒里 %d 轮，叠着查 %v", got, check.overlapped.Load())
		}
		begin := time.Now()
		if err := s.Stop(); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(begin); took > time.Second {
			t.Errorf("停机等了 %v", took)
		}
	})
}
