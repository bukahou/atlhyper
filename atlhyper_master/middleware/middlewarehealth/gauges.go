package middlewarehealth

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/middleware"
)

// Gauges 一套的几个仪表：只有说得出占几成、或只该写一个数的那几样；每秒几次这一类看曲线。
// 几个实例都有的取占得最满的那一个；颜色取自已经判出来的各样不对，这里不另判
func Gauges(s *model.MiddlewareSystem) []model.MiddlewareGauge {
	out := []model.MiddlewareGauge{}
	if s.Storage != nil {
		space := s.Storage.Space
		out = append(out, model.MiddlewareGauge{Key: middleware.CurveStorage, Value: space.Used, Limit: space.Limit, Fill: space.Pct, Tone: toneOf(s, "", model.MiddlewareStatusLowSpace)})
	}
	if s.Kind == middleware.KindRedis { // TiDB 几个角色的内存不是一回事，也没有上限
		if one := fullest(s.Instances, func(i *model.MiddlewareInstance) *model.MiddlewareUsage { return i.Memory }); one != nil {
			g := gaugeOf(middleware.CurveMemory, one.Pod, one.Memory, toneOf(s, one.Pod, model.MiddlewareStatusMemoryFull))
			if r := one.Redis; r != nil && one.Memory.Limit != nil {
				switch {
				case r.Evicts && one.Memory.Pct != nil && *one.Memory.Pct >= model.MiddlewareFullWarnPct:
					g.Note = model.MiddlewareGaugeEvictsFull
				case r.Evicts:
					g.Note = model.MiddlewareGaugeEvicts
				case r.EvictionPolicy == "noeviction":
					g.Note = model.MiddlewareGaugeRefuses
				}
			}
			out = append(out, g)
		}
	}
	if one := fullest(s.Instances, func(i *model.MiddlewareInstance) *model.MiddlewareUsage { return i.Connections }); one != nil {
		out = append(out, gaugeOf(middleware.CurveConnections, one.Pod, one.Connections, toneOf(s, one.Pod, model.MiddlewareStatusConnectionsFull, model.MiddlewareStatusConnectionsRejected)))
	}
	for _, one := range []struct {
		key   string
		note  model.MiddlewareGaugeNote
		usage func(*model.MiddlewareInstance) *model.MiddlewareUsage
	}{
		{middleware.CurveSize, model.MiddlewareGaugePlain, sizeOf},
		{middleware.CurveBuffer, model.MiddlewareGaugeCache, bufferOf},
	} {
		if most := fullest(s.Instances, one.usage); most != nil {
			g := gaugeOf(one.key, most.Pod, one.usage(most), model.ToneOK)
			g.Note = one.note
			out = append(out, g)
		}
	}
	if one := lowestHit(s.Instances); one != nil {
		hit := *hitOf(one)
		out = append(out, model.MiddlewareGauge{Key: middleware.CurveHitPct, Pod: one.Pod, Value: hit, Fill: &hit, Tone: model.ToneOK})
	}
	return out
}

// MainGauge 清单上只写一个数时写哪一个：有事的那个，否则第一个（TiDB 的空间、Redis 的内存）
func MainGauge(gauges []model.MiddlewareGauge) *model.MiddlewareGauge {
	for _, tone := range []model.Tone{model.ToneCrit, model.ToneWarn} {
		if i := slices.IndexFunc(gauges, func(g model.MiddlewareGauge) bool { return g.Tone == tone }); i >= 0 {
			return &gauges[i]
		}
	}
	if len(gauges) == 0 {
		return nil
	}
	return &gauges[0]
}

func gaugeOf(key, pod string, u *model.MiddlewareUsage, tone model.Tone) model.MiddlewareGauge {
	return model.MiddlewareGauge{Key: key, Pod: pod, Value: u.Used, Limit: u.Limit, Fill: u.Pct, Tone: tone}
}

// toneOf 这一样判出来是什么颜色；没有判出不对就是正常
func toneOf(s *model.MiddlewareSystem, pod string, codes ...string) model.Tone {
	for _, f := range s.Findings { // 要紧的在前
		if f.Pod == pod && slices.Contains(codes, f.Code) {
			return f.Tone
		}
	}
	return model.ToneOK
}

// fullest 占得最满的那一个；都没有上限时取用得最多的
func fullest(instances []model.MiddlewareInstance, usage func(*model.MiddlewareInstance) *model.MiddlewareUsage) (most *model.MiddlewareInstance) {
	fuller := func(a, b *model.MiddlewareUsage) bool {
		if (a.Pct == nil) != (b.Pct == nil) {
			return a.Pct != nil
		}
		if a.Pct != nil && *a.Pct != *b.Pct {
			return *a.Pct > *b.Pct
		}
		return a.Used > b.Used
	}
	for i := range instances {
		one := &instances[i]
		if u := usage(one); u != nil && (most == nil || fuller(u, usage(most))) {
			most = one
		}
	}
	return most
}

// sizeOf PostgreSQL 各个库加起来多大
func sizeOf(i *model.MiddlewareInstance) *model.MiddlewareUsage {
	if i.Database == nil || i.Database.SizeBytes == nil {
		return nil
	}
	return &model.MiddlewareUsage{Used: *i.Database.SizeBytes}
}

// bufferOf MySQL 的缓冲池
func bufferOf(i *model.MiddlewareInstance) *model.MiddlewareUsage {
	if i.Database == nil {
		return nil
	}
	return i.Database.Buffer
}

// hitOf 主的命中率；从的、没有人读过的为 nil
func hitOf(i *model.MiddlewareInstance) *float64 {
	replica := func(primary *bool) bool { return primary != nil && !*primary }
	switch {
	case i.Redis != nil && !replica(i.Redis.Primary):
		return i.Redis.HitPct
	case i.Database != nil && !replica(i.Database.Primary):
		return i.Database.HitPct
	}
	return nil
}

// lowestHit 命中率最低的那一个：低才是有事。从的只有复制过来的写，不算
func lowestHit(instances []model.MiddlewareInstance) (low *model.MiddlewareInstance) {
	for i := range instances {
		one := &instances[i]
		if hit := hitOf(one); hit != nil && (low == nil || *hit < *hitOf(low)) {
			low = one
		}
	}
	return low
}
