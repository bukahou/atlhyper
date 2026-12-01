package insight

import (
	"sort"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	slomodel "AtlHyper/model_v3/slo"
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

// slo.domain 的 window 参数在规格里的取值与 Agent 预聚合的窗口一致
func TestSLODomainWindow_MatchSpec(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	path := spec.Paths.Find("/api/v2/insights/" + ScopeSLODomain)
	if path == nil || path.Get == nil {
		t.Fatal("规格里没有 slo.domain 的结论接口")
	}
	param := path.Get.Parameters.GetByInAndName("query", "window")
	if param == nil {
		t.Fatal("规格里没有 window 参数")
	}
	inSpec := []string{}
	for _, v := range param.Schema.Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	if strings.Join(inSpec, ",") != strings.Join(slomodel.Windows, ",") {
		t.Errorf("规格 %v，代码 %v", inSpec, slomodel.Windows)
	}
}
