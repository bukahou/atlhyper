package aiops

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/wording"
)

func TestTroubleOf(t *testing.T) {
	number := func(unit UsualUnit, now float64) *IncidentProblem {
		return &IncidentProblem{Signal: SignalAPMErrors, Level: &SignalLevel{Unit: unit, Now: now}}
	}
	crash := func(reason string) *Happened {
		return &Happened{Problem: &IncidentProblem{Signal: SignalContainerCrash, Reason: reason}}
	}
	killed := crash("CrashLoopBackOff")
	killed.MemoryKill = &MemoryKill{Container: "app", Limit: "512Mi", Looping: true}
	slowKilled := &Happened{Problem: number(UsualMs, 900), MemoryKill: killed.MemoryKill}
	for _, c := range []struct {
		name string
		h    *Happened
		want Trouble
		own  bool
	}{
		{"没就绪", crash("NotReady"), TroubleDown, false},
		{"副本断了", &Happened{Problem: &IncidentProblem{Signal: SignalWorkloadUnavailable, Reason: "100"}, Serving: &WorkloadReplicas{Desired: 2}}, TroubleDown, false},
		{"一个 Pod 都没有", &Happened{Problem: &IncidentProblem{Signal: SignalWorkloadUnavailable, NoPods: &NoPods{Desired: 2}}}, TroubleDown, false},
		{"起来就退出，看不出为什么", crash("CrashLoopBackOff"), TroubleCrashing, false},
		{"起来就退出，每次都是内存到了上限", killed, TroubleMemoryKilled, true},
		{"变慢的服务里有一个被终止过：说的是变慢", slowKilled, TroubleSlow, false},
		{"内存到了上限", &Happened{Problem: crash(ReasonOOMKilled).Problem, MemoryKill: &MemoryKill{Container: "app"}}, TroubleMemoryKilled, true},
		{"拉不到镜像", crash("ImagePullBackOff"), TroubleImage, true},
		{"配置有误", crash("CreateContainerConfigError"), TroubleCannotStart, true},
		{"存储卷挂不上", &Happened{Problem: &IncidentProblem{Signal: SignalK8sEvent, Reason: "FailedMount"}}, TroubleCannotStart, true},
		{"发布卡在拉镜像", &Happened{Problem: &IncidentProblem{Signal: SignalRolloutStuck, Rollout: &StuckRollout{Reason: RolloutImagePull}}}, TroubleImage, true},
		{"请求失败", &Happened{Problem: number(UsualPercent, 30)}, TroubleFailing, false},
		{"变慢", &Happened{Problem: number(UsualP99Ms, 900)}, TroubleSlow, false},
		{"没有请求", &Happened{Problem: number(UsualPerMinute, 0)}, TroubleFewer, false},
		{"从外面打不开", &Happened{Detector: &DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com"}}, TroubleUnreachable, false},
		{"告警条件", &Happened{Condition: &ConditionTrigger{Name: "x"}}, TroubleOther, false},
		{"不知道", nil, "", false},
	} {
		if got := TroubleOf(c.h); got != c.want || got.OwnReason() != c.own {
			t.Errorf("%s：得 %q（自己说得清 %v），该 %q（%v）", c.name, got, got.OwnReason(), c.want, c.own)
		}
	}
}

func TestAlikeTroubles(t *testing.T) {
	for _, c := range []struct {
		name string
		list []Trouble
		want bool
	}{
		{"都没就绪", []Trouble{TroubleDown, TroubleDown, TroubleDown}, true},
		{"没就绪，它们的入口打不开", []Trouble{TroubleDown, TroubleUnreachable, TroubleDown}, true},
		{"都打不开", []Trouble{TroubleUnreachable, TroubleUnreachable}, true},
		{"有一个不知道", []Trouble{TroubleDown, "", TroubleDown}, true},
		{"一个没就绪、一个内存超限", []Trouble{TroubleDown, TroubleMemoryKilled}, false},
		{"一个变慢、一个报错", []Trouble{TroubleSlow, TroubleFailing}, false},
		{"都是说不清是哪一类的", []Trouble{TroubleOther, TroubleOther}, false},
	} {
		if got := AlikeTroubles(c.list); got != c.want {
			t.Errorf("%s：得 %v", c.name, got)
		}
	}
}

// 每一类毛病三种语言都有说法
func TestTroubles_Words(t *testing.T) {
	for _, lang := range wording.Languages() {
		words := wording.Of(lang).OneCause.Trouble
		for _, trouble := range append([]Trouble{""}, Troubles...) {
			if words[string(trouble)] == "" {
				t.Errorf("%s 没有 %q 的说法", lang, trouble)
			}
		}
		if len(words) != len(Troubles)+1 {
			t.Errorf("%s 多了：%v", lang, words)
		}
	}
}
