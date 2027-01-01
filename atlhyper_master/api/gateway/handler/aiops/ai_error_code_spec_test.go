package aiops

import (
	"slices"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/investigate/ai"
)

// 规格的 AIErrorCode 与代码里的错误码清单一致（页面的类型由规格生成，按码取说法）
func TestAIErrorCodeSpec_MatchesCode(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	var inSpec []string
	for _, v := range spec.Components.Schemas["AIErrorCode"].Value.Enum {
		inSpec = append(inSpec, v.(string))
	}
	want := slices.Clone(ai.ErrorCodes)
	slices.Sort(inSpec)
	slices.Sort(want)
	if !slices.Equal(inSpec, want) {
		t.Errorf("规格 %v\n代码 %v", inSpec, want)
	}
}
