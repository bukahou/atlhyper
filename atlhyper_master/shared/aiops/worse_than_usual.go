package aiops

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ServiceHourReader 各服务已经过去的整点小时的统计（hourstats.Service 满足），「持续变差」拿它当平时；还没备好的小时为 nil
type ServiceHourReader interface {
	ServicesHour(ctx context.Context, clusterID string, hour time.Time) (*cluster.ServicesHour, error)
}

// OperationHourReader 各接口已经过去的整点小时的统计；ServiceHourReader 同时满足它时，「持续变差」分得清是接口变慢了，
// 还是平时就慢的接口多了。这个小时没存着时 ok 为假
type OperationHourReader interface {
	OperationsHour(ctx context.Context, clusterID string, hour time.Time) (rows []apm.HourOperation, ok bool, err error)
}

// 「持续变差」的四种信号（detect/aiops/sustained 写）：和前几天同一时刻、和变差之前都比，差得多并且一直没好
const (
	MetricSustainedErrorRate   = "sustained_error_rate"
	MetricSustainedLatency     = "sustained_latency"
	MetricSustainedRequestDrop = "sustained_request_drop"
	MetricSustainedErrorLogs   = "sustained_error_logs"
)

// 「持续变差」的原因码
const (
	ReasonAboveUsual  = "above_usual"  // 比平时高很多（错误率、延迟、错误日志）
	ReasonNoRequests  = "no_requests"  // 一个请求都没有
	ReasonFewRequests = "few_requests" // 只剩一小部分
)

// UsualUnit 「比平时差」那几个数的单位，也说明是哪一项
type UsualUnit string

const (
	UsualMs        UsualUnit = "ms"         // P95，毫秒
	UsualPercent   UsualUnit = "percent"    // 错误率，百分数
	UsualPerMinute UsualUnit = "per_minute" // 每分钟请求数
	UsualPer5Min   UsualUnit = "per_5m"     // 每 5 分钟的错误日志条数
	// 下面几种只在通知里写现在的数（SignalLevel），「持续变差」不用
	UsualP99Ms     UsualUnit = "p99_ms"     // P99，毫秒
	UsualAverageMs UsualUnit = "avg_ms"     // 平均耗时，毫秒
	UsualPerSecond UsualUnit = "per_second" // 每秒请求数
)

// WorseThanUsual 「比平时差」的几个数：现在多少、平时多少、从什么时候开始。页面、通知、调查都从这里取，不从文字里读
type WorseThanUsual struct {
	Unit UsualUnit `json:"unit"`
	// Now 现在多少；主控刚重启、还没重新读到时为 nil
	Now *float64 `json:"now"`
	// SameTime 前几天这个时候（请求量取平时低的，其余取最高的）；没有前几天可比时为 nil
	SameTime *float64 `json:"sameTime"`
	// Days 前几天里有几天可比
	Days int `json:"days"`
	// Earlier 变差之前的几个小时里；那时候请求太少、比不了时为 nil
	Earlier *float64  `json:"earlier"`
	Since   time.Time `json:"since"`
	// Accepted 人认作新的平时的水平：比它还差很多才报的，平时说的就是它；没认过为 nil
	Accepted *float64 `json:"accepted,omitempty"`
	// Operation 主要是哪个接口比自己平时差（错误率、延迟）；说不出是哪一个时为 nil
	Operation *WorseOperation `json:"operation,omitempty"`
	// OnlyOperation 整个服务的 P95 没变，慢的只是 Operation 这一个接口：上面几个数都是它的，不是整个服务的
	OnlyOperation bool `json:"onlyOperation,omitempty"`
}

// WorseOperation 一个比自己平时差的接口；Now、Usual 的单位同上面那几个数
type WorseOperation struct {
	Name string `json:"name"`
	// SharePercent 占这个服务请求的百分之几
	SharePercent float64 `json:"sharePercent"`
	Now          float64 `json:"now"`
	// Usual 它自己平时多少；平时很少用（Seldom）、没见过这个接口时为 nil
	Usual *float64 `json:"usual"`
	// Seldom 平时很少用、说不出平时多少的：之前一共只来过几次；没见过为 0
	Seldom int `json:"seldom,omitempty"`
}

// Alone 慢的只是一个接口时是哪一个（OnlyOperation）；说的是整个服务、没有时为空串
func (u *WorseThanUsual) Alone() string {
	if u == nil || !u.OnlyOperation || u.Operation == nil {
		return ""
	}
	return u.Operation.Name
}

