package errorgroups

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

// 「都出在哪」：一个维度只有一个取值、且这段时间出错的请求全在它上面时不列比例（永远是 100%），写成一句；两个以上取值才列
func TestDimensionsOf_SingleValueBecomesSentence(t *testing.T) {
	dims := []apm.ErrorDimension{
		{Field: apm.ErrorDimPod, Value: "web-1", Count: 6}, {Field: apm.ErrorDimPod, Value: "web-2", Count: 4},
		{Field: apm.ErrorDimVersion, Value: "v1.2.0", Count: 10},
		{Field: apm.ErrorDimNode, Value: "node-a", Count: 7}, // 只有一个取值，但有 3 次没带节点：不算「都出在」
	}
	spread, only := dimensionsOf(dims, 10)
	if len(only) != 1 || only[0].Field != apm.ErrorDimVersion || only[0].Value != "v1.2.0" {
		t.Errorf("都出在：%+v", only)
	}
	if len(spread) != 3 || spread[0].Value != "web-1" || spread[0].Pct != 60 || spread[2].Field != apm.ErrorDimNode || spread[2].Pct != 70 {
		t.Errorf("列比例的：%+v", spread)
	}
	if s, o := dimensionsOf(nil, 0); s == nil || o == nil {
		t.Error("没有分布时两组都是空数组")
	}
}
