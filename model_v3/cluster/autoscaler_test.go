package cluster

import (
	"encoding/json"
	"testing"
)

func TestHPAFor(t *testing.T) {
	s := &ClusterSnapshot{HPAs: []HorizontalPodAutoscaler{
		{Namespace: "shop", Name: "checkout", TargetKind: "Deployment", TargetName: "checkout", MinReplicas: 2, MaxReplicas: 8},
		{Namespace: "data", Name: "db", TargetKind: "StatefulSet", TargetName: "db", MinReplicas: 1, MaxReplicas: 3},
	}}
	if h := s.HPAFor("deployment", "shop", "checkout"); h == nil || h.Name != "checkout" {
		t.Errorf("按目标找、类型不分大小写：%+v", h)
	}
	if h := s.HPAFor("StatefulSet", "data", "db"); h == nil || h.Name != "db" {
		t.Errorf("StatefulSet 也认：%+v", h)
	}
	if s.HPAFor("Deployment", "other", "checkout") != nil || s.HPAFor("StatefulSet", "shop", "checkout") != nil || s.HPAFor("Deployment", "shop", "cart") != nil {
		t.Error("命名空间、类型、名字都要对上")
	}
}

// 旧版 Agent 不带 hpas（解出来是 nil）与新版带空数组（这个集群没有 HPA）要分得开；这一轮没采到的也不可信
func TestHPAsCollected(t *testing.T) {
	var old, none ClusterSnapshot
	_ = json.Unmarshal([]byte(`{"clusterId":"c1"}`), &old)
	b, _ := json.Marshal(ClusterSnapshot{HPAs: []HorizontalPodAutoscaler{}})
	_ = json.Unmarshal(b, &none)
	if old.HPAsCollected() || !none.HPAsCollected() {
		t.Errorf("旧版 Agent 不可信、新版空数组可信：%v %v", old.HPAsCollected(), none.HPAsCollected())
	}
	none.StaleKinds = []StaleKind{{Kind: StaleKindHPAs}}
	if none.HPAsCollected() {
		t.Error("这一轮没采到（沿用上一次或留空）不可信")
	}
}
