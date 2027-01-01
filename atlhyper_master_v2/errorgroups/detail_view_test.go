package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

func dims(field string, counts map[string]int64) []apm.ErrorDimension {
	var out []apm.ErrorDimension
	for v, n := range counts {
		out = append(out, apm.ErrorDimension{Field: field, Value: v, Count: n})
	}
	return out
}

func TestConcentrationOf(t *testing.T) {
	pod, node := apm.ErrorDimPod, apm.ErrorDimNode
	join := func(a, b []apm.ErrorDimension) []apm.ErrorDimension { return append(a, b...) }
	cases := []struct {
		name  string
		dims  []apm.ErrorDimension
		total int64
		want  model.ErrorConcentration
	}{
		{"这段时间没出错", nil, 0, model.ErrorConcentration{Kind: "empty"}},
		{"出错的请求没带 Pod 与节点", dims(apm.ErrorDimVersion, map[string]int64{"v1": 9}), 9, model.ErrorConcentration{Kind: "unknown"}},
		{"一个节点上的一个 Pod", join(dims(pod, map[string]int64{"web-1": 418}), dims(node, map[string]int64{"node-a": 418})), 418,
			model.ErrorConcentration{Kind: "one_pod", Pod: "web-1", Node: "node-a", Pods: 1}},
		{"一个 Pod，不知道节点", dims(pod, map[string]int64{"web-1": 3}), 3, model.ErrorConcentration{Kind: "one_pod", Pod: "web-1", Pods: 1}},
		{"两个 Pod，都在一个节点上", join(dims(pod, map[string]int64{"web-1": 9, "web-2": 1}), dims(node, map[string]int64{"node-a": 10})), 10,
			model.ErrorConcentration{Kind: "one_node", Node: "node-a", Pods: 2}},
		{"绝大多数在一个 Pod 上", join(dims(pod, map[string]int64{"web-1": 85, "web-2": 15}), dims(node, map[string]int64{"node-a": 85, "node-b": 15})), 100,
			model.ErrorConcentration{Kind: "mostly_pod", Pod: "web-1", Pods: 2, Pct: 85}},
		{"几个 Pod 都有，比例相近", join(dims(pod, map[string]int64{"web-1": 2, "web-2": 2, "web-3": 1, "web-4": 1}), dims(node, map[string]int64{"node-a": 3, "node-b": 3})), 6,
			model.ErrorConcentration{Kind: "even_pods", Pods: 4}},
		{"几个 Pod 都有，多少不一", join(dims(pod, map[string]int64{"web-1": 7, "web-2": 3}), dims(node, map[string]int64{"node-a": 7, "node-b": 3})), 10,
			model.ErrorConcentration{Kind: "several_pods", Pods: 2}},
		{"太分散：列出来的几个凑不满", join(dims(pod, map[string]int64{"a": 2, "b": 2, "c": 2, "d": 2, "e": 2}), dims(node, map[string]int64{"node-a": 10, "node-b": 10})), 20,
			model.ErrorConcentration{Kind: "none"}},
		{"只有一个 Pod 的取值，但有一半没带 Pod", join(dims(pod, map[string]int64{"web-1": 5}), dims(node, map[string]int64{"node-a": 5})), 10,
			model.ErrorConcentration{Kind: "none"}},
	}
	for _, c := range cases {
		if got := concentrationOf(c.dims, c.total); got != c.want {
			t.Errorf("%s：得到 %+v，期望 %+v", c.name, got, c.want)
		}
	}
}

