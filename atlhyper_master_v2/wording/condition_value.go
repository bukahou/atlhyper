package wording

import "fmt"

// conditionValueDigits 告警条件的值按单位写几位小数（键与 model.Unit* 相同）
var conditionValueDigits = map[string]int{"percent": 1, "ms": 0, "rps": 2, "celsius": 1, "count": 0, "days": 0}

// ConditionValue 告警条件的一个值带单位；认不出的单位只写数
func (c *Copy) ConditionValue(v float64, unit string) string {
	digits, ok := conditionValueDigits[unit]
	if !ok {
		return fmt.Sprintf("%g", v)
	}
	return Fill(c.Words.ConditionValues[unit], "v", fmt.Sprintf("%.*f", digits, v))
}
