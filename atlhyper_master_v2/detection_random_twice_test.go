package atlhyper_master_v2

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/common/norace"
)

// randomTwice 曾经两次放出来不一样的几个（归到谁、同一刻的几起谁在前、归组的路走哪一条）
const randomTwice = "9,38,73,99"

// 同一份输入放两遍，平台做的事逐字相同：凡是按映射的次序走、又先到先得或边走边改的，两遍就会不一样
func TestRandomScenarios_SameEveryTime(t *testing.T) {
	if *randomSeeds != "" || norace.Rerun(t, "TestRandomScenarios_SameEveryTime") {
		return
	}
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	for _, seed := range seedRange(t, randomFixed+","+randomTwice) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			plan := newRandomPlan(seed)
			if first, again := runRandom(t, plan).played, runRandom(t, plan).played; first != again {
				t.Errorf("两遍不一样：%s", firstDifference(first, again))
			}
		})
	}
}
