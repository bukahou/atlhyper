package probededuct

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/slo"
)

// 入口请求数在探测次数上下时扣的结果连续：扣减量 = 两者里较小的那个，扣到 0 为止。
// 探测的 5xx 从错误里扣，其余（2xx / 3xx / 4xx）从好请求里扣；剩下的错误不超过剩下的请求
func TestSubtractProbeResponses_AroundProbeCount(t *testing.T) {
	probes := repository.ProbeResponses{Class2: 98, Class5: 2} // 100 次，2 次 5xx
	cases := []struct {
		name               string
		requests, errors   int64
		wantTotal, wantBad int64
	}{
		{"请求比探测少 1：扣到 0", 99, 2, 0, 0},
		{"请求等于探测：扣到 0", 100, 2, 0, 0},
		{"请求比探测多 1：剩 1 个好请求", 101, 2, 1, 0},
		{"多出来的是坏请求：剩 1 个坏请求", 101, 3, 1, 1},
		{"请求远少于探测：扣到 0", 4, 0, 0, 0},
		{"真实流量远多于探测：只扣探测", 1100, 12, 1000, 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			items := []slo.IngressSLO{{
				ServiceKey: "shop.example.com", TotalRequests: c.requests, TotalErrors: c.errors,
				StatusCodes: []slo.StatusCodeCount{{Code: "2xx", Count: c.requests - c.errors}, {Code: "5xx", Count: c.errors}},
			}}
			SubtractProbeResponses(items, map[string]repository.ProbeResponses{"shop.example.com": probes}, nil, nil, time.Hour)
			it := items[0]
			if it.TotalRequests != c.wantTotal || it.TotalErrors != c.wantBad {
				t.Errorf("扣完 总数=%d 错误=%d，want %d / %d", it.TotalRequests, it.TotalErrors, c.wantTotal, c.wantBad)
			}
			var codes int64
			for _, sc := range it.StatusCodes {
				if sc.Count < 0 {
					t.Errorf("状态码出现负数：%+v", it.StatusCodes)
				}
				codes += sc.Count
			}
			if c.wantTotal == 0 && (codes != 0 || it.SuccessRate != 0 || it.ErrorRate != 0 || it.RPS != 0) {
				t.Errorf("扣到 0 时各项都是 0：%+v", it)
			}
		})
	}
}

// 历史的每一段同样连续：请求比探测少的段也扣（扣到 0 的段去掉）
func TestSubtractProbeHistory_AroundProbeCount(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	probes := repository.ProbeResponses{Class2: 10}
	cases := []struct {
		name      string
		requests  int64
		wantTotal int64 // 0 = 这一段去掉
	}{
		{"少 1", 9, 0},
		{"相等", 10, 0},
		{"多 1", 11, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			points := []slo.SLOHistoryPoint{{Timestamp: t0, ServiceKey: "shop.example.com", TotalRequests: c.requests, Availability: 100}}
			counts := map[repository.ProbeSlot]repository.ProbeResponses{{Host: "shop.example.com", At: t0}: probes}
			got := SubtractProbeHistory(points, []slo.IngressSLO{{ServiceKey: "shop.example.com"}}, counts, nil, nil, time.Hour)
			switch {
			case c.wantTotal == 0 && len(got) != 0:
				t.Errorf("扣到 0 的段要去掉：%+v", got)
			case c.wantTotal > 0 && (len(got) != 1 || got[0].TotalRequests != c.wantTotal):
				t.Errorf("扣完：%+v，want %d", got, c.wantTotal)
			}
		})
	}
}
