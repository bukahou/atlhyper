package sloview

import (
	"math"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
)

const (
	// lowTrafficRequests 目标窗口里的请求少于这个数时，百分比容易失真（10 个请求错 1 个就是 90%）
	lowTrafficRequests = 100
	// errorsFromMinShare 出错的请求超过这么多（百分比）来自同一个后端时，才说「来自它」
	errorsFromMinShare = 50.0
	// 还能错的剩不到这么多（百分比）时，颜色换成黄、红
	leftWarnPct, leftCritPct = 70.0, 30.0
)

// describe 入口判完之后写给人看的几样：哪一项没达标、还能错几次与多久用完、出错的多半来自谁、请求是不是太少
func describe(d *model.DomainSLOResponseV2) {
	d.Missed, d.MissedBackends = missedOf(d)
	d.Outlook = outlookOf(d)
	d.ErrorsFrom = errorsFrom(d.Services)
	d.LowTraffic = d.TargetSummary != nil && d.TargetSummary.TotalRequests < lowTrafficRequests
}

// missedOf 没达标的是哪几项（与 slo.DetermineStatus 同一个判法：可用性按次数，P95 只认能证明的）；
// 入口的状态取后端里最差的，合起来两项都在目标内时说是哪几个后端
func missedOf(d *model.DomainSLOResponseV2) (missed, backends []string) {
	missed, backends = []string{}, []string{}
	s := d.TargetSummary
	if s == nil || d.Target == nil || (d.Status != statusWarning && d.Status != statusCritical) {
		return missed, backends
	}
	if slo.AvailabilityBelow(s.TotalRequests, s.BadRequests, d.Target.Availability) {
		missed = append(missed, model.SLOMissedAvailability)
	}
	if d.Target.P95Latency > 0 && s.JudgedP95() > d.Target.P95Latency {
		missed = append(missed, model.SLOMissedLatency)
	}
	if len(missed) == 0 {
		for _, svc := range d.Services {
			if svc.Status == statusWarning || svc.Status == statusCritical {
				backends = append(backends, svc.ServiceName)
			}
		}
	}
	return missed, backends
}

// outlookOf 还能错几次、照现在的速度多久用完。没在烧、已经用完、没有数据分开说
func outlookOf(d *model.DomainSLOResponseV2) model.SLOOutlook {
	switch {
	case !d.TargetWindowCollected:
		return model.SLOOutlook{Code: model.SLOOutlookNotCollected, Tone: model.ToneUnknown}
	case d.TargetSummary == nil:
		return model.SLOOutlook{Code: model.SLOOutlookNoRequests, Tone: model.ToneUnknown}
	case d.Budget == nil:
		return model.SLOOutlook{Code: model.SLOOutlookTooEarly, Tone: model.ToneUnknown}
	}
	b := d.Budget
	out := model.SLOOutlook{Left: max(b.AllowedEvents-b.ConsumedEvents, 0), Tone: leftTone(b.RemainingPct)}
	switch {
	case b.RemainingPct <= 0:
		out.Code, out.Over = model.SLOOutlookExhausted, max(b.ConsumedEvents-b.AllowedEvents, 0)
	case out.Left == 0:
		out.Code = model.SLOOutlookNoRoom
	case b.ExhaustHours != nil:
		out.Code, out.Seconds = model.SLOOutlookExhausts, int64(math.Round(*b.ExhaustHours*3600))
	case paceKnown(b, d.Target):
		out.Code = model.SLOOutlookLasts
	default:
		out.Code = model.SLOOutlookPaceUnknown
	}
	return out
}

func leftTone(pct float64) model.Tone {
	switch {
	case pct < leftCritPct:
		return model.ToneCrit
	case pct < leftWarnPct:
		return model.ToneWarn
	}
	return model.ToneOK
}

// paceKnown 估多久用完用的那一档燃烧率这一轮有没有（没有时 ExhaustHours 也是空的，不能说成没在烧）
func paceKnown(b *model.SLOBudget, target *model.SLOTargetSpec) bool {
	if target == nil {
		return false
	}
	window, ok := slo.ExhaustWindow(target.WindowDays)
	return ok && slices.ContainsFunc(b.BurnRates, func(r slo.BurnRateWindow) bool { return r.Window == window })
}

// errorsFrom 目标窗口里出错的请求最多的后端服务：两个以上后端、有出错、占比过半时才给
func errorsFrom(services []model.ServiceSLO) *model.SLOErrorsFrom {
	if len(services) < 2 {
		return nil
	}
	var total, most int64
	var top model.ServiceSLO
	for _, svc := range services {
		if svc.TargetSummary == nil {
			continue
		}
		bad := svc.TargetSummary.BadRequests
		total += bad
		if bad > most {
			most, top = bad, svc
		}
	}
	if total == 0 {
		return nil
	}
	pct := math.Round(float64(most)/float64(total)*1000) / 10
	if pct <= errorsFromMinShare {
		return nil
	}
	return &model.SLOErrorsFrom{Namespace: top.Namespace, Service: top.ServiceName, Pct: pct}
}
