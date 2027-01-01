package core

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// withEnv 把快照里的服务（服务清单、拓扑节点与边）标上环境：模拟服务实体键带上环境之后同一批服务的样子
func withEnv(snap *cluster.ClusterSnapshot, env string) *cluster.ClusterSnapshot {
	otel := snap.OTel
	for i := range otel.APMServices {
		otel.APMServices[i].Environment = env
	}
	ids := map[string]string{}
	for i := range otel.APMTopology.Nodes {
		n := &otel.APMTopology.Nodes[i]
		n.Environment = env
		old := n.Id
		n.Id = n.Id + "@" + env
		ids[old] = n.Id
	}
	for i := range otel.APMTopology.Edges {
		e := &otel.APMTopology.Edges[i]
		e.Source, e.Target = ids[e.Source], ids[e.Target]
	}
	return snap
}

// recordTransitions 记下每一次事件变化（种类、主体、是否「对象已删除」）
func recordTransitions(m *mergeEngine) *[]aiops.IncidentTransition {
	var out []aiops.IncidentTransition
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) { out = append(out, tr) })
	return &out
}

// 换键之前开的事件（主体是不带环境的旧键）在换键之后：不被当成对象已删除进恢复观察，新键不另开一起，
// 事件照旧在旧键上走；那起事件之外的服务换成新键
func TestServiceKeyChange_InFlightIncidentStaysOnLegacyKey(t *testing.T) {
	m := newMergeEngine(t)
	m.clock = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m.engine.now = func() time.Time { return m.clock }
	transitions := recordTransitions(m)
	const legacy = "shop/service/gateway"
	for range 4 {
		m.round(t, mergeSnap(""))
	}
	if !containsString(m.createdSubjects(), legacy) {
		t.Fatalf("换键之前应在旧键上开了事件：%v", m.createdSubjects())
	}
	id := m.sm.OpenIncidentOf(mergeCluster, legacy)
	before := len(*transitions)

	for range 6 { // 超过「对象已删除」的 2 分钟
		m.round(t, withEnv(mergeSnap(""), "dev"))
	}
	if got := m.sm.OpenIncidentOf(mergeCluster, legacy); got != id {
		t.Fatalf("旧键上的事件应接着走：%q，want %q（状态 %v）", got, id, m.sm.GetEntry(mergeCluster, legacy))
	}
	for _, tr := range (*transitions)[before:] {
		if tr.SubjectGone {
			t.Errorf("不应按对象已删除处理：%+v", tr)
		}
		if tr.Kind == aiops.TransitionCreated && tr.SubjectKey == "shop/service/gateway@dev" {
			t.Errorf("新键不应另开一起：%+v", tr)
		}
	}
	if m.baselineCount("shop/service/gateway@dev", "apm_rps") == 0 {
		t.Error("新键的基线从零学起")
	}
	if containsString(m.riskKeys(), legacy) {
		t.Errorf("旧键不再是实体（实体是带环境的新键，只是并到旧键的主体上）：%v", m.riskKeys())
	}
}

// 新键基线没学完时并过去的主体不确认回落；学完或超过上限后照常
func TestLegacyServiceSubjects_Alias(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sm := fakeOpen{"c1|shop/service/gateway": "inc-1"}
	learning := fakeStates{}
	var l legacyServiceSubjects
	risks := map[string]*aiops.EntityRisk{
		"shop/service/gateway@dev":  {},
		"shop/service/checkout@dev": {},
		"ops/service/legacy":        {},
	}
	subjects := map[string]string{}
	re := l.alias("c1", risks, subjects, sm, learning, now)
	if subjects["shop/service/gateway@dev"] != "shop/service/gateway" || len(subjects) != 1 {
		t.Fatalf("只并旧键有没结束事件的：%v", subjects)
	}
	if !re["shop/service/gateway"] {
		t.Fatalf("新键基线没学完应标上：%v", re)
	}
	// 基线学完
	warm := fakeStates{"shop/service/gateway@dev": int64(aiops.ColdStartMinCount) + 1}
	if re := l.alias("c1", risks, map[string]string{}, sm, warm, now.Add(time.Minute)); re["shop/service/gateway"] {
		t.Error("学完之后不再标")
	}
	// 超过上限
	if re := l.alias("c1", risks, map[string]string{}, sm, learning, now.Add(relearnHoldMax+time.Minute)); re["shop/service/gateway"] {
		t.Error("超过上限之后不再标")
	}
	// 那起事件结束：不再并
	subjects = map[string]string{}
	l.alias("c1", risks, subjects, fakeOpen{}, learning, now)
	if len(subjects) != 0 {
		t.Errorf("事件结束后不再并：%v", subjects)
	}
}

type fakeOpen map[string]string

func (f fakeOpen) OpenIncidentOf(clusterID, subjectKey string) string {
	return f[clusterID+"|"+subjectKey]
}

