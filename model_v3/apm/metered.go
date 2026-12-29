// metered.go 应用自己数的请求与送来的链路对一对：按比例采样而链路里没写比例的（各语言 SDK 现在默认的按比例采样都不写），
// 只有这样看得出来。应用自己的请求指标是在采样之前数的，不受影响。

package apm

// 应用自己数请求的指标（直方图，个数就是请求数）；新名在前
var RequestDurationMetrics = []string{"http.server.request.duration", "http.server.duration"}

const (
	// meteredAtLeast 应用自己数到这么多个才对得出比例
	meteredAtLeast = 100
	// partlySentUnder 送来的不到这么多成才算只送了一部分：两边的时间对不齐、发送时丢掉几条，都会差一点
	partlySentUnder = 0.7
)

// MeteredRequests 同样这些接口，应用自己的指标数到几个请求、链路收到几个
type MeteredRequests struct {
	Requests int64 `json:"requests"`
	Spans    int64 `json:"spans"`
}

// PartlySent 只送来了一部分链路：约百分之几。对不出来、没有少一大截时 ok 为假
func (m *MeteredRequests) PartlySent() (percent float64, ok bool) {
	if m == nil || m.Requests < meteredAtLeast {
		return 0, false
	}
	share := float64(m.Spans) / float64(m.Requests)
	return RoundTo(share*100, 1), share < partlySentUnder
}