// JSON 存库用；nil 为空串
func (u *WorseThanUsual) JSON() string {
	if u == nil {
		return ""
	}
	raw, err := json.Marshal(u)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ParseWorseThanUsual 读回存着的；空串、读不了的为 nil
func ParseWorseThanUsual(stored string) *WorseThanUsual {
	if stored == "" {
		return nil
	}
	u := &WorseThanUsual{}
	if json.Unmarshal([]byte(stored), u) != nil {
		return nil
	}
	return u
}

func (u *WorseThanUsual) number(v float64) string { return u.Unit.number(v) }

// number 一个数写成几位：零与不小于 10 的写整数，错误率不到 1% 写两位，其余写一位
func (unit UsualUnit) number(v float64) string {
	digits := 0
	switch size := math.Abs(v); {
	case size == 0:
	case size < 1 && (unit == UsualPercent || unit == UsualPerSecond):
		digits = 2
	case size < 10 && !(unit == UsualPer5Min && size >= 1): // 条数写整的
		digits = 1
	}
	n := fmt.Sprintf("%.*f", digits, v)
	if strings.Contains(n, ".") {
		n = strings.TrimRight(strings.TrimRight(n, "0"), ".")
	}
	return n
}

// Words 几个数写成话：「P95 480 毫秒，平时：前 7 天这个时候最高 240 毫秒，变差之前的几小时 230 毫秒」
func (u *WorseThanUsual) Words() string { return u.WordsIn(wording.Of(wording.Default)) }

// WordsIn 同 Words，用一种语言写
func (u *WorseThanUsual) WordsIn(c *wording.Copy) string {
	t, unit := &c.Summary, string(u.Unit)
	if u.Now == nil {
		return wording.Fill(t.WorseOnly, "item", u.whose(c, t.WorseItem[unit]))
	}
	amount := func(v float64) string { return wording.Fill(t.WorseAmount[unit], "v", u.number(v)) }
	now := u.whose(c, wording.Fill(t.WorseNow[unit], "v", u.number(*u.Now)))
	if u.Accepted != nil {
		return wording.Fill(t.WorseThan, "now", now, "usual", wording.Fill(t.WorseAccepted, "v", amount(*u.Accepted)))
	}
	return wording.Fill(t.WorseThan, "now", now, "usual", u.usualWords(c))
}

// usualWords 平时多少：前几天这个时候的、变差之前几小时的
func (u *WorseThanUsual) usualWords(c *wording.Copy) string {
	t, unit := &c.Summary, string(u.Unit)
	amount := func(v float64) string { return wording.Fill(t.WorseAmount[unit], "v", u.number(v)) }
	var usual []string
	if u.SameTime != nil {
		extreme := t.WorseHighest
		if u.Unit == UsualPerMinute {
			extreme = t.WorseLowest
		}
		usual = append(usual, wording.Fill(extreme, "days", u.Days, "v", amount(*u.SameTime)))
	}
	if u.Earlier != nil {
		usual = append(usual, wording.Fill(t.WorseEarlier, "v", amount(*u.Earlier)))
	}
	return strings.Join(usual, t.WorseSep)
}

// LevelIn 只说现在多少：「P95 480 毫秒」；不知道时只说是哪一项
func (u *WorseThanUsual) LevelIn(c *wording.Copy) string {
	t, unit := &c.Summary, string(u.Unit)
	if u.Now == nil {
		return u.whose(c, t.WorseItem[unit])
	}
	return u.whose(c, wording.Fill(t.WorseNow[unit], "v", u.number(*u.Now)))
}

// whose 说的只是一个接口时，写明是哪个接口、占请求的百分之几；说的是整个服务时原样
func (u *WorseThanUsual) whose(c *wording.Copy, what string) string {
	name := u.Alone()
	if name == "" {
		return what
	}
	return wording.Fill(c.Now.OnlyOperation, "operation", name, "share", shareNumber(u.Operation.SharePercent), "what", what)
}

// shareNumber 占百分之几：不到 1 的写一位小数，其余写整数（与页面同一套位数）
func shareNumber(percent float64) string {
	digits := 0
	if percent < 1 {
		digits = 1
	}
	return strings.TrimSuffix(fmt.Sprintf("%.*f", digits, percent), ".0")
}

// AsOfThen 一句话后面写明说的是什么时候的情况；numbersAt 为零值时原样
func AsOfThen(c *wording.Copy, what string, numbersAt time.Time) string {
	if numbersAt.IsZero() {
		return what
	}
	return wording.Fill(c.Summary.AsOfThen, "what", what, "at", numbersAt.Format(wording.ShortTime))
}
