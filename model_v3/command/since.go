package command

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// maxSinceDays 整天写法的上限（再大就没有意义，也防止换算溢出）
const maxSinceDays = 3650

// ParseSince 时间范围：Go 时长（15m、1h、720h），另外认整天写法（7d，界面的预设用它）。必须为正
func ParseSince(s string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days <= 0 || days > maxSinceDays {
			return 0, fmt.Errorf("since 须为正的时长（如 15m、24h、7d），收到 %q", s)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("since 须为正的时长（如 15m、24h、7d），收到 %q", s)
	}
	return d, nil
}
