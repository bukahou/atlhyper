package insight

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

func view(name string, tone model.Tone, code string, memPct float64) model.NodeMetricsView {
	return model.NodeMetricsView{
		NodeMetrics: metrics.NodeMetrics{NodeName: name, Memory: metrics.NodeMemory{UsagePct: memPct}},
		Status:      model.ViewStatus{Tone: tone, Code: code},
	}
}

func okViews() []model.NodeMetricsView {
	out := []model.NodeMetricsView{}
	for _, n := range []string{"node-01", "node-02", "node-03", "node-04", "node-05", "node-06"} {
		out = append(out, view(n, model.ToneOK, model.NodeStatusOK, 54))
	}
	return out
}

// node-03 的一块盘响应变慢（原型两种状态都有这一句）
func slowDiskHealth() *model.HardwareHealthResponse {
	return &model.HardwareHealthResponse{Issues: []model.HardwareIssue{
		{NodeName: "node-03", Part: model.HardwarePartDiskAwait, Status: model.HardwareWarn, Device: "sdb"},
	}}
}

func summary(total, online int) *model.InfraSummary {
	return &model.InfraSummary{NodeUsage: model.NodeUsageOf(metrics.Summary{TotalNodes: total, OnlineNodes: online, AvgCPUPct: 18.04, AvgMemPct: 54})}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInfraInsight_Calm(t *testing.T) {
	got := infraInsight(infraInput{summary: summary(6, 6), views: okViews(), health: slowDiskHealth()})
	if got.Tone != model.ToneWarn {
		t.Errorf("硬件要注意时是 warn：%s", got.Tone)
	}
	if h := asJSON(t, got.Headline); h != `{"code":"infra.attention","params":{"total":6}}` {
		t.Errorf("硬件要注意时不只说资源充裕：%s", h)
	}
	if d := asJSON(t, got.Detail); d != `[{"code":"infra.hardware","params":{"node":"node-03","part":"disk_await"}},{"code":"infra.usage","params":{"cpuPct":18,"memoryPct":54}}]` {
		t.Errorf("要留意的先说：%s", d)
	}
	if a := asJSON(t, got.Actions); a != `[{"code":"view_capacity","target":{"kind":"capacity","ref":""}}]` {
		t.Errorf("actions %s", a)
	}
}

// 集群底层写着「留意」时，顶上那句不只说资源充裕：说几项、先看哪一项（重的在前）；丢包比平时多也算
func TestInfraInsight_PlatformAttention(t *testing.T) {
	calm := infraInput{summary: summary(6, 6), views: okViews(), health: &model.HardwareHealthResponse{}}
	if got := infraInsight(calm); got.Headline.Code != phrases.CodeInfraOK || got.Tone != model.ToneOK {
		t.Errorf("都没事：%+v", got)
	}
	fine := calm
	fine.platform = &model.PlatformHealth{Tone: model.ToneUnknown, Rows: []model.PlatformRow{{Key: model.PlatformRowDNS, Tone: model.ToneUnknown}}, Drops: &model.PlatformDrops{Tone: model.ToneOK}}
	if got := infraInsight(fine); got.Headline.Code != phrases.CodeInfraOK {
		t.Errorf("只是不知道的不算要留意：%+v", got.Headline)
	}
	drops := calm
	drops.platform = &model.PlatformHealth{Tone: model.ToneOK, Rows: []model.PlatformRow{{Key: model.PlatformRowEtcd, Tone: model.ToneOK}}, Drops: &model.PlatformDrops{Tone: model.ToneWarn}}
	got := infraInsight(drops)
	if got.Headline.Code != phrases.CodeInfraAttention || got.Tone != model.ToneWarn || got.Detail[0].Code != phrases.CodeInfraPlatform || got.Detail[0].Params["platformRow"] != "drops" || got.Detail[0].Params["count"] != 1 {
		t.Errorf("丢包比平时多：%s %+v %+v", got.Tone, got.Headline, got.Detail)
	}
	down := calm
	down.platform = &model.PlatformHealth{Tone: model.ToneCrit, Rows: []model.PlatformRow{{Key: model.PlatformRowDiskWrite, Tone: model.ToneWarn}, {Key: model.PlatformRowEtcd, Tone: model.ToneCrit}}}
	got = infraInsight(down)
	if got.Tone != model.ToneCrit || got.Detail[0].Params["platformRow"] != model.PlatformRowEtcd || got.Detail[0].Params["count"] != 2 {
		t.Errorf("出事的先说：%s %+v", got.Tone, got.Detail)
	}
}

// 温度偏高：写多少度、比别的节点高多少；没有别的节点可比时只写多少度
func TestInfraInsight_Temperature(t *testing.T) {
	deg, above := 78.4, 24.0
	in := infraInput{summary: summary(6, 6), views: okViews(), health: &model.HardwareHealthResponse{Issues: []model.HardwareIssue{
		{NodeName: "node-02", Part: model.HardwarePartCPUTemp, Status: model.HardwareWarn, Value: &deg, Unit: "celsius", AboveOthers: &above}}}}
	if d := asJSON(t, infraInsight(in).Detail[0]); d != `{"code":"infra.hardware_temp_above","params":{"above":24,"celsius":78.4,"device":"","node":"node-02","part":"cpu_temp","probe":""}}` {
		t.Errorf("%s", d)
	}
	in.health.Issues[0].AboveOthers = nil
	if d := asJSON(t, infraInsight(in).Detail[0]); d != `{"code":"infra.hardware_temp","params":{"celsius":78.4,"device":"","node":"node-02","part":"cpu_temp","probe":""}}` {
		t.Errorf("%s", d)
	}
}

func TestInfraInsight_MemoryTight(t *testing.T) {
	views := okViews()
	views[5] = view("node-06", model.ToneCrit, model.NodeStatusMemoryTight, 93.04)
	views[2] = view("node-03", model.ToneWarn, model.NodeStatusDisk, 50)
	got := infraInsight(infraInput{summary: summary(6, 6), views: views, health: slowDiskHealth(), topRestart: &podRestart{name: "inventory-db-0", restarts: 6}})
	if got.Tone != model.ToneCrit {
		t.Errorf("tone %s", got.Tone)
	}
	if h := asJSON(t, got.Headline); h != `{"code":"infra.memory_tight","params":{"node":"node-06","total":6}}` {
		t.Errorf("内存 crit 先于磁盘 warn：%s", h)
	}
	if d := asJSON(t, got.Detail); d != `[{"code":"infra.node_memory","params":{"pct":93}},{"code":"infra.pod_restarting","params":{"pod":"inventory-db-0","restarts":6}},{"code":"infra.hardware","params":{"node":"node-03","part":"disk_await"}}]` {
		t.Errorf("detail %s", d)
	}
	if len(got.Actions) != 2 || got.Actions[0].Code != phrases.ActionViewNode || got.Actions[0].Target.Ref != "node-06" {
		t.Errorf("actions %+v", got.Actions)
	}
}

func TestInfraInsight_OfflineAndUnknown(t *testing.T) {
	views := okViews()
	views[0] = view("node-01", model.ToneUnknown, model.NodeStatusUnknown, 0)
	got := infraInsight(infraInput{summary: summary(6, 5), views: views, health: &model.HardwareHealthResponse{}})
	if got.Tone != model.ToneCrit || got.Headline.Code != phrases.CodeInfraOffline || got.Headline.Params["offline"] != 1 {
		t.Errorf("离线：%+v", got)
	}
	last := got.Detail[len(got.Detail)-1]
	if last.Code != phrases.CodeInfraNodesNoData || last.Params["count"] != 1 {
		t.Errorf("没有读数的节点要说出来：%+v", got.Detail)
	}
}

type fakeInfra struct {
	summaryErr error
	pods       []cluster.Pod
	views      []model.NodeMetricsView
	podsAsked  string
}

func (f *fakeInfra) GetInfraSummary(context.Context, string) (*model.InfraSummary, error) {
	return summary(6, 6), f.summaryErr
}
func (f *fakeInfra) ListNodeMetricsViews(context.Context, string) ([]model.NodeMetricsView, error) {
	return f.views, nil
}
func (f *fakeInfra) GetHardwareHealth(context.Context, string) (*model.HardwareHealthResponse, error) {
	return &model.HardwareHealthResponse{}, nil
}
func (f *fakeInfra) GetPods(_ context.Context, _ string, opts model.PodQueryOpts) ([]cluster.Pod, error) {
	f.podsAsked = opts.NodeName
	return f.pods, nil
}

func TestService_Build(t *testing.T) {
	views := okViews()
	views[5] = view("node-06", model.ToneCrit, model.NodeStatusMemoryTight, 93)
	src := &fakeInfra{views: views, pods: []cluster.Pod{
		{Summary: cluster.PodSummary{Name: "a"}, Status: cluster.PodStatus{Restarts: 1}},
		{Summary: cluster.PodSummary{Name: "inventory-db-0"}, Status: cluster.PodStatus{Restarts: 6}},
	}}
	s := NewInsightService(Sources{Infra: src})
	got, err := s.Build(context.Background(), Request{Scope: phrases.ScopeInfra, ClusterID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Scope != phrases.ScopeInfra || src.podsAsked != "node-06" || got.Detail[1].Params["pod"] != "inventory-db-0" {
		t.Errorf("取吃紧节点上重启最多的 Pod：%+v（问的节点 %s）", got, src.podsAsked)
	}

	if _, err := s.Build(context.Background(), Request{Scope: "nope"}); !errors.Is(err, ErrUnknownScope) {
		t.Errorf("未知 scope：%v", err)
	}
	src.summaryErr = model.ErrSnapshotNotReady
	if _, err := s.Build(context.Background(), Request{Scope: phrases.ScopeInfra}); !errors.Is(err, ErrNotReady) {
		t.Errorf("数据没就绪：%v", err)
	}
	if len(s.rules) != 2 || NewInsightService(Sources{}).rules == nil {
		t.Errorf("rules %v", s.rules)
	}
}

// 头一分钟 CPU 还没有数、内存有：不说「没有节点读数」，也不说「资源充裕」
func TestInfraInsight_CPUPending(t *testing.T) {
	two, mem := 2, 61.0
	got := infraInsight(infraInput{summary: &model.InfraSummary{NodeUsage: model.NodeUsage{TotalNodes: &two, OnlineNodes: &two, AvgMemPct: &mem}, CPUPending: true}, health: &model.HardwareHealthResponse{}})
	if got.Tone != model.ToneUnknown || got.Headline.Code != phrases.CodeInfraCPUPending || len(got.Detail) != 0 {
		t.Errorf("%+v", got)
	}
}

// 没有节点读数：说不知道，⛔ 不拿 0 判成「资源充裕」、不写「CPU 用了 0%」。集群底层、硬件那几句照说；
// K8s 说有节点没就绪时照样先说离线；连有几台都不知道时也不说「0 个节点都在线」
func TestInfraInsight_NoNodeReadings(t *testing.T) {
	two, one := 2, 1
	none := func(total, online *int) infraInput {
		return infraInput{summary: &model.InfraSummary{NodeUsage: model.NodeUsage{TotalNodes: total, OnlineNodes: online}}, health: &model.HardwareHealthResponse{}}
	}
	got := infraInsight(none(&two, &two))
	if got.Tone != model.ToneUnknown || got.Headline.Code != phrases.CodeInfraNoReadings || len(got.Detail) != 0 {
		t.Errorf("没有读数：%+v", got)
	}
	// 各台节点上装了 Agent 却一次都没送到：换一句，说多半是送不到
	overdue := none(&two, &one)
	overdue.summary.NodeMetricsOverdue = true
	if got = infraInsight(overdue); len(got.Detail) != 1 || got.Detail[0].Code != phrases.CodeInfraAgentsUnheard {
		t.Errorf("有一台没就绪，Agent 也没送到：%+v", got)
	}
	overdue = none(&two, &two)
	overdue.summary.NodeMetricsOverdue = true
	if got = infraInsight(overdue); got.Headline.Code != phrases.CodeInfraAgentsUnheard || len(got.Detail) != 0 {
		t.Errorf("Agent 没送到：%+v", got)
	}
	if got = infraInsight(none(nil, nil)); got.Headline.Code != phrases.CodeInfraNoReadings {
		t.Errorf("有几台都不知道：%+v", got)
	}
	if got = infraInsight(none(&two, &one)); got.Tone != model.ToneCrit || got.Headline.Code != phrases.CodeInfraOffline || len(got.Detail) != 1 || got.Detail[0].Code != phrases.CodeInfraNoReadings {
		t.Errorf("有一台没就绪，读数也没有：%+v", got)
	}
	in := none(&two, &two)
	in.platform = &model.PlatformHealth{Tone: model.ToneCrit, Rows: []model.PlatformRow{{Key: model.PlatformRowEtcd, Tone: model.ToneCrit}}}
	if got = infraInsight(in); got.Tone != model.ToneCrit || got.Headline.Code != phrases.CodeInfraNoReadings || got.Detail[0].Code != phrases.CodeInfraPlatform {
		t.Errorf("底层出事照说：%+v", got)
	}
}
