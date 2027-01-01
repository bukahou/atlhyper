package hosthealth

import (
	"math"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func finding(code model.HealthCode, tone model.Tone, level int64, value, from *float64) fact {
	return fact{HealthFinding: model.HealthFinding{Code: code, Tone: tone, Value: value, From: from}, level: level}
}

// diskFacts 一块盘现在有哪几样不对。r 为 nil 时没有以前的可比
func diskFacts(d *metrics.DiskHealth, r *record) (out []fact) {
	if d.ReadAt == nil {
		return nil
	}
	switch d.State {
	case metrics.HardwareFailed:
		out = append(out, finding(model.HealthReadOnly, model.ToneCrit, 1, nil, nil))
	case metrics.HardwarePredictedToFail:
		out = append(out, finding(model.HealthFailing, model.ToneCrit, 1, nil, nil))
	}
	if d.SpareLeft != nil && d.SpareLimit != nil && *d.SpareLeft < *d.SpareLimit {
		out = append(out, finding(model.HealthSpareLow, model.ToneWarn, 1, new(round1(*d.SpareLeft*100)), new(round1(*d.SpareLimit*100))))
	}
	var points []point
	var growing *fact
	if r != nil {
		points = r.Points
		for name, n := range sectorCounts(d) {
			if from := r.Base[name]; !r.Grew[name].IsZero() && n > from && (growing == nil || float64(n)-float64(from) > *growing.Value-*growing.From) {
				growing = new(finding(model.HealthSectorsGrowing, model.ToneCrit, n, new(float64(n)), new(float64(from))))
			}
		}
	}
	unreadable := int64(0)
	for _, n := range []*int64{d.Pending, d.Uncorrectable} { // 同一个扇区两项里都会数到，取多的
		if n != nil {
			unreadable = max(unreadable, *n)
		}
	}
	if growing != nil {
		out = append(out, *growing)
	} else if unreadable > 0 {
		out = append(out, finding(model.HealthSectorsBad, model.ToneWarn, unreadable, new(float64(unreadable)), nil))
	}
	wear := wearOf(d.Kind, points, d)
	if wear.UsedPct != nil && *wear.UsedPct >= model.HealthWearWarnPct {
		level := int64(1)
		if *wear.UsedPct >= 100 {
			level = 2
		}
		out = append(out, finding(model.HealthWearHigh, model.ToneWarn, level, wear.UsedPct, nil))
	}
	limit := float64(model.HealthWearOutDays)
	if r != nil && !r.Told[model.HealthWearingOut].IsZero() { // 在线上来回时不反复说
		limit *= 1.3
	}
	if wear.State == model.WearEstimated && *wear.Days <= limit {
		out = append(out, finding(model.HealthWearingOut, model.ToneWarn, 1, wear.Days, nil))
	}
	return out
}

func arrayFacts(a *metrics.SoftArray) []fact {
	missing := int64(max(a.Required-a.Active, a.Failed))
	switch {
	case a.State == metrics.ArrayInactive:
		return []fact{finding(model.HealthArrayInactive, model.ToneCrit, 1, nil, nil)}
	case a.Required > 0 && missing > 0:
		return []fact{finding(model.HealthArrayMissing, model.ToneCrit, missing, new(float64(missing)), new(float64(a.Required)))}
	}
	return nil
}

func poolFacts(p *metrics.StoragePool) []fact {
	switch p.State {
	case metrics.PoolOnline:
		return nil
	case metrics.PoolDegraded:
		return []fact{finding(model.HealthPoolDegraded, model.ToneCrit, 1, nil, nil)}
	}
	return []fact{finding(model.HealthPoolFailed, model.ToneCrit, 1, nil, nil)}
}

func memoryFacts(r *record) (out []fact) {
	if r == nil {
		return nil
	}
	var sum added
	for _, a := range r.Added {
		sum.Corrected, sum.Uncorrected = sum.Corrected+a.Corrected, sum.Uncorrected+a.Uncorrected
	}
	if sum.Uncorrected > 0 {
		out = append(out, finding(model.HealthMemoryUncorrected, model.ToneCrit, sum.Uncorrected, new(float64(sum.Uncorrected)), nil))
	}
	// 说过之后要满一天一次都没有才算好
	if sum.Corrected >= model.HealthMemoryPerDay || sum.Corrected > 0 && !r.Told[model.HealthMemoryCorrected].IsZero() {
		out = append(out, finding(model.HealthMemoryCorrected, model.ToneWarn, sum.Corrected, new(float64(sum.Corrected)), nil))
	}
	return out
}
