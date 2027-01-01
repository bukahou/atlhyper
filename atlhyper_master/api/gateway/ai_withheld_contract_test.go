package gateway

import (
	"slices"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// 一步结果没给出来的原因与数据类别：规格的枚举与后端的取值是同一组（页面按枚举出中日文，漏一个页面就没有文案）
func TestAIToolWithheld_EnumsMatchSpec(t *testing.T) {
	doc, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	enum := func(values []any) []string {
		out := make([]string, 0, len(values))
		for _, v := range values {
			out = append(out, v.(string))
		}
		slices.Sort(out)
		return out
	}
	labels := enum(doc.Components.Schemas["AIDataLabel"].Value.Enum)
	want := append([]string{""}, toolkit.Labels()...)
	slices.Sort(want)
	if !slices.Equal(labels, want) {
		t.Errorf("AIDataLabel：规格 %v，后端 %v", labels, want)
	}
	reasons := enum(doc.Components.Schemas["AIToolWithheld"].Value.Properties["reason"].Value.Enum)
	wantReasons := []string{string(model.AIToolWithheldCeiling), string(model.AIToolWithheldExpired), string(model.AIToolWithheldPermission), string(model.AIToolWithheldSensitivity)}
	if !slices.Equal(reasons, wantReasons) {
		t.Errorf("reason：规格 %v，后端 %v", reasons, wantReasons)
	}
}
