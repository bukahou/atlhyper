package cluster

import (
	"encoding/json"
	"testing"
)

// 工作负载摘要新加的 UID 两个方向都兼容：旧版 Agent 不带时读出空串；带了的发给只认旧字段的主控照常解析
func TestWorkloadSummaryUID_BothDirections(t *testing.T) {
	var fromOld DeploymentSummary
	if err := json.Unmarshal([]byte(`{"name":"web","namespace":"shop","replicas":2,"createdAt":"2026-12-01T00:00:00Z"}`), &fromOld); err != nil || fromOld.UID != "" || fromOld.Name != "web" {
		t.Fatalf("旧版 Agent 的摘要：%+v %v", fromOld, err)
	}
	raw, err := json.Marshal(StatefulSetSummary{UID: "00000000-0000-0000-0000-000000000001", Name: "db", Namespace: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Name != "db" {
		t.Fatalf("只认旧字段的一方照常解析：%+v %v", old, err)
	}
	if raw, _ := json.Marshal(DaemonSetSummary{Name: "agent"}); string(raw) == "" || json.Valid(raw) && containsKey(raw, "uid") {
		t.Fatalf("没有 UID 时不写这个键：%s", raw)
	}
}

func containsKey(raw []byte, key string) bool {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	_, ok := m[key]
	return ok
}

// generation 两个方向都兼容：旧版 Agent 不带时读出 0（主控不填期望的 generation）；没有时不写这个键
func TestWorkloadSummaryGeneration_BothDirections(t *testing.T) {
	var fromOld DeploymentSummary
	if err := json.Unmarshal([]byte(`{"uid":"00000000-0000-0000-0000-000000000001","name":"web","namespace":"shop","replicas":2}`), &fromOld); err != nil || fromOld.Generation != 0 {
		t.Fatalf("旧版 Agent 的摘要：%+v %v", fromOld, err)
	}
	raw, _ := json.Marshal(DeploymentSummary{Name: "web", Generation: 3})
	var back DeploymentSummary
	if err := json.Unmarshal(raw, &back); err != nil || back.Generation != 3 {
		t.Fatalf("新版来回：%s %+v %v", raw, back, err)
	}
	if raw, _ := json.Marshal(StatefulSetSummary{Name: "db"}); containsKey(raw, "generation") {
		t.Fatalf("没有 generation 时不写这个键：%s", raw)
	}
}
