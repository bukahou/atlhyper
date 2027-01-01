package core

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

// errorsBy 这一轮全集群 total 条错误日志，checkout 写了其中 n 条
func errorsBy(total, n int64) *cluster.OTelSnapshot {
	return &cluster.OTelSnapshot{LogsSummary: &logmodel.Summary{
		SeverityCounts: map[string]int64{"ERROR": total},
		ServiceErrors:  []logmodel.ServiceErrorCount{{Namespace: "shop", Service: "checkout", Count: n}},
	}}
}

// 学成平时之后还记着：明显变多过、之后一直写着一大份的。份额掉下去过的、太早之前的不算
func TestLogWriters_Since(t *testing.T) {
	start := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	raised := []*aiops.AnomalyResult{{EntityKey: "shop/service/checkout", MetricName: baseline.LogErrorMetric, IsAnomaly: true}}
	type round struct {
		at        time.Duration
		otel      *cluster.OTelSnapshot
		anomalies []*aiops.AnomalyResult
	}
	for _, c := range []struct {
		name   string
		rounds []round
		from   time.Duration
		want   []string
	}{
		{"刚变多", []round{{0, errorsBy(100, 60), raised}}, 0, []string{"shop/service/checkout"}},
		{"学成平时了、还写着六成", []round{{0, errorsBy(100, 60), raised}, {10 * time.Minute, errorsBy(100, 60), nil}}, 0, []string{"shop/service/checkout"}},
		{"只写着一成", []round{{0, errorsBy(100, 60), raised}, {10 * time.Minute, errorsBy(100, 10), nil}}, 0, nil},
		{"中间掉下去过", []round{{0, errorsBy(100, 60), raised}, {time.Minute, errorsBy(100, 10), nil}, {2 * time.Minute, errorsBy(100, 60), nil}}, 0, nil},
		{"从没变多过，平时就写得多", []round{{0, errorsBy(100, 60), nil}}, 0, nil},
		{"变多是很早以前的事", []round{{0, errorsBy(100, 60), raised}, {time.Hour, errorsBy(100, 60), nil}}, 30 * time.Minute, nil},
		{"这一轮没采到日志", []round{{0, errorsBy(100, 60), raised}, {time.Minute, nil, nil}}, 0, []string{"shop/service/checkout"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var w logWriters
			for _, r := range c.rounds {
				w.observe("c1", r.otel, r.anomalies, start.Add(r.at))
			}
			if got := w.since("c1", func(string) time.Time { return start.Add(c.from) }); !slices.Equal(got, c.want) {
				t.Errorf("写日志的服务 %v，应为 %v", got, c.want)
			}
		})
	}
}

// 集群错误日志那一起：网关的日志几分钟后学成了平时，照旧归在网关那起下面；一直没学之前没赶上归并的，之后也归得上
func TestLogsEdge_AfterLearnedAsUsual(t *testing.T) {
	for name, linkedBefore := range map[string]bool{"之前归上了": true, "之前没归上": false} {
		t.Run(name, func(t *testing.T) {
			e := logsLinkEngine(t, true, "shop/service/gateway")
			otel := &cluster.OTelSnapshot{LogsSummary: &logmodel.Summary{SeverityCounts: map[string]int64{"ERROR": 100},
				ServiceErrors: []logmodel.ServiceErrorCount{{Namespace: "shop", Service: "gateway", Count: 70}}}}
			e.logWriters.observe(linkCluster, otel, e.cachedAnomalies(linkCluster), linkT0.Add(time.Minute))
			if linkedBefore {
				e.updateLinks(linkCluster, linkSubjects, linkT0.Add(2*time.Minute))
			}
			e.anomalyCache[linkCluster] = nil
			e.logWriters.observe(linkCluster, otel, nil, linkT0.Add(10*time.Minute))
			e.updateLinks(linkCluster, linkSubjects, linkT0.Add(10*time.Minute))
			if got := e.LinkedRoot(logsIncident); got != gwIncidentID {
				t.Errorf("应归在网关那起下面，得到 %q", got)
			}
		})
	}
}

// 服务自己那一起一直没好，过了一个多小时全集群的条数才够得上激增（中间断过数据）：从它自己出事起算，照样归到它下面
func TestLogSourcesOf_ServiceStillFailing(t *testing.T) {
	const checkout = "shop/service/checkout"
	entry := func(subject string, at time.Time) aiops.StateMachineEntry {
		return aiops.StateMachineEntry{SubjectKey: subject, EpisodeStartedAt: at.Unix()}
	}
	spike := entry(correlator.LogsGlobalKey, linkT0.Add(80*time.Minute))
	for name, c := range map[string]struct {
		entries []aiops.StateMachineEntry
		want    int
	}{"它自己那一起没好": {[]aiops.StateMachineEntry{entry(checkout, linkT0), spike}, 1}, "它自己没有事件": {[]aiops.StateMachineEntry{spike}, 0}, "没有激增": {[]aiops.StateMachineEntry{entry(checkout, linkT0)}, 0}} {
		e := &engine{}
		raised := []*aiops.AnomalyResult{{EntityKey: checkout, MetricName: baseline.LogErrorMetric, IsAnomaly: true}}
		e.logWriters.observe("c1", errorsBy(100, 60), raised, linkT0.Add(time.Minute))
		e.logWriters.observe("c1", errorsBy(100, 60), nil, linkT0.Add(81*time.Minute))
		if got := e.logSourcesOf("c1", c.entries); len(got) != c.want {
			t.Errorf("%s：%v，应有 %d 个", name, got, c.want)
		}
	}
}