func (f fakeOpen) OpenSubjects(clusterID string) []string {
	var out []string
	for k := range f {
		if c, key, _ := strings.Cut(k, "|"); c == clusterID {
			out = append(out, key)
		}
	}
	return out
}

// fakeStates 实体 → 各项基线的点数（没列的实体没有基线）
type fakeStates map[string]int64

func (f fakeStates) GetStates(_, entityKey string) *aiops.EntityBaseline {
	n, ok := f[entityKey]
	if !ok {
		return nil
	}
	return &aiops.EntityBaseline{EntityKey: entityKey, States: []*aiops.BaselineState{{MetricName: "apm_rps", Count: n}}}
}

// 反方向：这一轮认不出环境的服务实体（闲了很久、主控刚重启）并到这个服务名唯一一起带环境、没结束的事件上；有几起时不并
func TestLegacyServiceSubjects_ReverseAlias(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var l legacyServiceSubjects
	risks := map[string]*aiops.EntityRisk{"shop/service/gateway": {}, "shop/service/checkout": {}}
	subjects := map[string]string{}
	sm := fakeOpen{"c1|shop/service/gateway@dev": "inc-1", "c1|shop/service/checkout@dev": "inc-2", "c1|shop/service/checkout@prod": "inc-3"}
	l.alias("c1", risks, subjects, sm, fakeStates{}, now)
	if subjects["shop/service/gateway"] != "shop/service/gateway@dev" {
		t.Errorf("并到唯一一起：%v", subjects)
	}
	if _, ok := subjects["shop/service/checkout"]; ok {
		t.Errorf("有几起时不并：%v", subjects)
	}
}

// 服务闲下来（不在服务清单里）：K8s Service 的实体按主控记下的环境认，键不变回不带环境的，基线不丢
func TestServiceKeyChange_IdleServiceKeepsEnvKey(t *testing.T) {
	m := newMergeEngine(t)
	m.clock = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m.engine.now = func() time.Time { return m.clock }
	known := []apm.KnownServiceEnv{
		{Namespace: "shop", Name: "gateway", Environment: "dev", K8sNamespace: "shop"},
		{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop"},
	}
	for range 3 {
		snap := withEnv(mergeSnap(""), "dev")
		snap.OTel.KnownServiceEnvs = known
		m.round(t, snap)
	}
	before := m.baselineCount("shop/service/checkout@dev", "apm_rps")
	idle := withEnv(mergeSnap(""), "dev")
	idle.OTel.APMServices, idle.OTel.APMTopology = nil, nil
	idle.OTel.KnownServiceEnvs = known
	for range 3 {
		m.round(t, idle)
	}
	keys := m.riskKeys()
	if !containsString(keys, "shop/service/checkout@dev") || containsString(keys, "shop/service/checkout") {
		t.Errorf("闲下来时实体键不变：%v", keys)
	}
	if got := m.baselineCount("shop/service/checkout@dev", "apm_rps"); got != before {
		t.Errorf("基线不丢：闲之前 %d 轮，现在 %d", before, got)
	}
}

// 不报命名空间的服务换键（default → 占位）那一刻：记成 default 的旧键有没结束的事件时并过去，事件照旧在旧键上走
func TestLegacyServiceSubjects_NoNamespaceAlias(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var l legacyServiceSubjects
	risks := map[string]*aiops.EntityRisk{"_none/service/batch-job": {}, "_none/service/other": {}}
	subjects := map[string]string{}
	l.alias("c1", risks, subjects, fakeOpen{"c1|default/service/batch-job": "inc-1"}, fakeStates{}, now)
	if subjects["_none/service/batch-job"] != "default/service/batch-job" || len(subjects) != 1 {
		t.Errorf("并到旧键：%v", subjects)
	}
}

// 一个服务自己补报环境时（服务的命名空间不变、只多出环境，主控自己这次就是这样）：换键前开的事件接着走；
// 对照：服务的命名空间也变了（按标准改名）的不并——改名后是另一个身份，旧键上的事件按对象已删除走
func TestLegacyServiceSubjects_EnvAddedVsRenamed(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	sm := fakeOpen{"c1|shop-dev/service/gateway": "inc-1", "c1|shop-dev/service/checkout": "inc-2"}
	var l legacyServiceSubjects
	risks := map[string]*aiops.EntityRisk{
		aiops.ServiceKey("shop-dev", "gateway", "dev"): {}, // 只多出环境
		aiops.ServiceKey("shop", "checkout", "dev"):    {}, // 命名空间也变了
	}
	subjects := map[string]string{}
	l.alias("c1", risks, subjects, sm, fakeStates{}, now)
	if subjects[aiops.ServiceKey("shop-dev", "gateway", "dev")] != "shop-dev/service/gateway" {
		t.Errorf("只多出环境：并到旧键上没结束的事件，%v", subjects)
	}
	if _, ok := subjects[aiops.ServiceKey("shop", "checkout", "dev")]; ok {
		t.Errorf("命名空间也变了：不并，%v", subjects)
	}
}
