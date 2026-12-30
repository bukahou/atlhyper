package insight

import (
	"math"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 出错占得再小也是出过错：不说「都成功了」，占比不取整成 0；真的一条没错才说都成功了
func TestTraces_FewErrorsAreNotNone(t *testing.T) {
	for _, c := range []struct {
		total, failed int64
		code          string
		pct           float64
	}{{72456, 9, CodeTracesErrors, 0.01}, {1_000_000, 14, CodeTracesErrors, 0.0014}, {200, 3, CodeTracesErrors, 1.5}, {1_000_000, 0, CodeTracesOK, 0}} {
		snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", SpanCount: c.total, SuccessRate: 1 - float64(c.failed)/float64(c.total)}}}}
		got, err := tracesInsight(snap, "checkout", apm.ServiceScope{})
		if err != nil {
			t.Fatal(err)
		}
		pct, _ := got.Headline.Params["errorPct"].(float64)
		if got.Headline.Code != c.code || math.Abs(pct-c.pct) > 1e-9 || (got.Tone == model.ToneOK) != (c.failed == 0) {
			t.Errorf("%d 条里错 %d 条：%s %v，应为 %s %v", c.total, c.failed, got.Headline.Code, pct, c.code, c.pct)
		}
	}
}
