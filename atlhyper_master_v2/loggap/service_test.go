package loggap

import (
	"testing"
	"time"

	"AtlHyper/model_v3/log"
)

// feedServices 从 start 起每 30 秒喂一份快照，持续 d：集群日志一直在推进；每个服务按 every 打一条日志（stopAt 之后不再打）
func feedServices(m *Memory, start time.Time, d time.Duration, every map[string]time.Duration, stopAt map[string]time.Time) time.Time {
	last := map[string]time.Time{}
	now := start
	for ; !now.After(start.Add(d)); now = now.Add(30 * time.Second) {
		var latest []log.ServiceLatest
		for svc, step := range every {
			at := now.Truncate(step)
			if stop, ok := stopAt[svc]; ok && at.After(stop) {
				at = last[svc]
			}
			last[svc] = at
			if now.Sub(at) <= 5*time.Minute { // Agent 只报最近 5 分钟里打过日志的服务
				latest = append(latest, log.ServiceLatest{Service: svc, LatestAt: at})
			}
		}
		m.Observe("cluster-a", now, now)
		m.ObserveServices("cluster-a", latest, now)
	}
	return now
}

func baselineOf(b Baseline, svc string) (ServiceBaseline, bool) {
	for _, s := range b.Services {
		if s.Service == svc {
			return s, true
		}
	}
	return ServiceBaseline{}, false
}

// 每分钟打日志的服务停了：记着它最新一条的时刻，平时最长的空档很短；每 30 分钟打一条的服务平时空档约 30 分钟
func TestObserveServices_GapsPerService(t *testing.T) {
	m := NewGapMemory()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	stop := start.Add(25 * time.Hour)
	now := feedServices(m, start, 25*time.Hour+30*time.Minute,
		map[string]time.Duration{"shop/checkout": time.Minute, "shop/report": 30 * time.Minute},
		map[string]time.Time{"shop/checkout": stop})
	b := m.UsualGap("cluster-a", now)
	co, ok := baselineOf(b, "shop/checkout")
	if !ok || !co.Learned || !co.LastAt.Equal(stop) || co.MaxGap > 2*time.Minute {
		t.Errorf("停了的服务：%+v %v", co, ok)
	}
	rp, ok := baselineOf(b, "shop/report")
	if !ok || !rp.Learned || rp.MaxGap < 29*time.Minute || rp.MaxGap > 31*time.Minute {
		t.Errorf("本来就少的服务：%+v %v", rp, ok)
	}
}

// 刚出现的服务（认识不满 24 小时）不算学满；断开过的从头认识
func TestObserveServices_LearnsPerService(t *testing.T) {
	m := NewGapMemory()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	now := feedServices(m, start, 2*time.Hour, map[string]time.Duration{"shop/new": time.Minute}, nil)
	if sv, ok := baselineOf(m.UsualGap("cluster-a", now), "shop/new"); !ok || sv.Learned {
		t.Errorf("认识 2 小时的服务不算学满：%+v %v", sv, ok)
	}
	later := now.Add(10 * time.Minute) // 断开 10 分钟
	m.Observe("cluster-a", later, later)
	m.ObserveServices("cluster-a", []log.ServiceLatest{{Service: "shop/new", LatestAt: later}}, later)
	if sv, _ := baselineOf(m.UsualGap("cluster-a", later), "shop/new"); sv.MaxGap != 0 {
		t.Errorf("断开期间的推进量不记：%+v", sv)
	}
}
