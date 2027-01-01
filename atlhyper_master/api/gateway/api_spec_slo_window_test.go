package gateway

import (
	"slices"
	"testing"

	"AtlHyper/api/contract"
	slomodel "AtlHyper/model_v3/slo"
)

// SLO 接口的 time_range 枚举与代码里的窗口清单一致
func TestAPISpec_SLOWindowEnumMatchesCode(t *testing.T) {
	doc, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for path, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			for _, p := range op.Parameters {
				if p.Value == nil || p.Value.Name != "time_range" || p.Value.Schema == nil || len(p.Value.Schema.Value.Enum) == 0 {
					continue
				}
				if len(path) < len("/api/v2/slo/") || path[:len("/api/v2/slo/")] != "/api/v2/slo/" {
					continue
				}
				var got []string
				for _, v := range p.Value.Schema.Value.Enum {
					got = append(got, v.(string))
				}
				if !slices.Equal(got, slomodel.ViewWindows()) {
					t.Errorf("%s 的 time_range：规格 %v，代码 %v", path, got, slomodel.ViewWindows())
				}
				checked++
			}
		}
	}
	if checked < 3 {
		t.Errorf("只核对到 %d 处 SLO 的 time_range（应至少 3 处）", checked)
	}
}