func TestRecurrenceOf(t *testing.T) {
	ep := func(start, end string) model.ErrorEpisodeView {
		return model.ErrorEpisodeView{StartedAt: start, EndedAt: end}
	}
	list := []model.ErrorEpisodeView{ep("2026-12-05T01:00:00Z", ""), ep("2026-12-03T01:00:00Z", "2026-12-03T02:00:00Z"), ep("2026-12-01T01:00:00Z", "2026-12-01T02:00:00Z")}
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }

	if got := recurrenceOf(nil, at("2026-12-05T02:00:00Z"), "2026-12-05T01:00:00Z"); got.Current != nil || got.Previous != nil || got.Earlier != 0 {
		t.Errorf("还没有记下的回合：%+v", got)
	}
	if got := recurrenceOf(list[:1], at("2026-12-05T02:00:00Z"), "2026-12-05T01:00:00Z"); got.Current == nil || got.Previous != nil || got.Earlier != 0 {
		t.Errorf("第一回：%+v", got)
	}
	got := recurrenceOf(list, at("2026-12-05T02:00:00Z"), "2026-12-01T01:00:00Z")
	if got.Current == nil || got.Current.StartedAt != "2026-12-05T01:00:00Z" || got.Previous == nil || got.Previous.StartedAt != "2026-12-03T01:00:00Z" || got.Earlier != 2 || got.EarlierAtLeast {
		t.Errorf("第三回：%+v", got)
	}
	// 看的是以前的一段时间：这一回是那时的，不是最新的
	if got := recurrenceOf(list, at("2026-12-03T01:30:00Z"), "2026-12-01T01:00:00Z"); got.Current == nil || got.Current.StartedAt != "2026-12-03T01:00:00Z" || got.Earlier != 1 {
		t.Errorf("以前的一段时间：%+v", got)
	}
	full := make([]model.ErrorEpisodeView, maxEpisodes)
	for i := range full {
		full[i] = ep("2026-12-01T01:00:00Z", "2026-12-01T02:00:00Z")
	}
	if got := recurrenceOf(full, at("2026-12-05T02:00:00Z"), "2026-12-01T01:00:00Z"); got.Earlier != maxEpisodes-1 || !got.EarlierAtLeast {
		t.Errorf("只读了最近几回：%+v", got)
	}
}

// 第一次出现早于记下来的最早一回：更早的没有单独记成一回，不能说「第一次」
func TestRecurrenceOf_SeenBeforeRecordedEpisodes(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	list := []model.ErrorEpisodeView{{StartedAt: "2026-12-05T01:00:00Z"}, {StartedAt: "2026-12-03T01:00:00Z", EndedAt: "2026-12-03T02:00:00Z"}}
	cases := []struct {
		name      string
		episodes  []model.ErrorEpisodeView
		firstSeen string
		want      bool
	}{
		{"只有一回、第一次出现就是它的开始", list[:1], "2026-12-05T01:00:00Z", false},
		{"只有一回、几天前就见过", list[:1], "2026-11-28T01:00:00Z", true},
		{"两回、比最早那一回还早就见过", list, "2026-11-28T01:00:00Z", true},
		{"两回、第一次出现就是最早那一回", list, "2026-12-03T01:00:00Z", false},
		{"还没有记下的回合、但早就见过", nil, "2026-11-28T01:00:00Z", true},
		{"还没有记下的回合、几分钟前刚出现", nil, "2026-12-05T01:55:00Z", false},
		{"不知道第一次出现的时刻", list[:1], "", false},
	}
	for _, c := range cases {
		if got := recurrenceOf(c.episodes, at("2026-12-05T02:00:00Z"), c.firstSeen); got.SeenBefore != c.want {
			t.Errorf("%s：SeenBefore = %v，期望 %v", c.name, got.SeenBefore, c.want)
		}
	}
}

func TestSampleCommonOf(t *testing.T) {
	sm := func(msg, svc, op string) model.ErrorSampleView {
		return model.ErrorSampleView{Message: msg, RootService: svc, RootOperation: op}
	}
	if got := sampleCommonOf(nil, "checkout", "GET /cart"); got != (model.ErrorSampleCommon{}) {
		t.Errorf("没有样例：%+v", got)
	}
	same := []model.ErrorSampleView{sm("boom", "checkout", "GET /cart"), sm("boom", "checkout", "GET /cart")}
	if got := sampleCommonOf(same, "checkout", "GET /cart"); !got.SameMessage || got.Message != "boom" || !got.SameRequest || got.RootService != "" || got.RootOperation != "" {
		t.Errorf("都一样，根请求就是它自己：%+v", got)
	}
	upstream := []model.ErrorSampleView{sm("boom", "gateway", "GET /shop"), sm("bang", "gateway", "GET /shop")}
	if got := sampleCommonOf(upstream, "checkout", "GET /cart"); got.SameMessage || got.Message != "" || !got.SameRequest || got.RootService != "gateway" || got.RootOperation != "GET /shop" {
		t.Errorf("信息不一样，都是网关的同一个请求：%+v", got)
	}
	mixed := []model.ErrorSampleView{sm("", "gateway", "GET /a"), sm("", "gateway", "GET /b")}
	if got := sampleCommonOf(mixed, "checkout", "GET /cart"); !got.SameMessage || got.Message != "" || got.SameRequest || got.RootOperation != "" {
		t.Errorf("都没有信息，请求不同：%+v", got)
	}
}

// fakeProgress 记下问的是哪起事件、带没带读结论的权限
type fakeProgress struct {
	id  string
	can bool
}

func (f *fakeProgress) ErrorIncident(_ context.Context, id string, can bool) *model.ErrorIncidentView {
	f.id, f.can = id, can
	return &model.ErrorIncidentView{ID: id, SubjectName: "checkout", State: string(aiops.StateIncident), Investigation: model.InvestigationRunning}
}

