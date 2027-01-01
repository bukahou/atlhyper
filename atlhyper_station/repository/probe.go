package repository

import (
	"context"
	"time"

	"AtlHyper/model_v3/probe"
)

// ProbeResponses 一个域名一段时间里探测收到回应的次数，按状态码类别分
type ProbeResponses struct {
	Class2, Class3, Class4, Class5 int64
}

// Total 收到回应的总次数
func (p ProbeResponses) Total() int64 { return p.Class2 + p.Class3 + p.Class4 + p.Class5 }

// ProbeSlot 一个域名的一段时间（At 为这一段的开始，按整个窗口统计时为零值）
type ProbeSlot struct {
	Host string
	At   time.Time
}

// ProbeDurations 探测的总耗时（毫秒）：Bounds 是按哪些边界数的，从小到大；Buckets 每两个边界之间几次（长度 = 边界数 + 1，
// 最后一格是超出最后边界的）；Sum 是这些耗时的和（扣平均延迟用）
type ProbeDurations struct {
	Bounds  []float64
	Buckets []int64
	Sum     float64
}

// Total 次数
func (d ProbeDurations) Total() int64 {
	var n int64
	for _, c := range d.Buckets {
		n += c
	}
	return n
}

// ProbeCounter 探测在各域名上收到回应的次数与耗时（SLO 扣掉自己的探测用）。
// 不分集群：经过同一个入口的探测都会被入口计数，哪个 Agent 发的都要扣
type ProbeCounter interface {
	// CountResponses previous = false 查 [now-since, now)，true 查上一段 [now-2·since, now-since)
	CountResponses(ctx context.Context, since time.Duration, previous bool) (map[string]ProbeResponses, error)
	// ResponsesBySlot 同 CountResponses（当前窗口），按 bucket 分段（与入口历史同一种分段）
	ResponsesBySlot(ctx context.Context, since, bucket time.Duration) (map[ProbeSlot]ProbeResponses, error)
	// Durations 探测的总耗时落在 bounds 各桶里的次数；bucket = 0 时按整个窗口（previous 同 CountResponses），
	// > 0 时按段（只看当前窗口）
	Durations(ctx context.Context, since time.Duration, previous bool, bounds []float64, bucket time.Duration) (map[ProbeSlot]ProbeDurations, error)
}

// ProbeQueryRepository 外部探测的结果（Agent 自己探测、经采集器写进 ClickHouse）
type ProbeQueryRepository interface {
	// Latest 每个域名最近 attempts 次的结果、最近一次的耗时、证书到期时间（回看 since）
	Latest(ctx context.Context, clusterID string, since time.Duration, attempts int) ([]probe.HostLatest, error)
	// Buckets 按时间分格的次数；host 为空 = 全部域名；withPhases 时带各段平均耗时
	Buckets(ctx context.Context, clusterID, host string, rng ProbeRange, bucket time.Duration, withPhases bool) ([]probe.HostBuckets, error)
	// LastFailure 一个域名在这段时间里最近一次没打开的（按 expect 算打得开的类别）；没有时为空列表
	LastFailure(ctx context.Context, clusterID, host string, rng ProbeRange, expect string) ([]probe.Attempt, error)
	// FirstOpened 每个域名在这段时间里第一次打开成功（2xx 或 3xx）的时刻；没有打开成功过的不列
	FirstOpened(ctx context.Context, clusterID string, rng ProbeRange) ([]probe.FirstOpened, error)
	// OpenedOverHTTPS 最近 since 里用 https 收到过回应的域名（什么状态码都算；改版前的结果没写用哪种方式，都是 https）
	OpenedOverHTTPS(ctx context.Context, clusterID string, since time.Duration) ([]string, error)
	ProbeCounter
	ProbeSlotCounter
}

// ProbeRange 探测按哪段时间取：From / To 都非零时按这一段（左闭右开），否则最近 Since
type ProbeRange struct {
	Since    time.Duration
	From, To time.Time
}
