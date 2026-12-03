package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 每分钟的刷新结果留在内存里：告警条件按「已刷新到」往回数一段时间里的次数；
// 覆盖不到整段（刚启动、中间断过）或刷新停了时不给；这段时间没出现的照样给 0（服务取库里的）
func TestRecentErrorCount(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	var current []apm.ErrorGroupStat
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: current, ServiceRequests: map[string]int64{}}
	}}
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	fp := Fingerprint(keyTimeout)
	minute := func(i int) {
		s.now = func() time.Time { return t0.Add(time.Duration(i) * time.Minute) }
		s.refreshAll()
	}

	current = []apm.ErrorGroupStat{stat(keyTimeout, 3, t0)}
	minute(0)
	if _, ok, _ := s.RecentErrorCount(ctx, "c1", fp, 5*time.Minute); ok {
		t.Fatalf("刚启动只有一分钟：数不了 5 分钟")
	}
	for i := 1; i <= 5; i++ {
		current = []apm.ErrorGroupStat{stat(keyTimeout, int64(i), t0)}
		minute(i)
	}
	got, ok, err := s.RecentErrorCount(ctx, "c1", fp, 5*time.Minute)
	if err != nil || !ok || got.Count != 1+2+3+4+5 || got.Service != keyTimeout.Service || got.Namespace != "shop" {
		t.Fatalf("最近 5 分钟（不含最早那一分钟）：%+v %v %v", got, ok, err)
	}

	// 这段时间没出现：0，服务取库里的
	current = nil
	for i := 6; i <= 10; i++ {
		minute(i)
	}
	if got, ok, _ := s.RecentErrorCount(ctx, "c1", fp, 5*time.Minute); !ok || got.Count != 0 || got.Service != keyTimeout.Service {
		t.Errorf("没出现时是 0：%+v %v", got, ok)
	}
	if _, ok, _ := s.RecentErrorCount(ctx, "c1", "ffffffffffffffff", 5*time.Minute); ok {
		t.Errorf("没有这一种：不给")
	}

	// 刷新停了（Agent 离线）：不给
	s.now = func() time.Time { return t0.Add(30 * time.Minute) }
	if _, ok, _ := s.RecentErrorCount(ctx, "c1", fp, 5*time.Minute); ok {
		t.Errorf("刷新停了很久：不给")
	}
	// 断了一阵再接上（一次最多补 10 分钟，中间有一段没查）：从接上那一段重新算覆盖
	minute(30)
	if _, ok, _ := s.RecentErrorCount(ctx, "c1", fp, 15*time.Minute); ok {
		t.Errorf("中间断过：覆盖从接上处重算")
	}
	if _, ok, _ := s.RecentErrorCount(ctx, "c1", fp, 5*time.Minute); !ok {
		t.Errorf("补的 10 分钟够数 5 分钟")
	}
	_ = r
	var _ database.ErrorGroupRepository = r
}
