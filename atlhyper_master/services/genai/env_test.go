package genai

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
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

// 服务下拉的显示由后端定：同名服务两个环境靠环境分开、名字唯一的不标；当前筛的那一项标出来；
// 当前筛的服务这段时间没调用时也列在最后（0 次）
func TestFilterOptions_DistinguishAndSelected(t *testing.T) {
	a := row("t1", "worker", "", "POST /a", t0.Add(time.Hour), 1, 100, 0, 10, 100)
	b := row("t2", "worker", "", "POST /a", t0.Add(2*time.Hour), 1, 200, 0, 20, 100)
	c := row("t3", "gateway", "", "POST /b", t0.Add(3*time.Hour), 1, 200, 0, 20, 100)
	a.Namespace, b.Namespace, c.Namespace = "shop", "shop", "shop"
	a.Environment, b.Environment = "prod", "dev"
	calls := []apm.GenAICallRow{a, a, b, c}
	dev := "dev"
	services, models := filterOptions(calls, model.GenAIUsesFilter{Namespace: "shop", Service: "worker", Env: &dev})
	want := []model.GenAIFilterOption{
		{Name: "worker", Namespace: "shop", Environment: "prod", Calls: 2, DistinguishBy: model.DistinguishEnvironment},
		{Name: "gateway", Namespace: "shop", Calls: 1},
		{Name: "worker", Namespace: "shop", Environment: "dev", Calls: 1, DistinguishBy: model.DistinguishEnvironment, Selected: true},
	}
	if len(services) != len(want) {
		t.Fatalf("%+v", services)
	}
	for i := range want {
		if services[i] != want[i] {
			t.Errorf("第 %d 项：%+v want %+v", i, services[i], want[i])
		}
	}
	for _, m := range models {
		if m.Selected || m.DistinguishBy != "" {
			t.Errorf("没筛模型：%+v", m)
		}
	}

	// 筛的服务这段时间没调用：列在最后、0 次、标为当前
	services, _ = filterOptions(calls, model.GenAIUsesFilter{Namespace: "jobs", Service: "batch"})
	last := services[len(services)-1]
	if last != (model.GenAIFilterOption{Name: "batch", Namespace: "jobs", Selected: true}) {
		t.Errorf("没调用的当前服务：%+v", services)
	}
	// 筛选没带环境（旧链接）：任一环境的第一项标为当前，不另加
	services, _ = filterOptions(calls, model.GenAIUsesFilter{Namespace: "shop", Service: "worker"})
	if len(services) != 3 || !services[0].Selected || services[2].Selected {
		t.Errorf("不带环境：%+v", services)
	}
	// 不筛：都不标
	services, _ = filterOptions(calls, model.GenAIUsesFilter{})
	for _, o := range services {
		if o.Selected {
			t.Errorf("不筛：%+v", o)
		}
	}
}
