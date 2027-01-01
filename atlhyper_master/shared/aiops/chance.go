package aiops

import "math"

const (
	// UsualFailureFloor 平时的失败比例至少按这么多算：平时一次都没失败过的，也不能说它永远不会
	UsualFailureFloor = 0.01
	// byChance 碰巧凑出这么多失败的可能不到这么多，才算真的变多了
	byChance = 0.001
	// plentyFailures 失败到了这么多个，比例本身就看得准，不再算碰巧
	plentyFailures = 100
)

// FailuresByChance requests 个请求里失败 failures 个，按平时的失败比例 usual（0–1）碰巧也凑得出来：
// 请求越少、失败越少，要的比例越高。三个全失败的不是碰巧，五十个里失败三个是
func FailuresByChance(requests, failures int64, usual float64) bool {
	if requests <= 0 || failures >= plentyFailures {
		return false
	}
	p := min(max(usual, UsualFailureFloor), 0.99)
	// 失败不到 failures 个的可能，从一个都没有起逐个加
	one := math.Exp(float64(requests) * math.Log1p(-p))
	fewer := 0.0
	for k := range failures {
		fewer += one
		one *= float64(requests-k) / float64(k+1) * p / (1 - p)
	}
	return 1-fewer >= byChance
}
