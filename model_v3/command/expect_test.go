package command

import (
	"encoding/json"
	"testing"
)

func gen(n int64) *int64 { return &n }

const (
	uidA = "00000000-0000-0000-0000-00000000000a"
	uidB = "00000000-0000-0000-0000-00000000000b"
)

// 比对：UID 先比（重建的对象 generation 从头算）；不带的一项不比
func TestTargetExpect_Mismatch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		expect *TargetExpect
		uid    string
		gen    int64
		want   string
	}{
		{"UID 不同", &TargetExpect{UID: uidA, Generation: gen(3)}, uidB, 3, CodeTargetReplaced},
		{"UID 不同、generation 也不同：按重建算", &TargetExpect{UID: uidA, Generation: gen(3)}, uidB, 1, CodeTargetReplaced},
		{"generation 不同", &TargetExpect{UID: uidA, Generation: gen(3)}, uidA, 4, CodeTargetChanged},
		{"对照：都相同", &TargetExpect{UID: uidA, Generation: gen(3)}, uidA, 3, ""},
		{"只带 UID（快照来自旧版 Agent）：generation 不比", &TargetExpect{UID: uidA}, uidA, 9, ""},
		{"只带 generation（改版前的方案没记 UID）：UID 不比", &TargetExpect{Generation: gen(3)}, uidB, 3, ""},
		{"只带 generation：不同", &TargetExpect{Generation: gen(3)}, uidB, 4, CodeTargetChanged},
		{"不带（旧版主控）", nil, uidB, 9, ""},
	} {
		if got := tc.expect.Mismatch(tc.uid, tc.gen); got != tc.want {
			t.Errorf("%s：%q，期望 %q", tc.name, got, tc.want)
		}
	}
}

// 期望值放在指令顶层：两个方向都兼容。新主控的写指令交给只认旧字段的 Agent（非严格解析指令），
// 照常解析、参数照旧能严格解析（期望值不在 Params 里）；旧主控的指令没有 expect，新版 Agent 读出 nil（不核对）
func TestCommandExpect_BothDirections(t *testing.T) {
	raw, err := json.Marshal(Command{ID: "c1", Action: ActionScale, Kind: "Deployment", Namespace: "shop", Name: "checkout",
		Params: map[string]any{"replicas": 3}, Expect: &TargetExpect{UID: uidA, Generation: gen(2)}})
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		ID     string         `json:"id"`
		Action string         `json:"action"`
		Name   string         `json:"name"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Name != "checkout" {
		t.Fatalf("只认旧字段的 Agent 照常解析：%+v %v", old, err)
	}
	var p ScaleParams
	if err := ParseParamsStrict(old.Params, &p); err != nil || p.Replicas == nil || *p.Replicas != 3 {
		t.Fatalf("写指令的参数照旧能严格解析：%+v %v", p, err)
	}

	var fromOld Command
	if err := json.Unmarshal([]byte(`{"id":"c2","action":"restart","kind":"Deployment","namespace":"shop","name":"checkout","createdAt":"2026-12-01T00:00:00Z"}`), &fromOld); err != nil || fromOld.Expect != nil {
		t.Fatalf("旧主控的指令：%+v %v", fromOld, err)
	}
	if raw, _ := json.Marshal(Command{ID: "c3", Action: ActionRestart}); containsJSONKey(raw, "expect") {
		t.Fatalf("不带期望时不写这个键：%s", raw)
	}
}

func containsJSONKey(raw []byte, key string) bool {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	_, ok := m[key]
	return ok
}
