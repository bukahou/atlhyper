package tools

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 不足 1 分的非零风险不写成 0：保留一位有效数字；0 与 1 分以上照旧取整
func TestRiskText_SmallNonZeroKeepsSignificantDigit(t *testing.T) {
	for _, c := range []struct {
		r    float64
		want string
	}{
		{0, "风险分 0（"},
		{0.004, "风险分 0.4（"},
		{0.0001, "风险分 0.01（"},
		{0.04, "风险分 4（"},
		{0.815, "风险分 82（"},
	} {
		if got := riskText(c.r, aiops.RiskLevel(c.r)); !strings.HasPrefix(got, c.want) {
			t.Errorf("riskText(%v) = %q, want 开头 %q", c.r, got, c.want)
		}
	}
}
