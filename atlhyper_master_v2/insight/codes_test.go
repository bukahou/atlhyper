package insight

import (
	"sort"
	"testing"

	"AtlHyper/api/contract"
)

// 句子代码与规格里的 InsightCode 枚举一一对应
func TestCodes_MatchSpec(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := spec.Components.Schemas["InsightCode"]
	if !ok || ref.Value == nil {
		t.Fatal("规格里没有 InsightCode")
	}
	inSpec := []string{}
	for _, v := range ref.Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	inCode := AllCodes()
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
