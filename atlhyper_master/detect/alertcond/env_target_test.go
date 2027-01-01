package alertcond

import (
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 同名服务两个环境（同一个服务命名空间）
func twoEnvServices() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Name: "checkout", Namespace: "shop", Environment: "prod", RPS: 10, SuccessRate: 0.5, P95Ms: 900},
		{Name: "checkout", Namespace: "shop", Environment: "dev", RPS: 2, SuccessRate: 1, P95Ms: 100},
	}}}
}

// 不带环境的旧条件：各环境都算，每个环境一个读数（阳性对照，与以前一样）；带了环境的只算那个环境
func TestServiceReadings_Env(t *testing.T) {
	snap := twoEnvServices()
	all := serviceReadings(snap, model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout"}, "service.p95")
	if len(all) != 2 {
		t.Fatalf("不带环境：各环境一个读数：%+v", all)
	}
	dev := "dev"
	only := serviceReadings(snap, model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout", Env: &dev}, "service.p95")
	if len(only) != 1 || only[0].entityKey != aiops.ServiceKey("shop", "checkout", "dev") || only[0].value != 100 {
		t.Errorf("带环境：只算 dev：%+v", only)
	}
	// 流量全停、只在最近一小时的曲线里：同样只算这个环境
	snap.OTel.APMServices = nil
	snap.OTel.APMTimeSeries = []cluster.APMServiceTimeSeries{
		{ServiceName: "checkout", Namespace: "shop", Environment: "prod", Points: []cluster.APMTimePoint{{}}},
		{ServiceName: "checkout", Namespace: "shop", Environment: "dev", Points: []cluster.APMTimePoint{{}}},
	}
	if rs := serviceReadings(snap, model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout", Env: &dev}, "service.rps"); len(rs) != 1 || rs[0].entityKey != aiops.ServiceKey("shop", "checkout", "dev") {
		t.Errorf("没有请求时按曲线：只算 dev：%+v", rs)
	}
	if rs := serviceReadings(snap, model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout"}, "service.rps"); len(rs) != 2 {
		t.Errorf("不带环境、没有请求：各环境一个：%+v", rs)
	}
}

// 外面的机器没有声音了，跑在上面的服务不知道有没有请求：⛔ 不当成一个都没有；机器好好的，没有请求就是 0
func TestServiceReadings_MachineWentQuiet(t *testing.T) {
	ref := apm.ServiceRef{Namespace: "_outside", Name: "ledger"}
	for quiet, want := range map[bool]int{true: 0, false: 1} {
		snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
			APMTimeSeries:   []cluster.APMServiceTimeSeries{{ServiceName: ref.Name, Namespace: ref.Namespace, Points: []cluster.APMTimePoint{{}}}},
			OutsideServices: []cluster.OutsideService{{ServiceRef: ref, Machines: []string{"docker-01"}, MachineQuiet: quiet}},
		}}
		if rs := serviceReadings(snap, model.ConditionTarget{Kind: "service", Namespace: ref.Namespace, Name: ref.Name}, "service.rps"); len(rs) != want {
			t.Errorf("机器没有声音 = %t：读数 %+v，要 %d 个", quiet, rs, want)
		}
	}
}

// 库里存的目标 JSON：以前存的（没有 env）读出来 = 各环境都算；带 env 的原样读回（空串 = 只算没报环境的）
func TestConditionTarget_EnvJSON(t *testing.T) {
	var old model.ConditionTarget
	if err := json.Unmarshal([]byte(`{"kind":"service","namespace":"shop","name":"checkout"}`), &old); err != nil || old.Env != nil {
		t.Errorf("旧目标：%+v %v", old, err)
	}
	b, _ := json.Marshal(old)
	if string(b) != `{"kind":"service","namespace":"shop","name":"checkout"}` {
		t.Errorf("不带环境的目标写回去与以前逐字相同：%s", b)
	}
	var none model.ConditionTarget
	_ = json.Unmarshal([]byte(`{"kind":"service","namespace":"shop","name":"checkout","env":""}`), &none)
	if none.Env == nil || *none.Env != "" {
		t.Errorf("只算没报环境的：%+v", none)
	}
}
