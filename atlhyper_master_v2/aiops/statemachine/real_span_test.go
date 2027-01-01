package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const realService = "shop/service/checkout@prod"

// withReal 带上真的起止的一份风险
func withReal(rFinal float64, real aiops.RealSpan) *aiops.SubjectRisk {
	r := selfRisk(realService, rFinal)
	r.Real = &real
	return r
}

func minutes(n float64) time.Time { return testEpoch.Add(time.Duration(n * float64(time.Minute))) }

// 真的坏起比风险过线早：事件从真的那一刻算起，要等的两分钟照等；好了从真的好了的那一刻等满，结束也写那一刻
func TestReal_StartAndEnd(t *testing.T) {
	f := newFixture(t)
	f.clock.Set(minutes(3))
	bad := withReal(0.4, aiops.RealSpan{ByMinute: true, From: minutes(0)})
	f.evaluate(bad)
	f.wantKinds()
	f.advance(2*time.Minute, bad)
	created := f.handler.last(t)
	if created.Kind != aiops.TransitionCreated || !created.EpisodeStartedAt.Equal(minutes(0)) || !created.NoticedAt.Equal(minutes(3)) || !created.At.Equal(minutes(5)) {
		t.Fatalf("开：%s 开始 %v 过线 %v 开于 %v", created.Kind, created.EpisodeStartedAt, created.NoticedAt, created.At)
	}
	f.advance(5*time.Minute, bad)
	good := withReal(0, aiops.RealSpan{ByMinute: true, From: minutes(0), To: minutes(8)})
	f.evaluate(good) // 十点一刻才看出好了，真的好在第八分钟
	f.advance(3*time.Minute, good)
	over := f.handler.last(t)
	if over.Kind != aiops.TransitionRecoveryStarted || !over.AnomalyEndedAt().Equal(minutes(8)) || !over.At.Equal(minutes(13)) {
		t.Errorf("好了：%s 结束 %v 写于 %v，应为第 8 分钟、满 5 分钟的第 13 分钟", over.Kind, over.AnomalyEndedAt(), over.At)
	}
}

// 坏得明显、发现得晚的：该等的从真的坏起算，不再加上发现得晚的那一阵；不晚的与以前一样
func TestReal_EscalateFromTheRealStart(t *testing.T) {
	for _, c := range []struct {
		name        string
		seen, after float64 // 第几分钟才看出来；开了之后第几分钟才够格升级（0 = 一开就够格）
		real        aiops.RealSpan
		want        float64
	}{
		{"当场看出来", 0, 0, aiops.RealSpan{ByMinute: true, Sharp: true}, 7},
		{"晚四分钟看出来", 4, 0, aiops.RealSpan{ByMinute: true, Sharp: true}, 8},
		{"晚四分钟看出来，坏得不明显", 4, 0, aiops.RealSpan{ByMinute: true}, 11},
		{"开了十分钟才够格升级", 4, 10, aiops.RealSpan{ByMinute: true, Sharp: true}, 21},
		{"持续变差的，开了再看两分钟", 10, 0, aiops.RealSpan{ByMinute: true, Steady: true}, 14},
		{"不是一分钟一分钟看着的，照旧", 4, 0, aiops.RealSpan{Sharp: true}, 11},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.clock.Set(minutes(c.seen))
			c.real.From = minutes(0)
			f.evaluate(withReal(0.6, c.real))
			for f.state(realService) != aiops.StateIncident && f.clock.Now().Before(minutes(40)) {
				f.clock.Advance(snapshotStep)
				risk := 0.6
				if since := f.clock.Now().Sub(minutes(c.seen + 2)); since >= 0 && since < time.Duration(c.after)*time.Minute {
					risk = 0.4
				}
				f.evaluate(withReal(risk, c.real))
			}
			if got := f.clock.Now().Sub(testEpoch).Minutes(); got < c.want || got > c.want+0.4 {
				t.Errorf("第 %.1f 分钟升级，应为第 %.0f 分钟", got, c.want)
			}
		})
	}
}

// 工作负载这类按 K8s 记的时刻写起止，要等的照旧从风险过线、回落算；复发的开始不早于上一次恢复
func TestReal_ObjectTimesOnlyForWriting(t *testing.T) {
	f := newFixture(t)
	f.clock.Set(minutes(1))
	bad := withReal(0.4, aiops.RealSpan{From: minutes(0)})
	f.evaluate(bad)
	f.advance(2*time.Minute, bad)
	if c := f.handler.last(t); !c.EpisodeStartedAt.Equal(minutes(0)) || !c.At.Equal(minutes(3)) {
		t.Fatalf("开始 %v 开于 %v", c.EpisodeStartedAt, c.At)
	}
	f.advance(time.Minute, bad)
	good := withReal(0, aiops.RealSpan{To: minutes(3.5)})
	f.evaluate(good)
	f.advance(5*time.Minute, good)
	over := f.handler.last(t)
	if over.Kind != aiops.TransitionRecoveryStarted || !over.AnomalyEndedAt().Equal(minutes(3.5)) || over.At.Before(minutes(9)) {
		t.Fatalf("结束 %v 写于 %v", over.AnomalyEndedAt(), over.At)
	}
	again := withReal(0.4, aiops.RealSpan{From: minutes(2)})
	f.advance(2*time.Minute, again)
	f.advance(20*time.Second, again)
	if r := f.handler.last(t); r.Kind != aiops.TransitionRecurred || r.EpisodeStartedAt.Before(over.At) {
		t.Errorf("复发的开始 %v，早于上一次恢复 %v", r.EpisodeStartedAt, over.At)
	}
}
