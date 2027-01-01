package errorgroups

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

var (
	attachT0 = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

	keyCheckoutServer = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "Timeout", Operation: "POST /checkout"}
	keyCheckout404    = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "", Operation: "GET /cart", Class: apm.ErrorClassClient}
)

// roundOn 02:50 开始的一起（看的那一段从 02:35 起）；这一轮的起点不同时另给
func roundOn(id, name string, round time.Time) *aiops.Incident {
	inc := incidentOn(id, name)
	inc.StartedAt = attachT0.Add(-10 * time.Minute)
	inc.RoundStartedAt = inc.StartedAt
	if !round.IsZero() {
		inc.StartedAt, inc.RoundStartedAt, inc.Recurrence = attachT0.Add(-6*time.Hour), round, 1
	}
	return inc
}

func signalAt(name, metric string, last time.Time) aiops.MemberSignal {
	return aiops.MemberSignal{EntityKey: "shop/service/" + name, Metric: metric, FirstSeen: last, LastSeen: last}
}

// 给一回记事件编号（开新的一回、与之后补上，两处同一套）：事件的服务没有错误率异常时，这一段之前就出现过的错误不记；
// 与 ErrorsOfIncident 认「挂在这起事件上」同一个判断（attachTier）
func TestEpisode_OldErrorsNeedErrorRateIncident(t *testing.T) {
	const fresh = 0
	longAgo := 5 * 24 * time.Hour
	slow := func(name string) []aiops.MemberSignal {
		return []aiops.MemberSignal{signalAt(name, aiops.MetricAPMHighP99Latency, attachT0)}
	}
	failing := func(name string) []aiops.MemberSignal {
		return append(slow(name), signalAt(name, aiops.MetricAPMHighErrorRate, attachT0))
	}
	onCheckout := []*aiops.Incident{roundOn("inc-co", "checkout", time.Time{})}
	affected := map[string]string{"shop/service/gateway": "inc-co"}

	cases := []struct {
		name    string
		key     apm.ErrorGroupKey
		seen    time.Duration // 多久以前第一次出现；0 = 这一段才第一次出现
		active  []*aiops.Incident
		owners  map[string]string
		signals map[string][]aiops.MemberSignal
		watched string
		want    string
	}{
		{name: "时延事件，老错误", key: keyCheckoutServer, seen: longAgo, active: onCheckout, signals: map[string][]aiops.MemberSignal{"inc-co": slow("checkout")}, want: ""},
		{name: "时延事件，这一段才第一次出现", key: keyCheckoutServer, seen: fresh, active: onCheckout, signals: map[string][]aiops.MemberSignal{"inc-co": slow("checkout")}, want: "inc-co"},
		{name: "K8s 状态开的（没有指标信号），老错误", key: keyCheckoutServer, seen: longAgo, active: onCheckout, want: ""},
		{name: "错误率事件，老错误", key: keyCheckoutServer, seen: longAgo, active: onCheckout, signals: map[string][]aiops.MemberSignal{"inc-co": failing("checkout")}, want: "inc-co"},
		{name: "条件盯着错误率开的，老错误", key: keyCheckoutServer, seen: longAgo, active: onCheckout,
			signals: map[string][]aiops.MemberSignal{"inc-co": {signalAt("checkout", aiops.MetricConditionErrorRate, attachT0)}}, want: "inc-co"},
		{name: "条件盯着的就是这一种，老错误", key: keyCheckoutServer, seen: longAgo, active: onCheckout, watched: "inc-co", want: "inc-co"},
		{name: "错误率异常的事件，调用方的问题（4xx）", key: keyCheckout404, seen: fresh, active: onCheckout, signals: map[string][]aiops.MemberSignal{"inc-co": failing("checkout")}, want: ""},

		{name: "错误率异常是上一轮的，老错误", key: keyCheckoutServer, seen: longAgo, active: []*aiops.Incident{roundOn("inc-co", "checkout", attachT0.Add(-10*time.Minute))},
			signals: map[string][]aiops.MemberSignal{"inc-co": append(slow("checkout"), signalAt("checkout", aiops.MetricAPMHighErrorRate, attachT0.Add(-5*time.Hour)))}, want: ""},
		{name: "上一轮里才第一次出现的，对这一轮是老错误", key: keyCheckoutServer, seen: 5 * time.Hour, active: []*aiops.Incident{roundOn("inc-co", "checkout", attachT0.Add(-10*time.Minute))},
			signals: map[string][]aiops.MemberSignal{"inc-co": slow("checkout")}, want: ""},

		{name: "调它的那一侧：时延事件，老错误", key: keyGatewayCall, seen: longAgo, active: onCheckout, signals: map[string][]aiops.MemberSignal{"inc-co": slow("checkout")}, want: ""},
		{name: "调它的那一侧：时延事件，第一次出现", key: keyGatewayCall, seen: fresh, active: onCheckout, signals: map[string][]aiops.MemberSignal{"inc-co": slow("checkout")}, want: "inc-co"},
		{name: "调它的那一侧：错误率事件，老错误", key: keyGatewayCall, seen: longAgo, active: onCheckout, signals: map[string][]aiops.MemberSignal{"inc-co": failing("checkout")}, want: "inc-co"},
		{name: "自己的时延事件不认的老错误，认对端的错误率事件", key: keyGatewayCall, seen: longAgo,
			active:  []*aiops.Incident{roundOn("inc-gw", "gateway", time.Time{}), onCheckout[0]},
			signals: map[string][]aiops.MemberSignal{"inc-gw": slow("gateway"), "inc-co": failing("checkout")}, want: "inc-co"},

		{name: "被连带对象调源头失败，老错误", key: keyGatewayCall, seen: longAgo, active: onCheckout, owners: affected, signals: map[string][]aiops.MemberSignal{"inc-co": slow("checkout")}, want: "inc-co"},
		{name: "被连带对象自己的老错误，时延事件", key: keyGatewayServer, seen: longAgo, active: onCheckout, owners: affected, signals: map[string][]aiops.MemberSignal{"inc-co": slow("checkout")}, want: ""},
		{name: "被连带对象自己的老错误，错误率事件", key: keyGatewayServer, seen: longAgo, active: onCheckout, owners: affected, signals: map[string][]aiops.MemberSignal{"inc-co": failing("checkout")}, want: "inc-co"},
	}
	for _, c := range cases {
		for _, backfill := range []bool{false, true} {
			name := c.name + "·开新的一回"
			if backfill {
				name = c.name + "·之后补上"
			}
			t.Run(name, func(t *testing.T) {
				at := attachT0
				current := []apm.ErrorGroupStat{stat(c.key, 2, at.Add(-3*time.Minute))}
				incidents := &liveIncidents{signals: c.signals}
				s := episodeService(t, incidents, &at, &current)
				if c.watched != "" {
					s.SetWatchers(fakeWatchers{Fingerprint(c.key): c.watched})
				}
				if c.seen > 0 {
					old := stat(c.key, 1, at.Add(-c.seen))
					if err := s.repo.UpsertGroup(context.Background(), groupRow("c1", apm.ErrorGroupScheme, &old)); err != nil {
						t.Fatal(err)
					}
				}
				if backfill { // 先开了一回，那时还没有事件
					s.refreshAll()
					if got := episodeIncident(t, s, c.key); got != "" {
						t.Fatalf("前提：开这一回时没有事件：%q", got)
					}
					at = at.Add(time.Minute)
					current = []apm.ErrorGroupStat{stat(c.key, 2, at.Add(-3*time.Minute))}
				}
				incidents.list, incidents.owners = c.active, c.owners
				s.refreshAll()
				if got := episodeIncident(t, s, c.key); got != c.want {
					t.Errorf("回合记的事件 = %q，want %q", got, c.want)
				}
			})
		}
	}
}

