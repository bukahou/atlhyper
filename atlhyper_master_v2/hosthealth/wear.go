package hosthealth

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

const (
	day        = 24 * time.Hour
	pointEvery = 6 * time.Hour
	keepAll    = 3 * day // 更早的只留寿命变了的那几次：算最近一天写多少用不到
	maxPoints  = 200
	wearStep   = 0.01 // 盘报的寿命一格是 1%
)

// point 某一次读到的。At 是盘真的被读的那一刻，⛔ 不是送来的时刻：在睡的盘每十分钟照送旧数
type point struct {
	At      time.Time `json:"at"`
	Used    *float64  `json:"used,omitempty"`
	Written *float64  `json:"written,omitempty"`
	Hours   *int64    `json:"hours,omitempty"`
}

func pointOf(d *metrics.DiskHealth) point {
	return point{At: *d.ReadAt, Used: d.EnduranceUsed, Written: d.WrittenBytes, Hours: d.PowerOnHours}
}

func changed(a, b *float64) bool { return (a == nil) != (b == nil) || a != nil && *a != *b }

// addPoint 新读的才记；隔够了、寿命变了才记
func addPoint(points []point, p point) []point {
	if n := len(points); n > 0 {
		last := points[n-1]
		if !p.At.After(last.At) || p.At.Sub(last.At) < pointEvery && !changed(p.Used, last.Used) {
			return points
		}
	}
	points = append(points, p)
	kept := points[:1]
	for _, one := range points[1:] {
		if p.At.Sub(one.At) <= keepAll || changed(one.Used, kept[len(kept)-1].Used) {
			kept = append(kept, one)
		}
	}
	if extra := len(kept) - maxPoints; extra > 0 {
		kept = kept[extra:]
	}
	return kept
}

// writtenPerDay 最近一天写了多少：与一天到三天前的那一次比，折成一天。说不出为 nil
func writtenPerDay(points []point, p point, now time.Time) *float64 {
	if p.Written == nil || now.Sub(p.At) > model.HealthReadingOldHours*time.Hour {
		return nil
	}
	for i := len(points) - 1; i >= 0; i-- {
		before := points[i]
		span := p.At.Sub(before.At)
		if span < day || before.Written == nil {
			continue
		}
		if span > keepAll || *p.Written < *before.Written {
			return nil
		}
		return new((*p.Written - *before.Written) / span.Hours() * 24)
	}
	return nil
}

// wearOf 还能用多久：看寿命隔多久变一格。一格都没有变过、看的时间不够长都说不准；只变过一格的只说得出至少多久
func wearOf(kind string, points []point, d *metrics.DiskHealth) model.DiskWear {
	if d.EnduranceUsed == nil {
		if kind == "hdd" {
			return model.DiskWear{State: model.WearNone}
		}
		return model.DiskWear{State: model.WearNotGiven}
	}
	used := *d.EnduranceUsed
	out := model.DiskWear{State: model.WearTooEarly, UsedPct: new(round1(used * 100))}
	var ups []point
	if len(points) > 0 && d.ReadAt != nil {
		for i := 1; i < len(points); i++ {
			if a, b := points[i-1].Used, points[i].Used; a != nil && b != nil && *b > *a {
				ups = append(ups, points[i])
			}
		}
		out.WatchedDays = round1(d.ReadAt.Sub(points[0].At).Hours() / 24)
	}
	switch {
	case used >= 1:
		out.State = model.WearPast
		return out
	case out.WatchedDays < model.HealthWearWatchDays || len(ups) == 0:
		return out
	}
	// 每天用掉多少的上限：下一格随时会变，算它已经变了
	atMost := func(from *float64, since time.Time) float64 {
		return (used - *from + wearStep) / (d.ReadAt.Sub(since).Hours() / 24)
	}
	if len(ups) == 1 {
		out.State, out.Days = model.WearAtLeast, new(round1((1-used)/atMost(points[0].Used, points[0].At)))
		return out
	}
	first, last := ups[0], ups[len(ups)-1]
	rate := min((*last.Used-*first.Used)/(last.At.Sub(first.At).Hours()/24), atMost(first.Used, first.At))
	out.State, out.Days = model.WearEstimated, new(round1((1-used)/rate))
	return out
}
