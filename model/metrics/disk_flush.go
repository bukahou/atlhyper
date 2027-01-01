package metrics

// DiskFlush 一块盘最近一分钟的刷写（把盘自己缓存里的数据真正落盘）
type DiskFlush struct {
	AwaitMs   float64 `json:"awaitMs"`   // 平均耗时；一次都没刷过时为 0
	PerMinute float64 `json:"perMinute"` // 每分钟刷几次；0 = 没刷过（没有易失缓存的盘内核从来不刷）
}