// 信号没读到：不当成「没有错误率异常」也不照挂，这一轮先不记，下一轮读到了再补
func TestEpisode_SignalsUnreadableRetriesNextRound(t *testing.T) {
	at := attachT0
	current := []apm.ErrorGroupStat{stat(keyCheckoutServer, 2, at.Add(-3*time.Minute))}
	incidents := &liveIncidents{list: []*aiops.Incident{roundOn("inc-co", "checkout", time.Time{})}, signalsErr: errors.New("库忙"),
		signals: map[string][]aiops.MemberSignal{"inc-co": {signalAt("checkout", aiops.MetricAPMHighErrorRate, at)}}}
	s := episodeService(t, incidents, &at, &current)
	s.refreshAll()
	if got := episodeIncident(t, s, keyCheckoutServer); got != "" {
		t.Errorf("信号没读到时先不记：%q", got)
	}
	at = at.Add(time.Minute)
	current = []apm.ErrorGroupStat{stat(keyCheckoutServer, 2, at.Add(-3*time.Minute))}
	incidents.signalsErr = nil
	s.refreshAll()
	if got := episodeIncident(t, s, keyCheckoutServer); got != "inc-co" {
		t.Errorf("下一轮读到了补上：%q", got)
	}
}

// 信号只读主控自己的库、用到才读、一轮一起只读一次；每分钟经 Agent 的查询仍只有一次
func TestEpisode_SignalsReadOncePerRound(t *testing.T) {
	at := attachT0
	current := []apm.ErrorGroupStat{stat(keyCheckoutServer, 2, at.Add(-3*time.Minute)), stat(keyGatewayCall, 2, at.Add(-3*time.Minute)), stat(keyCatalogServer, 2, at.Add(-3*time.Minute))}
	incidents := &liveIncidents{list: []*aiops.Incident{roundOn("inc-co", "checkout", time.Time{}), roundOn("inc-pay", "payment", time.Time{})}}
	agent := &fakeAgent{groups: inWindow(func() []apm.ErrorGroupStat { return current })}
	s := NewErrorGroupService(openRepo(t), agent, fakeAgents{}, incidents, fakeSnaps{snap: peerSnap()})
	s.now = func() time.Time { return at }
	s.refreshAll()
	if incidents.signalsN != 1 || len(agent.calls) != 1 {
		t.Errorf("读信号 %d 次、经 Agent 查 %d 次，都应是 1 次", incidents.signalsN, len(agent.calls))
	}
	at = at.Add(time.Minute)
	current = []apm.ErrorGroupStat{stat(keyCatalogServer, 2, at.Add(-3*time.Minute))}
	s.refreshAll()
	if incidents.signalsN != 1 || len(agent.calls) != 2 {
		t.Errorf("没有对得上的事件时不读信号：读信号 %d 次、经 Agent 查 %d 次", incidents.signalsN, len(agent.calls))
	}
}
