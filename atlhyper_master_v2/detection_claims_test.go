package atlhyper_master_v2

import (
	"strconv"
	"testing"
)

const (
	claimGolden = "testdata/detection_random_claims.golden"
	// claimFixed 20001 号起平时放的：三类各一个，数据库那一类在 detection_claims_*_cases_test.go 里有例子
	claimFixed = "20001,20002,20004"
)

// 20001 号起的情形（detection_claims_plan_test.go），平时只放几个与基准逐行比；放一大批与前两万个同一条命令，-seeds 给 20001 以后的号
func TestRandomScenarios_Claims(t *testing.T) {
	if *randomSeeds != "" || withoutRace.Rerun(t, "TestRandomScenarios_Claims") {
		return
	}
	if results := playSeeds(t, seedRange(t, claimFixed), liveStep); !t.Failed() {
		sameAsDetectionGolden(t, randomBoard(results, true), claimGolden)
	}
}

func trimFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