// 归上之后这一轮认不出关系：两边都还没好就照旧归着；有一边好了、关系反过来了的不留；源头自己归到别处的跟着归过去
func TestLinkState_HoldLinks(t *testing.T) {
	open := func(ids ...string) (out []grouping.Candidate) {
		for _, id := range ids {
			out = append(out, grouping.Candidate{IncidentID: id})
		}
		return out
	}
	step := func(keys ...string) (out []aiops.LinkPathStep) {
		for _, key := range keys {
			out = append(out, aiops.LinkPathStep{EntityKey: key})
		}
		return out
	}
	for _, c := range []struct {
		name       string
		next       map[string]grouping.Link
		candidates []grouping.Candidate
		root       string
		path       int
	}{
		{"两边都没好", map[string]grouping.Link{}, open("child", "root"), "root", 2},
		{"源头好了", map[string]grouping.Link{}, open("child"), "", 0},
		{"自己好了", map[string]grouping.Link{}, open("root"), "", 0},
		{"换了源头", map[string]grouping.Link{"child": {RootIncidentID: "other", Path: step("a")}}, open("child", "root", "other"), "other", 1},
		{"源头归到了别处", map[string]grouping.Link{"root": {RootIncidentID: "other", Path: step("b", "c")}}, open("child", "root", "other"), "other", 3},
		{"反过来了", map[string]grouping.Link{"root": {RootIncidentID: "child", Path: step("b", "a")}}, open("child", "root"), "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s linkState
			s.restore([]aiops.IncidentLink{{ClusterID: "c1", IncidentID: "child", RootIncidentID: "root", Path: step("a", "b")}})
			s.holdLinks("c1", c.next, c.candidates, linkT0)
			if got := c.next["child"]; got.RootIncidentID != c.root || len(got.Path) != c.path {
				t.Errorf("归到 %q（路径 %d 步），应为 %q（%d 步）", got.RootIncidentID, len(got.Path), c.root, c.path)
			}
		})
	}
}

// 几起接着归的（A 归 B、B 又归 C）这一轮都认不出时，照旧各归各的，不看先补了哪一个：放很多遍都一样
func TestHoldLinks_SameWhicheverComesFirst(t *testing.T) {
	step := func(keys ...string) (path []aiops.LinkPathStep) {
		for _, k := range keys {
			path = append(path, aiops.LinkPathStep{EntityKey: k})
		}
		return path
	}
	open := []grouping.Candidate{{IncidentID: "a"}, {IncidentID: "b"}, {IncidentID: "c"}, {IncidentID: "d"}}
	for range 200 {
		var s linkState
		s.restore([]aiops.IncidentLink{
			{ClusterID: "c1", IncidentID: "a", RootIncidentID: "b", Path: step("a", "b")},
			{ClusterID: "c1", IncidentID: "b", RootIncidentID: "c", Path: step("b", "c")},
			{ClusterID: "c1", IncidentID: "c", RootIncidentID: "d", Path: step("c", "d")},
		})
		next := map[string]grouping.Link{}
		s.holdLinks("c1", next, open, linkT0)
		if next["a"].RootIncidentID != "b" || next["b"].RootIncidentID != "c" || next["c"].RootIncidentID != "d" {
			t.Fatalf("得 %+v", next)
		}
	}
}

// 连着一刻钟认不出关系就不再归着；中间又认出来过的重新计；集群错误日志那一种一直归着
func TestHoldLinks_LetsGoWhenTheReasonIsGone(t *testing.T) {
	open := []grouping.Candidate{{IncidentID: "child"}, {IncidentID: "root"}}
	link := aiops.IncidentLink{ClusterID: "c1", IncidentID: "child", RootIncidentID: "root", Path: []aiops.LinkPathStep{{EntityKey: "a"}, {EntityKey: "n", Edge: "runs_on"}}}
	logs := link
	logs.Path = []aiops.LinkPathStep{{EntityKey: "a"}, {EntityKey: "n", Edge: correlator.EdgeLogsFrom}}
	for _, c := range []struct {
		name string
		link aiops.IncidentLink
		seen int // 第几分钟又认出来过（0 = 没有）
		held bool
	}{{"依据没了", link, 0, false}, {"中间认出来过", link, 10, true}, {"错误日志", logs, 0, true}} {
		var s linkState
		s.restore([]aiops.IncidentLink{c.link})
		for minute := range 21 {
			next := map[string]grouping.Link{}
			if minute == c.seen && minute > 0 {
				next["child"] = grouping.Link{RootIncidentID: "root", Path: c.link.Path}
			}
			now := linkT0.Add(time.Duration(minute) * time.Minute)
			s.holdLinks("c1", next, open, now)
			s.diff("c1", next, now)
		}
		if got := s.rootOf("child") != ""; got != c.held {
			t.Errorf("%s：20 分钟后还归着 = %v，应为 %v", c.name, got, c.held)
		}
	}
}
