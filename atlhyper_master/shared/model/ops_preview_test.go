package model

import (
	"sort"
	"testing"

	"AtlHyper/api/contract"
)

// 预览代码与规格里的 OpsPreviewCode 枚举一一对应
func TestPreviewCodes_MatchSpec(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := spec.Components.Schemas["OpsPreviewCode"]
	if !ok || ref.Value == nil {
		t.Fatal("规格里没有 OpsPreviewCode")
	}
	inSpec := []string{}
	for _, v := range ref.Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	inCode := AllPreviewCodes()
	sort.Strings(inSpec)
	sort.Strings(inCode)
	if len(inSpec) != len(inCode) {
		t.Fatalf("规格 %v\n代码 %v", inSpec, inCode)
	}
	for i := range inSpec {
		if inSpec[i] != inCode[i] {
			t.Fatalf("规格 %v\n代码 %v", inSpec, inCode)
		}
	}
}

func TestOpsPreviewAllowed(t *testing.T) {
	for _, c := range []struct {
		kind, action string
		want         bool
	}{{"deployment", "scale", true}, {"pod", "restart", true}, {"node", "uncordon", true}, {"pod", "scale", false}, {"statefulset", "restart", true}, {"daemonset", "restart", true}, {"statefulset", "scale", false}, {"", "", false}} {
		if got := OpsPreviewAllowed(c.kind, c.action); got != c.want {
			t.Errorf("%s %s：%v", c.kind, c.action, got)
		}
	}
}
