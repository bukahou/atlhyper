package cogroup

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func TestOneCauseRule_RoundTrip(t *testing.T) {
	for _, c := range []struct {
		kind   string
		shared *aiops.SharedObject
		source bool
	}{
		{model.CoGroupKindTogether, nil, false},
		{model.CoGroupKindTogether, &aiops.SharedObject{Kind: aiops.SharedNode, Name: "node-1"}, false},
		{model.CoGroupKindEntry, &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel"}, true},
		{model.CoGroupKindDependency, &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "mysql:shop|main"}, true},
		{model.CoGroupKindDependency, &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "redis", Address: "cache.shop"}, true},
		{model.CoGroupKindTogether, &aiops.SharedObject{Kind: aiops.SharedExternal, Name: "pay.example.net"}, false},
	} {
		rule := OneCauseRule(c.kind, c.shared)
		if KindOf(rule) != c.kind || !IsOneCauseRule(rule) {
			t.Errorf("%s 写成 %q，读回 %q", c.kind, rule, KindOf(rule))
		}
		got := SharedOf(rule)
		if (got == nil) != (c.shared == nil) || got != nil && (got.Kind != c.shared.Kind || got.Namespace != c.shared.Namespace || got.Name != c.shared.Name || got.Address != c.shared.Address || got.Source != c.source) {
			t.Errorf("%q 读回 %+v", rule, got)
		}
	}
	for _, rule := range []string{"", ReplicaRule("shop", "shop/deployment/api", "restarts", "Error", "api"), NodeRule("node-1"), "detector:probe_unreachable"} {
		if IsOneCauseRule(rule) || SharedOf(rule) != nil {
			t.Errorf("%q 不是这几种", rule)
		}
	}
}

// 几个入口先自成一组，后来看出是组件断了：都改归过去；之后再打不开的入口也直接进这一组；代表等一会儿再调查，组员不调查
func TestTracker_Gather(t *testing.T) {
	tr, at := NewTracker(), time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	entry := func(id string, late time.Duration) *Change {
		return tr.Observe(Opened{IncidentID: id, ClusterID: "east", Rule: "detector:probe_unreachable", Subject: "shop/ingress/" + id, OpenedAt: at.Add(late)})
	}
	entry("a", 0)
	entry("b", time.Second)
	if c := entry("c", 2*time.Second); c == nil || c.GroupID != "a" {
		t.Fatalf("三个入口该自成一组：%+v", c)
	}
	rule := OneCauseRule(model.CoGroupKindEntry, &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel"})
	if got := tr.Gather("tunnel", rule, []string{"a", "b", "c", "tunnel"}, at.Add(time.Minute)); len(got) != 4 {
		t.Fatalf("改了 %v", got)
	}
	if got := tr.Gather("tunnel", rule, []string{"a", "b", "c", "tunnel"}, at.Add(2*time.Minute)); got != nil {
		t.Errorf("没变也算改了：%v", got)
	}
	if c := entry("d", time.Minute+5*time.Second); c == nil || c.GroupID != "tunnel" {
		t.Errorf("后来的入口该直接进这一组：%+v", c)
	}
	if h := tr.Hold("tunnel"); !h.Representative || h.Kind != model.CoGroupKindEntry || !h.Until.Equal(at.Add(time.Minute+oneCauseWait)) {
		t.Errorf("代表：%+v", h)
	}
	if h := tr.Hold("a"); h.Representative || h.GroupID != "tunnel" || !h.Until.IsZero() {
		t.Errorf("组员：%+v", h)
	}
	if got := tr.Gather("tunnel", OneCauseRule(model.CoGroupKindTogether, nil), []string{"a", "b", "c", "tunnel"}, at.Add(3*time.Minute)); len(got) != 4 {
		t.Errorf("换了一种，全部都算改了：%v", got)
	}
}
