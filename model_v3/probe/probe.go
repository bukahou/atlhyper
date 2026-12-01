// Package probe 外部探测（从外面访问对外入口）在 Agent 与 Master 之间共用的形状：
// 探测配置（Master 存、Agent 拉）与 query_probes 指令的返回（Agent 从 ClickHouse 取原始聚合，判断在 Master）。
package probe

import (
	"errors"
	"fmt"
	"strings"
)

// 期望的响应：只认 2xx，或 2xx 与 3xx 都算打得开
const (
	Expect2xx    = "2xx"
	Expect2xx3xx = "2xx_3xx"
)

// 配置的默认值与取值范围（Master 校验、Agent 兜底，同一份）
const (
	DefaultPath = "/"
	// DefaultExpect 首页跳到登录页、跳到带语言的路径都是正常的回应，默认算打得开；4xx 不算（路由丢了多半是 404）
	DefaultExpect   = Expect2xx3xx
	DefaultInterval = 30 // 秒
	DefaultFail     = 3  // 连续失败几次算打不开
	MinInterval     = 30
	MaxInterval     = 3600
	MinFailAfter    = 1
	MaxFailAfter    = 10
	MaxPathLength   = 256
)

// Target 一个入口的探测配置。没配置过的入口用默认值
type Target struct {
	Host            string `json:"host"`
	Path            string `json:"path"`
	Expect          string `json:"expect"`
	IntervalSeconds int    `json:"intervalSeconds"`
	FailAfter       int    `json:"failAfter"`
}

// DefaultTarget 没配置过的入口
func DefaultTarget(host string) Target {
	return Target{Host: host, Path: DefaultPath, Expect: DefaultExpect, IntervalSeconds: DefaultInterval, FailAfter: DefaultFail}
}

// ErrInvalidTarget 配置不合格
var ErrInvalidTarget = errors.New("探测配置不合格")

// Validate 路径只能是本域名下的绝对路径（不能借它去连别的地址）、取值在范围内
func (t Target) Validate() error {
	if err := ValidatePath(t.Path); err != nil {
		return err
	}
	if t.Expect != Expect2xx && t.Expect != Expect2xx3xx {
		return fmt.Errorf("%w：expect 只能是 %s 或 %s", ErrInvalidTarget, Expect2xx, Expect2xx3xx)
	}
	if t.IntervalSeconds < MinInterval || t.IntervalSeconds > MaxInterval {
		return fmt.Errorf("%w：间隔须在 %d–%d 秒之间", ErrInvalidTarget, MinInterval, MaxInterval)
	}
	if t.FailAfter < MinFailAfter || t.FailAfter > MaxFailAfter {
		return fmt.Errorf("%w：连续失败次数须在 %d–%d 之间", ErrInvalidTarget, MinFailAfter, MaxFailAfter)
	}
	return nil
}

// ValidatePath 以 / 开头、不以 // 开头（否则会被当成另一个主机）、不带 # 与控制字符、不超长
func ValidatePath(path string) error {
	switch {
	case path == "" || path[0] != '/':
		return fmt.Errorf("%w：路径须以 / 开头", ErrInvalidTarget)
	case strings.HasPrefix(path, "//"):
		return fmt.Errorf("%w：路径不能以 // 开头", ErrInvalidTarget)
	case len(path) > MaxPathLength:
		return fmt.Errorf("%w：路径不超过 %d 个字符", ErrInvalidTarget, MaxPathLength)
	case strings.ContainsAny(path, "#\\") || strings.IndexFunc(path, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0:
		return fmt.Errorf("%w：路径里不能有 #、反斜杠或控制字符", ErrInvalidTarget)
	}
	return nil
}

// TargetsResponse GET /agent/probe-targets 的响应：只含配置过的入口，其余 Agent 用默认值
type TargetsResponse struct {
	Targets []Target `json:"targets"`
}

// 失败的类别（Agent 按 Go 的错误类型判，⛔ 不比较错误文字）
const (
	ErrorDNS     = "dns"
	ErrorConnect = "connect"
	ErrorTLS     = "tls"
	ErrorTimeout = "timeout"
	ErrorOther   = "other"
)

// Phases 一次探测四段各用了多久（毫秒）；没走到的段为 0
type Phases struct {
	DNS     float64 `json:"dns"`
	Connect float64 `json:"connect"`
	TLS     float64 `json:"tls"`
	TTFB    float64 `json:"ttfb"`
}

// Attempt 一次探测的结果
type Attempt struct {
	At         string `json:"at"` // RFC 3339
	Path       string `json:"path"`
	StatusCode int    `json:"statusCode"` // 没收到回应为 0
	ErrorType  string `json:"errorType"`  // 收到回应为空串
}

// HostLatest query_probes/latest 一个入口的最近情况
type HostLatest struct {
	Host string `json:"host"`
	// Attempts 最近几次（新 → 旧）
	Attempts []Attempt `json:"attempts"`
	// Phases / TotalMs 最近一次的耗时
	Phases  Phases  `json:"phases"`
	TotalMs float64 `json:"totalMs"`
	// CertNotAfter 最近一次握手拿到的证书到期时间（RFC 3339）；没有拿到为空串
	CertNotAfter string `json:"certNotAfter"`
	// CertNotAfterMin 回看期内见过的最早到期时间：比现在的早 = 期间续过期
	CertNotAfterMin string `json:"certNotAfterMin"`
}

// Bucket query_probes/bars 与 series 的一格：次数按结果分，耗时取平均
type Bucket struct {
	At      string  `json:"at"` // 这一格的起点（RFC 3339）
	Count   int64   `json:"count"`
	Class2  int64   `json:"class2"`
	Class3  int64   `json:"class3"`
	Class4  int64   `json:"class4"`
	Class5  int64   `json:"class5"`
	Errors  int64   `json:"errors"` // 没收到回应
	Phases  Phases  `json:"phases"`
	TotalMs float64 `json:"totalMs"` // 平均总耗时
}

// HostBuckets 一个入口按时间分格
type HostBuckets struct {
	Host    string   `json:"host"`
	Buckets []Bucket `json:"buckets"`
}
