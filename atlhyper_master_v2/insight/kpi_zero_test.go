package insight

import "testing"

func kpiSeries(vals ...float64) []*float64 {
	out := make([]*float64, len(vals))
	for i := range vals {
		out[i] = &vals[i]
	}
	return out
}

// 最近几分钟是 0、1 小时里有过：不说「比平均低 100%」，换一句降到 0；不是 0 的照旧按百分比说（阳性对照）
func TestTrendNote_ZeroNow(t *testing.T) {
	zero := trendNote(kpiSeries(2, 2, 2, 2, 2, 2, 0, 0, 0, 0, 0))
	if zero.Code != CodeKPIZeroNow || zero.Params["minutes"] != kpiRecentMinutes {
		t.Errorf("现在是 0：%+v", zero)
	}
	half := trendNote(kpiSeries(2, 2, 2, 2, 2, 2, 1, 1, 1, 1, 1))
	if half.Code != CodeKPIDown {
		t.Errorf("现在不是 0：%+v", half)
	}
	if still := trendNote(kpiSeries(0, 0, 0, 0, 0, 0)); still.Code != CodeKPISteady {
		t.Errorf("一直是 0：%+v", still)
	}
}
