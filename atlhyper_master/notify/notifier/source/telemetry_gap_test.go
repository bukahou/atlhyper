package source

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/detect/datagap/whileblind"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
)

type fakeTelemetry map[string]telemetrygap.State

func (f fakeTelemetry) Current(clusterID string) (telemetrygap.State, bool) {
	s, ok := f[clusterID]
	return s, ok
}

func TestTelemetryGapSource_Check(t *testing.T) {
	online := agentmodel.AgentInfo{ClusterID: "prod", Status: agentmodel.StatusOnline, LastHeartbeat: sourceNow}
	offline := agentmodel.AgentInfo{ClusterID: "prod", Status: agentmodel.StatusOffline, LastHeartbeat: sourceNow.Add(-10 * time.Minute)}
	ago := func(m float64) time.Time { return sourceNow.Add(-time.Duration(m * float64(time.Minute))) }
	broken := func(lastData, since float64) telemetrygap.State {
		return telemetrygap.State{Broken: true, LastDataAt: ago(lastData), Since: ago(since), JudgedAt: ago(0)}
	}
	flowing := func(since float64) telemetrygap.State {
		return telemetrygap.State{LastDataAt: ago(0), Since: ago(since), JudgedAt: ago(0)}
	}
	stale := broken(12, 7)
	stale.JudgedAt = ago(3)
	for _, c := range []struct {
		name       string
		agent      agentmodel.AgentInfo
		state      *telemetrygap.State
		firing     bool
		disabled   bool
		wantStatus alert.Status // 空 = 不提交
		quiet      bool
	}{
		{name: "断满十分钟：触发", agent: online, state: ptr(broken(10, 5)), wantStatus: alert.StatusFiring},
		{name: "断了九分钟：还不发", agent: online, state: ptr(broken(9, 4))},
		{name: "已经发过：不重复", agent: online, state: ptr(broken(30, 25)), firing: true},
		{name: "主控刚起来、或 Agent 刚回来：先看满五分钟", agent: online, state: ptr(broken(40, 1))},
		{name: "看满五分钟还断着：触发", agent: online, state: ptr(broken(45, 5)), wantStatus: alert.StatusFiring},
		{name: "数据回来不到五分钟：还不算恢复", agent: online, state: ptr(flowing(4)), firing: true},
		{name: "数据连着来满五分钟：结束", agent: online, state: ptr(flowing(5)), firing: true, wantStatus: alert.StatusResolved},
		{name: "回来两分钟又停了，还没到算断的时候：不当成恢复", agent: online, state: &telemetrygap.State{LastDataAt: ago(4), Since: ago(6), JudgedAt: ago(0)}, firing: true},
		{name: "一直好着：不提交", agent: online, state: ptr(flowing(60))},
		{name: "Agent 失联：由失联那一条说", agent: offline, state: ptr(broken(20, 15))},
		{name: "Agent 失联时不当成恢复", agent: offline, state: ptr(flowing(15)), firing: true},
		{name: "好几分钟没有新快照：不知道，不动", agent: online, state: &stale},
		{name: "主控起来后还没收到快照：不动", agent: online, firing: true},
		{name: "这项检测关了：不触发", agent: online, state: ptr(broken(20, 15)), disabled: true},
		{name: "关着时已经在持续的照常结束", agent: online, state: ptr(flowing(5)), firing: true, disabled: true, wantStatus: alert.StatusResolved},
		{name: "遥测卸掉了：收掉，不说恢复", agent: online, state: &telemetrygap.State{NotInstalled: true, JudgedAt: ago(0)}, firing: true, wantStatus: alert.StatusResolved, quiet: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			firing, states := &fakeFiringAlerts{}, fakeTelemetry{}
			if c.firing {
				firing.rows = []*database.NotifyAlert{{Fingerprint: alert.TelemetryGapFingerprint("prod"), Source: string(alert.SourceTelemetry), ClusterID: "prod", Status: "firing"}, heartbeatRow("other")}
			}
			if c.state != nil {
				states["prod"] = *c.state
			}
			submitter := &fakeSubmitter{}
			NewTelemetryGapSource(&fakeAgents{agents: []agentmodel.AgentInfo{c.agent}}, states, firing, submitter, TelemetryGapConfig{
				OfflineAfter: time.Minute, Now: func() time.Time { return sourceNow }, Enabled: func() bool { return !c.disabled }}).check()
			if c.wantStatus == "" {
				if len(submitter.alerts) != 0 {
					t.Fatalf("不应提交，实际 %+v", submitter.alerts)
				}
				return
			}
			if len(submitter.alerts) != 1 {
				t.Fatalf("应提交 1 条，实际 %d", len(submitter.alerts))
			}
			got := submitter.alerts[0]
			if got.Status != c.wantStatus || got.Fingerprint != "telemetry:prod" || got.Source != alert.SourceTelemetry || got.ClusterID != "prod" || got.Severity != alert.SeverityHigh || got.Quiet != c.quiet {
				t.Errorf("提交的告警不对: %+v", got)
			}
			if got.Status == alert.StatusFiring && !got.StartsAt.Equal(c.state.LastDataAt) {
				t.Errorf("开始时间应是最新一条数据的时刻 %v，得 %v", c.state.LastDataAt, got.StartsAt)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

// 查不了与没有新数据说的不是一句话；读不到告警状态的一轮跳过
func TestTelemetryGapSource_TextAndSkips(t *testing.T) {
	agents := &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "prod", Status: agentmodel.StatusOnline, LastHeartbeat: sourceNow}}}
	check := func(queryFailed bool, firing *fakeFiringAlerts) []alert.Alert {
		state := telemetrygap.State{Broken: true, QueryFailed: queryFailed, LastDataAt: sourceNow.Add(-12 * time.Minute), Since: sourceNow.Add(-7 * time.Minute), JudgedAt: sourceNow}
		submitter := &fakeSubmitter{}
		NewTelemetryGapSource(agents, fakeTelemetry{"prod": state}, firing, submitter, TelemetryGapConfig{Now: func() time.Time { return sourceNow }}).check()
		return submitter.alerts
	}
	stopped, unreadable := check(false, &fakeFiringAlerts{}), check(true, &fakeFiringAlerts{})
	if len(stopped) != 1 || len(unreadable) != 1 || stopped[0].Summary == unreadable[0].Summary ||
		stopped[0].Detail(alert.DetailTelemetryGap) != alert.TelemetryGapNoData || unreadable[0].Detail(alert.DetailTelemetryGap) != alert.TelemetryGapQueryFailed {
		t.Errorf("两种断法要分得开：%+v / %+v", stopped, unreadable)
	}
	if got := check(false, &fakeFiringAlerts{err: errors.New("locked")}); len(got) != 0 {
		t.Errorf("读不到持续中的告警：这一轮跳过，得 %+v", got)
	}
}

// lookAtMissed 每看一次给下一个结果
type lookAtMissed struct {
	seen  []whileblind.Seen
	asked int
}

func (l *lookAtMissed) Look(context.Context, string, time.Time, time.Time, int64) (whileblind.Seen, error) {
	l.asked++
	if l.asked > len(l.seen) {
		return whileblind.Seen{}, errors.New("超时")
	}
	return l.seen[l.asked-1], nil
}

// 断着的时候坏过又好了的，补在「监控数据又有了」那一条里：看完两次才说，看不完的最多晚五分钟、不写；自己那一条还在持续的不写
func TestTelemetryGapSource_Missed(t *testing.T) {
	online := agentmodel.AgentInfo{ClusterID: "prod", Status: agentmodel.StatusOnline, LastHeartbeat: sourceNow}
	troubles := []aiops.MissedTrouble{{Subject: "shop/service/catalog@prod", Kind: aiops.TroubleFailing, Minutes: 26}, {Subject: "shop/service/cart@prod", Kind: aiops.TroubleSlow, Minutes: 8}}
	arriving, settled := whileblind.Seen{Requests: 10}, whileblind.Seen{Requests: 20, Settled: true, Troubles: troubles}
	still := &database.NotifyAlert{Fingerprint: "incident:1", ClusterID: "prod", Status: "firing", Labels: map[string]string{alert.LabelSubject: "shop/deployment/cart"}}
	for _, c := range []struct {
		name    string
		seen    []whileblind.Seen
		firing  []*database.NotifyAlert
		minutes float64 // 回来之后第几分钟说
		want    string
		asked   int
	}{
		{"看完两次，不晚", []whileblind.Seen{arriving, settled}, nil, 5, "监控数据又有了；断着的时候 catalog 失败过大约 26 分钟、cart 慢过大约 8 分钟，都已经好了", 2},
		{"cart 自己那一条还在持续", []whileblind.Seen{arriving, settled}, []*database.NotifyAlert{still}, 5, "监控数据又有了；断着的时候 catalog 失败过大约 26 分钟，已经好了", 2},
		{"补得慢，晚一会儿", []whileblind.Seen{arriving, arriving, arriving, settled}, nil, 6, "监控数据又有了；断着的时候 catalog 失败过大约 26 分钟、cart 慢过大约 8 分钟，都已经好了", 4},
		{"一直查不了：等五分钟，不写", nil, nil, 10, "监控数据又有了", 8},
	} {
		firing := &fakeFiringAlerts{rows: append([]*database.NotifyAlert{{Fingerprint: alert.TelemetryGapFingerprint("prod"), Source: string(alert.SourceTelemetry), ClusterID: "prod", Status: "firing", StartsAt: sourceNow.Add(-40 * time.Minute)}}, c.firing...)}
		states, submitter, missed, now := fakeTelemetry{}, &fakeSubmitter{}, &lookAtMissed{seen: c.seen}, sourceNow
		s := NewTelemetryGapSource(&fakeAgents{agents: []agentmodel.AgentInfo{online}}, states, firing, submitter, TelemetryGapConfig{OfflineAfter: time.Hour, Now: func() time.Time { return now }, Missed: missed})
		for ; len(submitter.alerts) == 0 && now.Sub(sourceNow) < time.Hour; now = now.Add(30 * time.Second) {
			states["prod"] = telemetrygap.State{LastDataAt: now, Since: sourceNow, JudgedAt: now}
			s.check()
		}
		if len(submitter.alerts) != 1 || submitter.alerts[0].Summary != c.want {
			t.Errorf("%s：%+v", c.name, submitter.alerts)
			continue
		}
		if at := now.Sub(sourceNow).Minutes() - 0.5; at != c.minutes || missed.asked != c.asked {
			t.Errorf("%s：第 %v 分钟说，看了 %d 次", c.name, at, missed.asked)
		}
	}
}
