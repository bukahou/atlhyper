// Package severity AIOps 事件严重度的取值与先后。
// 只此一份：状态机升档、后台分析的触发门槛、库里「只升不降」的更新语句都用它。
package severity

import "slices"

const (
	Low      = "low"
	Medium   = "medium"
	High     = "high"
	Critical = "critical"
)

// ascending 从轻到重
var ascending = []string{Low, Medium, High, Critical}

// Rank 档位，越大越严重；不认识的取值为 0
func Rank(s string) int {
	for i, v := range ascending {
		if v == s {
			return i + 1
		}
	}
	return 0
}

// AtLeast s 是否达到 min（min 不认识时一律达到）
func AtLeast(s, min string) bool {
	return Rank(s) >= Rank(min)
}

// Ascending 各档，从轻到重
func Ascending() []string { return slices.Clone(ascending) }
