package baseline

import "fmt"

// ErrorRateDetail 过了固定的线那一条的原文：错误率（0–1）写成百分数
func ErrorRateDetail(errorRate float64) string { return fmt.Sprintf("错误率 %.1f%%", errorRate*100) }
