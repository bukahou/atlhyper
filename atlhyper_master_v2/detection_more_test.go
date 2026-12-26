package atlhyper_master_v2

import "testing"

const (
	moreGolden = "testdata/detection_random_more.golden"
	// moreFixed 10001 号起平时放的一小批：几类事各有，各种不该有的表现都有，也有全对的；不放要放好几天的
	moreFixed = "10002,10003,10010,10012,10023,10037,10049,10056,10082,10084,10137,10168"
)

// 10001 号起的情形（detection_more_plan_test.go），平时放固定的一小批与基准逐行比；放一大批与前一万个同一条命令，-seeds 给 10001 以后的号
func TestRandomScenarios_More(t *testing.T) {
	if *randomSeeds != "" || withoutRace.Rerun(t, "TestRandomScenarios_More") {
		return
	}
	if results := playSeeds(t, seedRange(t, moreFixed), steadyStep); !t.Failed() {
		sameAsDetectionGolden(t, randomBoard(results, true), moreGolden)
	}
}
