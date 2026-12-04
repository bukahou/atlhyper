package chain

import (
	"math"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/slo"
)

// maxErrorOperations 出错的接口最多列几个
const maxErrorOperations = 3

// IngressSections 入口一环的两节：响应状态分布（入口 SLO，span 是用的那一档窗口）；出错的请求是哪个接口
// （traced 是后端服务在链路里的名字；只给比例，不给次数）
func IngressSections(ing *slo.IngressSLO, span time.Duration, ops []apm.OperationStats, opsErr error, traced string) []model.EvidenceSection {
	split := kv(insight.CodeEvidenceStatusSplit)
	split.Title = model.NewPhrase(insight.CodeEvidenceStatusSplit, map[string]any{"span": int(span.Seconds())})
	var total int64
	if ing != nil {
		for _, c := range ing.StatusCodes {
			total += c.Count
		}
	}
	if total == 0 {
		split = withItem(asList(split), model.ToneOK, insight.CodeEvidenceNoData, nil)
	} else {
		codes := append([]slo.StatusCodeCount(nil), ing.StatusCodes...)
		sort.Slice(codes, func(i, j int) bool { return codes[i].Code < codes[j].Code })
		for _, c := range codes {
			if c.Count == 0 {
				continue
			}
			tone := model.ToneOK
			switch c.Code {
			case "5xx":
				tone = model.ToneCrit
			case "4xx":
				tone = model.ToneWarn
			}
			split.Rows = append(split.Rows, numRow(insight.CodeKVStatus, map[string]any{"code": c.Code}, round1(float64(c.Count)*100/float64(total)), "percent", tone))
		}
	}

	errs := list(insight.CodeEvidenceErrorOperations)
	switch {
	case opsErr != nil:
		errs = withItem(errs, model.ToneWarn, insight.CodeEvidenceQueryFailed, nil)
	default:
		mine := []apm.OperationStats{}
		var errTotal int64
		for _, o := range ops {
			if o.ServiceName == traced && o.ErrorCount > 0 {
				mine = append(mine, o)
				errTotal += o.ErrorCount
			}
		}
		if errTotal == 0 {
			errs = withItem(errs, model.ToneOK, insight.CodeEvidenceNoErrors, nil)
			break
		}
		sort.SliceStable(mine, func(i, j int) bool { return mine[i].ErrorCount > mine[j].ErrorCount })
		for i, o := range mine {
			if i == maxErrorOperations {
				break
			}
			errs = withItem(errs, model.ToneCrit, insight.CodeEvidenceErrorOperation, map[string]any{
				"operation": o.OperationName,
				"sharePct":  round1(float64(o.ErrorCount) * 100 / float64(errTotal)),
				"errorPct":  round1(float64(o.ErrorCount) * 100 / float64(max(o.SpanCount, 1))),
			})
		}
	}
	return []model.EvidenceSection{split, errs}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
