package chain

import (
	"math"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/slo"
)

// maxErrorOperations 出错的接口最多列几个
const maxErrorOperations = 3

// IngressSections 入口一环的两节：响应状态分布（入口这一层的 SLO，截至现在的 span 那一档窗口）；出错的请求是哪个接口
// （服务自己这一层的链路，from–to 是故障链的时间轴；traced 是后端服务在链路里的名字；只给比例，不给次数）。
// 两块来源与时间窗不同，各自写明窗口；入口有 5xx、服务这一层却没有出错的请求时写出这件事（请求可能没到服务），不只写「没有出错的请求」
func IngressSections(ing *slo.IngressSLO, span time.Duration, ops []apm.OperationStats, opsErr error, traced string, from, to time.Time) []model.EvidenceSection {
	split := kv(phrases.CodeEvidenceStatusSplit)
	split.Title = model.NewPhrase(phrases.CodeEvidenceStatusSplit, map[string]any{"span": int(span.Seconds())})
	var total, fiveXX int64
	if ing != nil {
		for _, c := range ing.StatusCodes {
			total += c.Count
			if c.Code == "5xx" {
				fiveXX += c.Count
			}
		}
	}
	if total == 0 {
		split = withItem(asList(split), model.ToneOK, phrases.CodeEvidenceNoData, nil)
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
			split.Rows = append(split.Rows, numRow(phrases.CodeKVStatus, map[string]any{"code": c.Code}, round1(float64(c.Count)*100/float64(total)), "percent", tone))
		}
	}

	window := map[string]any{"fromAt": utc(from), "toAt": utc(to)}
	errs := list(phrases.CodeEvidenceErrorOperations)
	errs.Title = model.NewPhrase(phrases.CodeEvidenceErrorOperations, window)
	switch {
	case opsErr != nil:
		errs = withItem(errs, model.ToneWarn, phrases.CodeEvidenceQueryFailed, nil)
	default:
		mine := []apm.OperationStats{}
		var errTotal int64
		for _, o := range ops {
			if o.ServiceName == traced && o.ErrorCount > 0 {
				mine = append(mine, o)
				errTotal += o.ErrorCount
			}
		}
		if errTotal == 0 && fiveXX > 0 {
			errs = withItem(errs, model.ToneWarn, phrases.CodeEvidenceIngressErrorsNotInService, map[string]any{
				"span": int(span.Seconds()), "errorPct": round1(float64(fiveXX) * 100 / float64(total)), "fromAt": window["fromAt"], "toAt": window["toAt"],
			})
			break
		}
		if errTotal == 0 {
			errs = withItem(errs, model.ToneOK, phrases.CodeEvidenceNoErrors, nil)
			break
		}
		sort.SliceStable(mine, func(i, j int) bool { return mine[i].ErrorCount > mine[j].ErrorCount })
		for i, o := range mine {
			if i == maxErrorOperations {
				break
			}
			errs = withItem(errs, model.ToneCrit, phrases.CodeEvidenceErrorOperation, map[string]any{
				"operation": o.OperationName,
				"sharePct":  round1(float64(o.ErrorCount) * 100 / float64(errTotal)),
				"errorPct":  round1(float64(o.ErrorCount) * 100 / float64(max(o.SpanCount, 1))),
			})
		}
	}
	return []model.EvidenceSection{split, errs}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
