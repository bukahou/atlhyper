package conformance

import (
	"sort"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/model_v3/apm"
)

// specEnum 规格里某个枚举的全部取值
func specEnum(t *testing.T, schema string) map[string]bool {
	t.Helper()
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	ref := spec.Components.Schemas[schema]
	if ref == nil || ref.Value == nil || len(ref.Value.Enum) == 0 {
		t.Fatalf("规格里没有枚举 %s", schema)
	}
	out := map[string]bool{}
	for _, v := range ref.Value.Enum {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("%s 的取值不是字符串：%v", schema, v)
		}
		out[s] = true
	}
	return out
}

// 判定给出的检查项、状态、受影响的功能、说明的代码都在规格的枚举里（页面的码表按规格生成的枚举绑定，
// 后端多出一个码时这里先红，而不是页面显示裸码）。判定表的每一行与「什么都没报」各判一次
func TestJudge_CodesInSpec(t *testing.T) {
	enums := map[string]map[string]bool{
		"key": specEnum(t, "ConformanceKey"), "state": specEnum(t, "ConformanceState"),
		"affect": specEnum(t, "ConformanceAffect"), "note": specEnum(t, "ConformanceNoteCode"),
	}
	seen := map[string]map[string]bool{"key": {}, "state": {}, "affect": {}, "note": {}}
	services := []apm.ServiceConformance{{Namespace: "shop", Name: "checkout"}}
	for _, c := range eachRowCases() {
		s := baseService()
		if c.mutate != nil {
			c.mutate(&s)
		}
		services = append(services, s)
	}
	for i := range services {
		for _, it := range Judge(&services[i]).Items {
			seen["key"][it.Key], seen["state"][it.State] = true, true
			for _, a := range it.Affects {
				seen["affect"][a] = true
			}
			for _, n := range it.Notes {
				seen["note"][n.Code] = true
			}
		}
	}
	for kind, codes := range seen {
		var missing []string
		for code := range codes {
			if !enums[kind][code] {
				missing = append(missing, code)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s 不在规格的枚举里：%v", kind, missing)
		}
	}
	// 阳性对照：判定表覆盖了各类（防止什么都没收集到也通过）
	for kind, codes := range seen {
		if len(codes) == 0 {
			t.Errorf("%s 一个也没收集到", kind)
		}
	}
}
