package casefile

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// tracesContext 一起 shop/service/api 的事件（12-14 03:00 开始，200 分钟后又开始新的一轮），快照里有这些请求
func tracesContext(t *testing.T, traces []apm.TraceSummary, services ...apm.APMService) string {
	t.Helper()
	start := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	inc := &database.AIOpsIncident{ID: "inc-1", ClusterID: "c1", State: "incident", Subject: "shop/service/api", StartedAt: start, Recurrence: 1}
	timeline := []*database.AIOpsIncidentTimeline{
		{Timestamp: start.Add(10 * time.Minute), EventType: aiops.TimelineRecoveryStarted},
		{Timestamp: start.Add(200 * time.Minute), EventType: aiops.TimelineRecurrence},
	}
	ev := &IncidentEvidence{Incident: inc, Timeline: timeline, Entities: []*database.AIOpsIncidentEntity{{EntityKey: "shop/service/api"}, {EntityKey: "shop/pod/ap-7d9f-x2k"}},
		snapshot: &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{RecentTraces: traces, APMServices: services}}}
	return ev.PromptContext(0).RecentErrorTraces
}

func failedTrace(service, message string, at time.Time) apm.TraceSummary {
	return apm.TraceSummary{RootService: service, RootOperation: "GET /", HasError: true, ErrorMessage: message, Timestamp: at}
}

// 只收事件服务自己的、这一轮里的出错请求：名字相近的、没有名字的、上一轮的都不收；先按时间过滤再取最近几条，没列的写明几条
func TestErrorTraces_ExactServiceAndRound(t *testing.T) {
	round := time.Date(2026, 12, 14, 6, 20, 0, 0, time.UTC)
	traces := []apm.TraceSummary{
		failedTrace("api-admin", "near-longer", round.Add(time.Minute)), failedTrace("ap", "near-shorter", round.Add(time.Minute)), failedTrace("", "no-name", round.Add(time.Minute)),
	}
	for range 6 { // 上一轮的排在前面：先取样再过滤会把名额占满
		traces = append(traces, failedTrace("api", "last-round", round.Add(-3*time.Hour)))
	}
	for i := range 7 {
		traces = append(traces, failedTrace("api", "this-round-"+string(rune('a'+i)), round.Add(time.Duration(i+1)*time.Minute)))
	}
	shop := apm.APMService{Namespace: "shop", Name: "api", Environment: "prod"}
	got := tracesContext(t, traces, shop)
	for _, bad := range []string{"near-", "no-name", "last-round", "this-round-a"} {
		if strings.Contains(got, bad) {
			t.Errorf("不该收 %q：\n%s", bad, got)
		}
	}
	if strings.Count(got, "this-round-") != 5 || !strings.Contains(got, "this-round-g") || !strings.Contains(got, "另有 2 条更早的没列") {
		t.Errorf("这一轮里最近的 5 条、没列的写明：\n%s", got)
	}
	if strings.Contains(got, "再核实") {
		t.Errorf("集群里只有这一个 api：\n%s", got)
	}

	got = tracesContext(t, traces, shop, apm.APMService{Namespace: "billing", Name: "api", Environment: "staging"})
	if !strings.Contains(got, "billing/api（staging）") || !strings.Contains(got, "再核实") {
		t.Errorf("别处还有同名的：写明归属要核实：\n%s", got)
	}
}

// 没有出错的、没读到链路，各写各的；认不出背后的链路服务时不出这一节
func TestErrorTraces_NoneOrUnread(t *testing.T) {
	entities := []*database.AIOpsIncidentEntity{{EntityKey: "shop/service/api"}}
	from := time.Date(2026, 12, 14, 6, 0, 0, 0, time.UTC)
	none := buildErrorTraces(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{RecentTraces: []apm.TraceSummary{failedTrace("web", "x", from.Add(time.Minute))}}}, entities, from, time.UTC)
	if !strings.Contains(none, "最近的 1 条请求中，没有") || strings.Contains(none, "没读到") {
		t.Errorf("没有：%q", none)
	}
	if unread := buildErrorTraces(&cluster.ClusterSnapshot{}, entities, from, time.UTC); !strings.Contains(unread, "没读到") {
		t.Errorf("没读到：%q", unread)
	}
	if got := buildErrorTraces(&cluster.ClusterSnapshot{}, []*database.AIOpsIncidentEntity{{EntityKey: "_cluster/node/node-1"}}, from, time.UTC); got != "" {
		t.Errorf("节点没有背后的链路服务：%q", got)
	}
}

// 最近的请求这一轮没查到：没有可沿用的说没读到；沿用着上一份的写明是什么时候查到的
func TestErrorTraces_UnreadOrReused(t *testing.T) {
	at := time.Date(2026, 12, 14, 6, 0, 0, 0, time.UTC)
	entities := []*database.AIOpsIncidentEntity{{EntityKey: "shop/service/api"}}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	snap.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalRecentTraces, Unavailable: true}}
	if got := buildErrorTraces(snap, entities, at, time.UTC); !strings.Contains(got, "没读到") {
		t.Errorf("没查到不能说成没有：%q", got)
	}
	snap.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalRecentTraces, LastSuccessAt: at}}
	for _, traces := range [][]apm.TraceSummary{nil, {failedTrace("api", "timeout", at)}} {
		snap.OTel.RecentTraces = traces
		if got := buildErrorTraces(snap, entities, at, time.UTC); !strings.Contains(got, modeltime.Stamp(at, time.UTC)+" 查到的，那之后的没查到") {
			t.Errorf("沿用着上一份要写明时刻：%q", got)
		}
	}
}