// 详情里的归纳：有权限时堆栈分好主次、样例说清相同的；没有 traces.read 时只剩不属内容的；事件只在要的时候带、权限原样交下去
func TestDetail_Summaries(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	from := t0.Add(-time.Hour)
	key := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "runtime.boundsError", Operation: "GET /items/{n}"}
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		g := apm.ErrorGroupStat{ErrorGroupKey: key, Count: 4, Traces: 4, FirstAt: from, LastAt: t0, Buckets: []int64{4}}
		for range 2 {
			g.Samples = append(g.Samples, apm.ErrorSample{TraceID: "t1", Timestamp: t0, Message: "index out of range", RootService: "checkout", RootOperation: "GET /items/{n}",
				Stacktrace: "goroutine 1 [running]:\nexample.com/shop/items.at(0x1)\n\t/app/items/items.go:43 +0x1d\nnet/http.HandlerFunc.ServeHTTP(0x1)\n\t/usr/local/go/src/net/http/server.go:2294 +0x29\n"})
		}
		return apm.ErrorGroupsResult{From: from, To: t0, StepSeconds: 3600, Groups: []apm.ErrorGroupStat{g}, ServiceRequests: map[string]int64{"checkout": 100},
			Dimensions: []apm.ErrorDimension{{Field: "pod", Value: "checkout-1", Count: 4}, {Field: "node", Value: "node-a", Count: 4}}}
	}}
	s, r := newTestService(t, agent, t0)
	progress := &fakeProgress{}
	s.SetIncidentProgress(progress)
	ctx, fp := context.Background(), Fingerprint(key)
	if err := r.UpsertGroup(ctx, &database.ErrorGroup{ClusterID: "c1", Fingerprint: fp, Service: "checkout", Namespace: "shop", ErrorType: key.ErrorType, Operation: key.Operation, FirstSeen: t0.Add(-72 * time.Hour), LastSeen: t0}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []database.ErrorGroupEpisode{
		{StartedAt: t0.Add(-72 * time.Hour), EndedAt: t0.Add(-71 * time.Hour), Count: 9, IncidentID: "inc-old"},
		{StartedAt: t0.Add(-30 * time.Minute), Count: 4, IncidentID: "inc-now"},
	} {
		e.ClusterID, e.Fingerprint = "c1", fp
		if err := r.InsertEpisode(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
	q := DetailQuery{ClusterID: "c1", Fingerprint: fp, From: from, To: t0}
	visitor, err := s.Detail(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if visitor.Concentration.Kind != model.ErrorAtOnePod || visitor.Concentration.Node != "node-a" || visitor.Recurrence.Earlier != 1 || visitor.Recurrence.Previous.Count != 9 {
		t.Errorf("访客也看得到归纳：%+v %+v", visitor.Concentration, visitor.Recurrence)
	}
	if visitor.Stack != nil || visitor.SampleCommon != (model.ErrorSampleCommon{}) || visitor.Incident != nil || progress.id != "" {
		t.Errorf("没有权限：不给堆栈与样例里的话；没要事件时不查：%+v %+v %q", visitor.SampleCommon, visitor.Incident, progress.id)
	}
	q.CanReadContent, q.WithIncident, q.CanReadInvestigation = true, true, true
	full, err := s.Detail(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if p := full.Stack.CallPath; len(p.Listed) != 1 || p.Listed[0].Frame != 0 || p.RestOwn != 0 || p.RestLib != 1 {
		t.Errorf("堆栈分主次：%+v", p)
	}
	if !full.SampleCommon.SameMessage || full.SampleCommon.Message != "index out of range" {
		t.Errorf("样例的相同之处：%+v", full.SampleCommon)
	}
	if full.Incident == nil || full.Incident.ID != "inc-now" || !progress.can {
		t.Errorf("挂着的事件：%+v %+v", full.Incident, progress)
	}
	// 给定位到代码的证据带上同一回开始的时刻；没有 traces.read 时不带
	ev, err := s.CodeEvidence(ctx, q)
	if err != nil || !ev.EpisodeStart.Equal(t0.Add(-30*time.Minute)) {
		t.Errorf("这一回开始的时刻：%+v %v", ev.EpisodeStart, err)
	}
	q.CanReadContent = false
	if ev, err = s.CodeEvidence(ctx, q); err != nil || !ev.EpisodeStart.IsZero() {
		t.Errorf("没有权限时不带：%+v %v", ev.EpisodeStart, err)
	}
}
