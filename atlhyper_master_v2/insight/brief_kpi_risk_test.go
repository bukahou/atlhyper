package insight

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 风险分是 0–100 的分数：那句按分数差说（「比 1 小时平均高 N 分」），不按百分比；接近 0 时百分比会变成「低 100%」「高 109%」
func TestRiskKPI_NoteInPoints(t *testing.T) {
	end := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	grid := make([]time.Time, 60)
	for i := range grid {
		grid[i] = end.Add(-time.Duration(59-i) * time.Minute)
	}
	risk := func(scores func(i int) float64, now float64) *aiops.ClusterRisk {
		r := &aiops.ClusterRisk{Risk: now, Level: "healthy"}
		for i, m := range grid {
			r.Series = append(r.Series, aiops.RiskPoint{At: m, Score: scores(i)})
		}
		return r
	}
	// 一小时里大多是 1，最近 5 分钟是 0：现在 0 分，不写「低 100%」
	k := riskKPI(risk(func(i int) float64 {
		if i >= 55 {
			return 0
		}
		return 1
	}, 0), grid)
	if k.Note.Code != CodeKPISteady {
		t.Errorf("0 分时差 1 分不算变：%+v", k.Note)
	}
	// 平时 0.5，最近 5 分钟 1：只差半分，不写「高 100%」
	k = riskKPI(risk(func(i int) float64 {
		if i >= 55 {
			return 1
		}
		return 0.5
	}, 1), grid)
	if k.Note.Code != CodeKPISteady {
		t.Errorf("差半分：%+v", k.Note)
	}
	// 平时 10，最近 5 分钟 40：高 27 分左右（1 小时平均含最近 5 分钟）
	k = riskKPI(risk(func(i int) float64 {
		if i >= 55 {
			return 40
		}
		return 10
	}, 40), grid)
	if k.Note.Code != CodeKPIRiskUp || k.Note.Params["points"] != 28.0 {
		t.Errorf("按分数差说：%+v", k.Note)
	}
	k = riskKPI(risk(func(i int) float64 {
		if i >= 55 {
			return 5
		}
		return 40
	}, 5), grid)
	if k.Note.Code != CodeKPIRiskDown {
		t.Errorf("降了：%+v", k.Note)
	}
}
