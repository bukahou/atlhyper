// Package sustained 「持续变差」：一个服务比平时差得多、并且一直没好，但没到硬线的。四种：错误率、延迟、错误日志高了，请求少了。
//
// 平时 = 前 7 天同一时刻（前后各放宽一小时）与变差之前的几个小时，两边都差才算：每天这时候本来就慢的不报，
// 早就是这样的也不报。这些数来自主控存着的按小时的统计（hourstats），不向 ClickHouse 查；
// 现在 = 最近 5 分钟，由前后几份「最近 15 分钟」的合计减出来（readings.go）。
//
// 高了的三种还要「从变差到现在攒下的，比平时这个时段一整个小时的还多」：整点的数会把十几分钟的批处理摊薄，按攒下多少比就摊不掉；
// 平时就爱抖的服务也自动要多等一阵。
package sustained

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Kind 哪一种变差
type Kind int

const (
	KindErrors Kind = iota
	KindLatency
	KindRequests
	KindLogs
	kindCount
)

var metricOfKind = [kindCount]string{aiops.MetricSustainedErrorRate, aiops.MetricSustainedLatency, aiops.MetricSustainedRequestDrop, aiops.MetricSustainedErrorLogs}

// Metric 这一种的指标名
func (k Kind) Metric() string { return metricOfKind[k] }

func kindOf(metric string) (Kind, bool) {
	for k, m := range metricOfKind {
		if m == metric {
			return Kind(k), true
		}
	}
	return 0, false
}

// 差多少
const (
	// MinErrorPercent / ErrorTimes 错误率至少这么多，并且是平时的几倍
	MinErrorPercent = 1
	ErrorTimes      = 5
	// ManyErrorsPercent 每十个请求坏一个以上：不用等满 Hold
	ManyErrorsPercent = 10
	// LatencyTimes P95 是平时的几倍，并且至少慢 MinSlowerMs；请求也涨了的，倍数再乘涨了几倍的平方根（涨到四倍要慢三倍才算）
	LatencyTimes = 1.5
	MinSlowerMs  = 50
	// LogTimes / MinErrorLogs 错误日志是平时的几倍，并且 5 分钟至少这么多条
	LogTimes     = 5
	MinErrorLogs = 20
	// RequestsLeftPercent 请求只剩平时的百分之几；归零按「平时该来 minExpected 个以上，一个都没有」。少一半是常事，不算。
	// 比的是平时这时候最低的那一小时，真的掉到两成时，和它比常常还剩三成
	RequestsLeftPercent = 40
	// aboutHalf 请求不多的，5 分钟里碰巧少来几个就差很多：来的个数加上两倍标准差，还不到平时的这么多才算
	aboutHalf = 0.5
	// unknownTimes 没有前几天可比时，上面的倍数再乘它
	unknownTimes = 2
)

// 持续多久
const (
	Hold         = 10 * time.Minute // 一般
	HoldMany     = 2 * time.Minute  // 错误率过了 ManyErrorsPercent
	HoldFew      = 20 * time.Minute // 请求少、只能看最近 15 分钟的
	HoldUnknown  = 30 * time.Minute // 没有前几天可比的
	NoRequestFor = 5 * time.Minute  // 请求归零
	// fewerLate 最近 5 分钟的合计降到线（四成）以下时，请求至少已经少了这么久：5 分钟里有三分钟一个都没有，才剩四成
	fewerLate = recentSpan * (100 - RequestsLeftPercent) / 100
	// crossedLate 最近 5 分钟的合计过线时，坏的已经来了一阵：满 Hold 从过线起少等这么久
	crossedLate = time.Minute
	// dipFor 中间掉下去这么久以内不从头算
	dipFor = 2 * time.Minute
	// settledFor 回到平时附近这么久才算好；forgetAfter 好了这么久才忘掉（这之前又差了，不用重新等）
	settledFor  = 3 * time.Minute
	forgetAfter = 30 * time.Minute
	// blindFor 数据在来、却这么久判不了（请求太少、归零之后要重新数）就放下
	blindFor = 30 * time.Minute
)

// 看多少
const (
	CompareDays  = 7 // 比前几天
	earlierHours = 3 // 变差之前看几个整点小时
	// knownDays 前几天里至少这么多天可比，「变差之前」才取几个小时里最低的（慢慢变差一整个上午的也看得出）；
	// 请求少了的，不到这么多天不判：不知道这时候是不是本来就没人用
	knownDays = 3
	// minHour 一个整点小时里不到这么多个请求，那一小时的错误率与 P95 不能当平时
	minHour = 30
	// minRecent 最近 5 分钟至少这么多个请求才单看这 5 分钟；不够时看最近 15 分钟，至少 minWindow 个，倍数按 fewTimes
	minRecent = 100
	minWindow = 50
	fewTimes  = 2.0
	// minBad 从变差起至少攒下这么多个（失败、慢请求）；moreThanHour 与平时最多的那一整个小时的几倍比
	minBad       = 10
	moreThanHour = 1.0
	// slowShare P95 过线 = 比那条线慢的请求占到这么多
	slowShare = 0.05
	// minExpected 归零：按平时该来的请求至少这么多个；minExpectedLeft 没归零的：平时 5 分钟至少这么多个
	minExpected     = 100
	minExpectedLeft = 50
	// gapTimes 归零的时长至少是平时最长空档的几倍；gapKnown 看过这么久才知道平时的空档，不知道时至少等 noGapWait
	gapTimes = 10
	// evenShare 前几天同一时刻各小时的请求数，最少的不低于中间那个的这么多，才算一直有人来；忽多忽少的（几个人用一阵歇一阵）
	// 一阵没有请求是常事，不判；idleShare 一天里最忙的还不到别的天这么多的，算那天没人用，不参加比
	evenShare = 0.5
	idleShare = 0.1
	gapKnown  = 30 * time.Minute
	noGapWait = 10 * time.Minute
)

// 风险分：单独一种就够开、够升级，严重程度封在「中」；每十个请求坏一个以上，或同时有两种（错误率、延迟、请求少了）时到「高」
const (
	riskFloor = 0.55
	riskTop   = 0.69
	riskHigh  = 0.72
)
