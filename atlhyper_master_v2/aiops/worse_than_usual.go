package aiops

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/model_v3/cluster"
)

// ServiceHourReader 各服务已经过去的整点小时的统计（hourstats.Service 满足），「持续变差」拿它当平时；还没备好的小时为 nil
type ServiceHourReader interface {
	ServicesHour(ctx context.Context, clusterID string, hour time.Time) (*cluster.ServicesHour, error)
}

// 「持续变差」的四种信号（aiops/sustained 写）：和前几天同一时刻、和变差之前都比，差得多并且一直没好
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

var usualUnitWords = map[UsualUnit][2]string{ // 是哪一项、数后面的单位
	UsualMs: {"P95", " 毫秒"}, UsualPercent: {"错误率", "%"}, UsualPerMinute: {"每分钟请求数", " 个"}, UsualPer5Min: {"5 分钟的错误日志", " 条"},
}

func (u *WorseThanUsual) amount(v float64) string {
	digits := 0
	switch size := math.Abs(v); {
	case size == 0:
	case size < 1 && u.Unit == UsualPercent:
		digits = 2
	case size < 10:
		digits = 1
	}
	n := fmt.Sprintf("%.*f", digits, v)
	if strings.Contains(n, ".") {
		n = strings.TrimRight(strings.TrimRight(n, "0"), ".")
	}
	return n + usualUnitWords[u.Unit][1]
}

// Words 几个数写成话：「P95 480 毫秒，平时：前 7 天这个时候最高 240 毫秒，变差之前的几小时 230 毫秒」
func (u *WorseThanUsual) Words() string {
	what, extreme := usualUnitWords[u.Unit][0], "最高"
	if u.Unit == UsualPerMinute {
		extreme = "至少"
	}
	if u.Now == nil {
		return what + "比平时差"
	}
	var usual []string
	if u.SameTime != nil {
		usual = append(usual, fmt.Sprintf("前 %d 天这个时候%s %s", u.Days, extreme, u.amount(*u.SameTime)))
	}
	if u.Earlier != nil {
		usual = append(usual, "变差之前的几小时 "+u.amount(*u.Earlier))
	}
	return what + " " + u.amount(*u.Now) + "，平时：" + strings.Join(usual, "，")
}

// LastingWords 几个数，与到 at 为止有多久了
func (u *WorseThanUsual) LastingWords(at time.Time) string {
	return fmt.Sprintf("%s；已经 %d 分钟，还没好", u.Words(), int(at.Sub(u.Since).Minutes()))
}
