package source

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
)

type fakeClocks clockdiff.Diff

func (f fakeClocks) Current(string) (clockdiff.Diff, bool) { return clockdiff.Diff(f), true }

type oneAlert struct{ row *database.NotifyAlert }

func (o oneAlert) Get(context.Context, string) (*database.NotifyAlert, error) { return o.row, nil }

func TestDataNoteSource_Clock(t *testing.T) {
	ago := func(m float64) time.Time { return sourceNow.Add(-time.Duration(m * float64(time.Minute))) }
	diff := func(behind time.Duration, since float64) fakeClocks {
		return fakeClocks{Behind: behind, Since: ago(since), JudgedAt: ago(0)}
	}
	told := func(status alert.Status, at time.Time) *database.NotifyAlert {
		return &database.NotifyAlert{Status: string(status), StartsAt: at}
	}
	old := diff(4*time.Minute, 60)
	old.JudgedAt = ago(20)
	for _, c := range []struct {
		name     string
		clock    fakeClocks
		last     *database.NotifyAlert
		disabled bool
		status   alert.Status // 空 = 不提交
		quiet    bool
		code     alert.SummaryCode
		seconds  int
	}{
		{name: "慢五分半：说一次", clock: diff(330*time.Second, 5), status: alert.StatusFiring, code: alert.SummaryClockBehind, seconds: 330},
		{name: "快三分钟：说一次", clock: diff(-3*time.Minute, 5), status: alert.StatusFiring, code: alert.SummaryClockAhead, seconds: 180},
		{name: "刚看到差着：再看看", clock: diff(330*time.Second, 1)},
		{name: "差不到一分钟", clock: diff(40*time.Second, 60)},
		{name: "说过了还差着：不重复", clock: diff(330*time.Second, 3000), last: told(alert.StatusFiring, ago(3000))},
		{name: "对好了：收掉，不说恢复", clock: diff(time.Second, 0), last: told(alert.StatusFiring, ago(60)), status: alert.StatusResolved, quiet: true, code: alert.SummaryClockBehind, seconds: 1},
		{name: "好了又差：一天之内不再说", clock: diff(330*time.Second, 10), last: told(alert.StatusResolved, ago(600))},
		{name: "隔了一天又差：再说一次", clock: diff(330*time.Second, 10), last: told(alert.StatusResolved, ago(1500)), status: alert.StatusFiring, code: alert.SummaryClockBehind, seconds: 330},
		{name: "好一阵没有新快照：不知道", clock: old},
		{name: "这项检测关了：不说", clock: diff(330*time.Second, 5), disabled: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			submitted := &fakeSubmitter{}
			agents := &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "prod"}}}
			s := NewDataNoteSource(agents, c.clock, nil, oneAlert{c.last}, submitted, DataNoteConfig{Now: func() time.Time { return sourceNow }, Enabled: func() bool { return !c.disabled }})
			s.check()
			if c.status == "" {
				if len(submitted.alerts) != 0 {
					t.Fatalf("不该提交，得 %+v", submitted.alerts)
				}
				return
			}
			if len(submitted.alerts) != 1 {
				t.Fatalf("该提交一条，得 %d 条", len(submitted.alerts))
			}
			a := submitted.alerts[0]
			if a.Status != c.status || a.Quiet != c.quiet || a.SummaryFacts.Code != c.code || a.SummaryFacts.Count != c.seconds || !a.ToldOnce() || a.Fingerprint != alert.ClockFingerprint("prod") {
				t.Errorf("得 %+v（%+v）", a, a.SummaryFacts)
			}
		})
	}
}

type fakeTraceShare struct {
	share  float64
	unsure bool
}

func (f fakeTraceShare) TracesKept(string) (aiops.TracesKept, bool) {
	return aiops.TracesKept{Share: f.share, Since: sourceNow.Add(-10 * time.Minute), Unsure: f.unsure}, f.share > 0
}

// 链路只剩两成：说一次；采回来了收掉，不说恢复。分不清是采样改了还是没人访问的，换一种说法，好了也说一声
func TestDataNoteSource_Sampling(t *testing.T) {
	check := func(share float64, last *database.NotifyAlert, unsure ...bool) []alert.Alert {
		submitted := &fakeSubmitter{}
		NewDataNoteSource(&fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "prod"}}}, nil, fakeTraceShare{share, len(unsure) > 0}, oneAlert{last}, submitted, DataNoteConfig{Now: func() time.Time { return sourceNow }}).check()
		return submitted.alerts
	}
	got := check(0.21, nil)
	if len(got) != 1 || got[0].SummaryFacts.Code != alert.SummaryTracesSampled || got[0].SummaryFacts.Count != 21 || got[0].Fingerprint != alert.SamplingFingerprint("prod") || !got[0].ToldOnce() {
		t.Fatalf("得 %+v", got)
	}
	firing := &database.NotifyAlert{Status: string(alert.StatusFiring), StartsAt: sourceNow.Add(-time.Hour)}
	if again := check(0.21, firing); len(again) != 0 {
		t.Errorf("说过了不重复，得 %+v", again)
	}
	if back := check(0, firing); len(back) != 1 || back[0].Status != alert.StatusResolved || !back[0].Quiet {
		t.Errorf("采回来了：得 %+v", back)
	}
	if got := check(0.21, nil, true); len(got) != 1 || got[0].SummaryFacts.Code != alert.SummaryRequestsFewer || got[0].Title != "几个服务的请求一起少了" {
		t.Errorf("分不清的：得 %+v", got)
	}
	firing.SummaryFacts = (&alert.SummaryFacts{Code: alert.SummaryRequestsFewer, Count: 21}).JSON()
	if back := check(0, firing); len(back) != 1 || back[0].Quiet || back[0].SummaryFacts.Code != alert.SummaryRequestsBack {
		t.Errorf("分不清的又回来了要说一声：得 %+v", back)
	}
}
