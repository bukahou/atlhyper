package concentrator

// ring 最近一小时的点，一分钟一格；同一分钟再放一次的盖住前一次
type ring[T any] struct {
	points  [ringCapacity]T
	minutes [ringCapacity]int64 // 这一格放的是哪一分钟（Unix 分钟数）
}

func (r *ring[T]) put(minute int64, point T) {
	at := int(minute % ringCapacity)
	r.minutes[at], r.points[at] = minute, point
}

// flush 到 nowMinute 为止的各点，从最旧到最新；没有放过、已经过了一小时的格不给
func (r *ring[T]) flush(nowMinute int64) []T {
	out := make([]T, 0, ringCapacity)
	for i := range int64(ringCapacity) {
		minute := nowMinute - (ringCapacity - 1) + i
		at := int(minute % ringCapacity)
		if at < 0 {
			at += ringCapacity
		}
		if r.minutes[at] == minute {
			out = append(out, r.points[at])
		}
	}
	return out
}
