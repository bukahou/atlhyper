package actions

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// slowSnapElsewhere 同 slowSnap，但服务报的命名空间（shop）与它跑在的 K8s 命名空间（data）不同，环境 prod
func slowSnapElsewhere() suggestInput {
	in := slowInput()
	in.Snap.OTel.APMServices = []apm.APMService{{Name: "db", Namespace: "shop", Environment: "prod", K8sNamespace: "data", WorkloadKind: "Deployment", WorkloadName: "db", P99Ms: 320, SpanCount: 100}}
	in.Namespace = "shop"
	prod := "prod"
	in.Env = &prod
	in.RootCause = "shop/service/" + apm.EncodeServiceName("db", "prod")
	return in
}

// 服务的命名空间与 K8s 落点不同：方案的对象是 K8s 里的工作负载（命名空间是落点），服务的身份（命名空间、环境）另记；
// 对象键是事件里这个服务的键（带环境）；事件成员里的 Pod 按 K8s 命名空间认
func TestShouldSuggest_ServiceNamespaceDiffersFromK8s(t *testing.T) {
	out, ok := shouldSuggest(slowSnapElsewhere())
	if !ok {
		t.Fatal("应建议")
	}
	c := out.change
	if c.Target.Namespace != "data" || c.Target.Name != "db" || c.Pod != "db-b" {
		t.Errorf("对象按 K8s 落点、成员里的 Pod 优先：%+v", c)
	}
	if c.ServiceNamespace == nil || *c.ServiceNamespace != "shop" || c.Environment == nil || *c.Environment != "prod" {
		t.Errorf("服务的身份：%+v", c)
	}
	if want := "shop/service/" + apm.EncodeServiceName("db", "prod"); c.EntityKey() != want {
		t.Errorf("对象键：%s want %s", c.EntityKey(), want)
	}
	if err := c.Validate(); err != nil {
		t.Errorf("合格：%v", err)
	}
}

// 执行：按服务的身份（命名空间、环境）认 Pod 与抓
func TestCapture_UsesServiceIdentity(t *testing.T) {
	h, profiles := captureHarness(t)
	out, _ := shouldSuggest(slowSnapElsewhere())
	p, err := h.svc.ProposeProfile(context.Background(), "c1", "inc-1", out.change, slowReason())
	if err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
	h.approveAndWait(t, p.ID)
	if len(profiles.captured) != 1 {
		t.Fatalf("%+v", profiles.captured)
	}
	if r := profiles.captured[0]; r.Namespace != "shop" || r.Service != "db" || r.Environment == nil || *r.Environment != "prod" {
		t.Errorf("抓的请求按服务的身份：%+v", r)
	}
	// 结果带上剖析记下的服务身份（页面「看剖析」按它去服务详情，不按 K8s 落点）
	got, _ := h.svc.Get(context.Background(), p.ID)
	if got.Result == nil || got.Result.Namespace != "shop" || got.Result.Service != "db" || got.Result.Environment == nil || *got.Result.Environment != "prod" {
		t.Errorf("结果：%+v", got.Result)
	}
}

// 阳性对照：加这两项之前建好、还没执行的方案（JSON 里没有 serviceNamespace、environment，Target.Namespace 是服务的命名空间）
// 读回来照旧能执行：按 Target.Namespace 认、不分环境；对象键与以前逐字相同
func TestCapture_PlanFromBefore(t *testing.T) {
	var old model.PlanChange
	if err := json.Unmarshal([]byte(`{"kind":"capture_profile","target":{"kind":"Deployment","namespace":"data","name":"db"},"service":"db","pod":"db-a","profileKind":"goroutine"}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.EntityKey() != "data/service/db" {
		t.Errorf("旧方案的对象键：%s", old.EntityKey())
	}
	if ns, env := old.ProfileService(); ns != "data" || env != nil {
		t.Errorf("旧方案按 Target 的命名空间、不分环境：%s %v", ns, env)
	}
	h, profiles := captureHarness(t)
	p, err := h.svc.ProposeProfile(context.Background(), "c1", "inc-1", old, slowReason())
	if err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanSucceeded {
		t.Fatalf("%+v", got.Steps)
	}
	if r := profiles.captured[0]; r.Namespace != "data" || r.Environment != nil || r.Pod != "db-a" {
		t.Errorf("旧方案照旧执行：%+v", r)
	}
}

// 环境进键之前为这起事件这个服务建过的方案（键不带环境）：上线后同一起事件再判到它时当同一个，不另建
func TestCapture_ProposeOnceAcrossEnvKey(t *testing.T) {
	h, _ := captureHarness(t)
	ctx := context.Background()
	old := captureChange("db-a") // data/service/db
	p, _ := h.svc.ProposeProfile(ctx, "c1", "inc-1", old, slowReason())
	withEnv := captureChange("db-a")
	ns, prod := "data", "prod"
	withEnv.ServiceNamespace, withEnv.Environment = &ns, &prod
	again, err := h.svc.ProposeProfile(ctx, "c1", "inc-1", withEnv, slowReason())
	if err != nil || again == nil || again.ID != p.ID {
		t.Errorf("同一个：%+v %v", again, err)
	}
}

// 只有 capture_profile 能带服务的命名空间与环境
func TestPlanChange_ServiceIdentityOnlyForCapture(t *testing.T) {
	ns := "shop"
	r := int32(2)
	c := model.PlanChange{Kind: model.ChangeScale, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Replicas: &r, ServiceNamespace: &ns}
	if c.Validate() == nil {
		t.Error("scale 带 serviceNamespace 应不合格")
	}
}
