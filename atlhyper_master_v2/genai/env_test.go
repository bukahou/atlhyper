package genai

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// 同名服务、同一个命名空间、同一种用途在两个环境：用途与下拉各分两项，按环境筛只算那一个；
// 没报环境的（旧版 Agent）与以前一样只有一项（阳性对照）
func TestBuildUses_Environment(t *testing.T) {
	a := row("t1", "worker", "", "POST /a", t0.Add(time.Hour), 1, 100, 0, 10, 100)
	b := row("t2", "worker", "", "POST /a", t0.Add(2*time.Hour), 1, 200, 0, 20, 100)
	a.Namespace, b.Namespace = "shop", "shop"
	a.Environment, b.Environment = "prod", "dev"
	list := &apm.GenAICallList{Calls: []apm.GenAICallRow{a, b}}
	daily := []apm.GenAIDailyUsage{
		{Day: t0, Service: "worker", Namespace: "shop", Environment: "prod", EntrySpan: "POST /a", Calls: 1, Tokens: 110},
		{Day: t0, Service: "worker", Namespace: "shop", Environment: "dev", EntrySpan: "POST /a", Calls: 1, Tokens: 220},
	}
	u := BuildUses(list, daily, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC)
	if len(u.Items) != 2 || len(u.Services) != 2 || len(u.Daily.Series) != 2 {
		t.Fatalf("两个环境分开：用途 %+v 下拉 %+v 每天 %+v", u.Items, u.Services, u.Daily.Series)
	}
	for _, it := range u.Items {
		if it.Use.Environment == "" {
			t.Errorf("用途带环境：%+v", it.Use)
		}
	}
	dev := "dev"
	only := BuildUses(list, daily, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{Namespace: "shop", Service: "worker", Env: &dev}, time.UTC)
	if only.Summary.Calls != 1 || len(only.Daily.Series) != 1 || only.Daily.Series[0].Use.Environment != "dev" {
		t.Errorf("只看 dev：%+v %+v", only.Summary, only.Daily.Series)
	}
	if got := BuildCallList(list, model.GenAICallsFilter{Env: &dev}, 50); len(got.Items) != 1 || got.Items[0].TraceID != "t2" {
		t.Errorf("最近的调用按环境：%+v", got.Items)
	}

	a.Environment, b.Environment = "", ""
	old := BuildUses(&apm.GenAICallList{Calls: []apm.GenAICallRow{a, b}}, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC)
	if len(old.Items) != 1 || len(old.Services) != 1 || old.Services[0] != (model.GenAIFilterOption{Name: "worker", Namespace: "shop", Calls: 2}) {
		t.Errorf("没报环境：与以前一样一项：%+v %+v", old.Items, old.Services)
	}
}
