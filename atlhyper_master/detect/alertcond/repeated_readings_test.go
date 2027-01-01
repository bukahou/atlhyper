package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// repeatedSnap 错误率 8% 的服务统计；repeated = 主控收快照时把这一行标成了同一批请求，stale = Agent 标了服务列表这一路沿用
func repeatedSnap(repeated, stale bool) *cluster.ClusterSnapshot {
	snap := snapWith(8)
	snap.OTel.APMServices[0].Repeated = repeated
	if stale {
		snap.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalAPMServices}}
	}
	return snap
}

// runRepeated 条件「错误率 > 5% 持续 5 分钟」，每 10 秒判一次共 15 分钟；第一轮是新读数，之后 snap(i) 给第 i 轮的快照
func runRepeated(t *testing.T, snap func(i int) *cluster.ClusterSnapshot) (firedAt time.Duration, fired bool) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	start := h.clock
	for i := 0; i <= 90; i++ {
		h.snaps.snap = snap(i)
		h.advance(map[bool]time.Duration{true: 0, false: 10 * time.Second}[i == 0])
		if !fired && len(h.sink.kinds()) > 0 && h.sink.kinds()[0] == aiops.TransitionCreated {
			firedAt, fired = h.clock.Sub(start), true
		}
	}
	return firedAt, fired
}

// 同一批失败请求在 15 分钟窗口里被反复读到（只有第一轮是新读数）：不再累计进「持续 5 分钟」，不开事件。
// Agent 标了服务列表这一路沿用时同样不算
func TestRepeatedReadings_NotAccumulated(t *testing.T) {
	for name, stale := range map[string]bool{"同一批请求": false, "服务列表沿用": true} {
		t.Run(name, func(t *testing.T) {
			at, fired := runRepeated(t, func(i int) *cluster.ClusterSnapshot { return repeatedSnap(i > 0 && !stale, i > 0 && stale) })
			t.Logf("开立=%t 于 %s", fired, at)
			if fired {
				t.Errorf("没有新读数的轮次不应累计到触发（%s 开立）", at)
			}
		})
	}
}

// 阳性对照：每轮都有新读数、旧版 Agent（不带最新 span 时间，从不标同一批）：与现在一样满 5 分钟开立
func TestRepeatedReadings_NewReadingsUnchanged(t *testing.T) {
	at, fired := runRepeated(t, func(int) *cluster.ClusterSnapshot { return repeatedSnap(false, false) })
	if !fired || at != 5*time.Minute {
		t.Errorf("每轮都是新读数应在 5 分钟开立：开立=%t 于 %s", fired, at)
	}
}

// 已开立之后读数停在同一批（没有新请求）：不当成回到线内，不进恢复观察；也不断开计时
func TestRepeatedReadings_NoRecoveryWithoutNewEvidence(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = repeatedSnap(false, false)
	h.advance(0)
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("前置条件：应已开立并升级 %v", k)
	}
	healthy := snapWith(1)
	healthy.OTel.APMServices[0].Repeated = true // 窗口里的那一批（没有新请求）读出来已在线内也不算新证据
	h.snaps.snap = healthy
	for range 60 {
		h.advance(10 * time.Second)
	}
	if k := h.sink.kinds(); len(k) != 2 {
		t.Errorf("没有新读数不应进恢复观察：%v", k)
	}
}
